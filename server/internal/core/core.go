// Package core is the composition root: it opens the database, has wiring assemble every module, puts the router in front of them and runs the server and the background jobs for the life of the process.
package core

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/core/jobs"
	"quizzivy/internal/core/router"
	"quizzivy/internal/core/wiring"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/config"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/platform/email"
	"quizzivy/internal/platform/httpserver"
)

const (
	dbReadyBudget = 60 * time.Second
	notifyBudget  = 2 * time.Minute
	notifyRetry   = 5 * time.Minute
	notifyBusy    = 30 * time.Second

	// backgroundStatement bounds one statement of a background job: as long as
	// the longest budget a job has. The jobs keep shorter budgets of their own.
	backgroundStatement = 5 * time.Minute
)

// Run loads configuration, builds every module against a live database, then
// serves until the process is signalled.
func Run(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	app, err := New(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer app.Close()

	return app.Serve(ctx)
}

// App is the assembled application: every module wired to a live pool, behind a
// configured HTTP handler.
type App struct {
	cfg      config.Config
	logger   *slog.Logger
	pool     *db.Pool
	assembly wiring.Assembly
	// webhook receives Resend's bounces and complaints; nil without
	// RESEND_WEBHOOK_SECRET.
	webhook *email.Webhook
}

// New opens the database and builds every module. The returned App owns the
// pool, so the caller must Close it.
func New(ctx context.Context, cfg config.Config, logger *slog.Logger, opts ...wiring.Option) (*App, error) {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	return NewOnPool(ctx, cfg, logger, pool, opts...)
}

// NewOnPool is New on a pool the caller opened from db.PoolConfig, so that a
// test can watch every statement the application sends. It closes the pool
// when it fails; otherwise the returned App owns it and the caller must Close
// the App.
func NewOnPool(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool, opts ...wiring.Option) (*App, error) {
	if err := pool.WaitReady(ctx, dbReadyBudget); err != nil {
		pool.Close()
		return nil, err
	}

	assembly, err := wiring.Build(ctx, cfg, logger, pool, opts...)
	if err != nil {
		pool.Close()
		return nil, err
	}

	webhook, err := wiring.EmailWebhook(cfg, db.NewContext(pool.Pool), logger)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("RESEND_WEBHOOK_SECRET: %w", err)
	}

	return &App{cfg: cfg, logger: logger, pool: pool, assembly: assembly, webhook: webhook}, nil
}

func (a *App) Close() {
	a.pool.Close()
}

// Handler is the assembled HTTP surface, for the server and for tests that
// drive the whole application in-process.
func (a *App) Handler() (http.Handler, error) {
	deps := router.Deps{Modules: a.assembly.Modules, DB: a.pool, Tokens: a.assembly.Tokens, Docs: a.assembly.Docs, DocsPublic: a.cfg.DocsPublic, Maintenance: a.assembly.Maintenance, Principals: adapters.Principals{Query: a.assembly.Principals.Queries.ResolvePrincipal, Activity: a.assembly.Identity.Commands.StampActivity}, LandingOrigins: a.cfg.LandingOrigins, EmailWebhook: a.webhook}
	return router.New(deps, a.logger, a.cfg.AllowedOrigins, a.cfg.ClientIPHeader)
}

// Serve starts the background jobs, each under a jobs.Keeper, and the HTTP server,
// and shuts down when ctx is cancelled. The notification scheduler runs here, in the API process, and
// not in the import worker: its work is light.
func (a *App) Serve(ctx context.Context) error {
	handler, err := a.Handler()
	if err != nil {
		return err
	}

	background := db.WithStatementTimeout(ctx, backgroundStatement)
	keeper := jobs.NewKeeper(a.logger)
	keep := func(name string, job func(context.Context)) { go keeper.Keep(background, name, job) }
	keep("daily housekeeping", func(ctx context.Context) {
		jobs.PruneRefreshTokens(ctx, a.logger, a.assembly.Identity, a.housekeep)
	})
	keep("activity", a.assembly.Identity.RunActivity)
	keep("notification prune", func(ctx context.Context) { jobs.PruneNotifications(ctx, a.logger, a.assembly.Notifications) })
	keep("mail", func(ctx context.Context) { a.assembly.Mail.Run(ctx, a.logger) })
	scheduler := jobs.WithCourseWindows(jobs.NotificationSchedule(a.assembly.Notifications, notifyBudget, a.logger),
		a.assembly.Courses.Commands.ExtendCourseWindows, a.assembly.Courses.Queries.NextExtension, a.logger)
	keep("notification schedule", func(ctx context.Context) {
		jobs.RunNotifySchedule(ctx, a.logger, scheduler, jobs.NotifySchedule{
			Nudge: a.assembly.ScheduleNudge.C(), Idle: notificationsdomain.ScheduleIdle, Retry: notifyRetry, Busy: notifyBusy, Floor: time.Second,
		})
	})
	if a.assembly.AI != nil {
		keep("ai reservations", func(ctx context.Context) { jobs.ReleaseStaleAiReservations(ctx, a.logger, a.assembly.AICredits) })
	}
	if sweeper := a.assembly.ImportSweeper; sweeper != nil {
		keep("import retention", func(ctx context.Context) {
			jobs.SweepImportFiles(ctx, a.logger, sweeper.Sweep, jobs.ImportRetention{Every: 24 * time.Hour, Retry: time.Hour, Budget: 5 * time.Minute})
		})
	}
	if media := a.assembly.Media; media != nil {
		if a.cfg.MediaRetentionSweep {
			keep("media retention", func(ctx context.Context) {
				jobs.SweepRetiredMedia(ctx, a.logger, media.Commands.Sweep, jobs.MediaRetention{Every: time.Hour, Retry: 10 * time.Minute, Budget: 5 * time.Minute})
			})
		} else {
			a.logger.Warn("media retention sweep is off", "setting", "MEDIA_RETENTION_SWEEP")
		}
	}

	return httpserver.Serve(ctx, a.logger, a.cfg, handler)
}
