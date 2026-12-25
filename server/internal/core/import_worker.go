package core

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"quizzivy/internal/core/jobs"
	"quizzivy/internal/core/wiring"
	"quizzivy/internal/platform/config"
	"quizzivy/internal/platform/db"
	"runtime/debug"
	"syscall"
	"time"
)

// heartbeat is the worker's: a minute apart, and withheld once a job has run
// for longer than the 25 minutes the longest of them, an export or an account
// import, is given.
var heartbeat = jobs.HeartbeatSchedule{Every: time.Minute, Stuck: 30 * time.Minute}

// RunImportWorker starts a separate processor with a conservative Go heap target; Docker conversion has its own independent hard limits.
func RunImportWorker(ctx context.Context, logger *slog.Logger) error {
	cfg, err := config.LoadImportWorker()
	if err != nil {
		return err
	}
	previous := debug.SetMemoryLimit(-1)
	if previous > 512<<20 {
		debug.SetMemoryLimit(512 << 20)
		defer debug.SetMemoryLimit(previous)
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx = db.WithStatementTimeout(ctx, backgroundStatement)
	pool, err := db.Open(ctx, cfg.Base.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := pool.WaitReady(ctx, dbReadyBudget); err != nil {
		return err
	}
	dbx := db.NewContext(pool.Pool)
	mail, err := wiring.BuildMail(cfg.Base, dbx, wiring.OrganizationBranding(cfg.Base, dbx, logger), logger)
	if err != nil {
		return err
	}
	runner, err := wiring.ImportWorker(ctx, cfg, db.NewContext(pool.Pool), mail, logger)
	if err != nil {
		return err
	}
	runner.Observe = jobs.ObserveImportRun(logger)
	userImports, err := wiring.UserImportsWorker(ctx, cfg, db.NewContext(pool.Pool), mail.Outbox, logger)
	if err != nil {
		return err
	}
	exporter, err := wiring.ExportsWorker(ctx, cfg, db.NewContext(pool.Pool), mail.Outbox, logger)
	if err != nil {
		return err
	}
	go jobs.Keep(ctx, logger, "mail", jobs.KeepPause, func(ctx context.Context) { mail.Run(ctx, logger) })
	wake := make(chan struct{}, 1)
	if err := jobs.ServeWake(ctx, logger, cfg.WakeAddress, wake); err != nil {
		return err
	}
	logger.Info("import worker started", "pipeline", runner.Policy.PipelineVersion, "workerId", runner.Policy.WorkerID)
	pulse := &jobs.Pulse{ImportRunner: jobs.ImportRunners{runner, userImports, exporter}}
	go jobs.Keep(ctx, logger, "heartbeat", jobs.KeepPause, func(ctx context.Context) { jobs.Beat(ctx, logger, pool.Ping, pulse, heartbeat) })
	var refused error
	jobs.Keep(ctx, logger, "imports", jobs.KeepPause, func(ctx context.Context) {
		refused = jobs.RunImports(ctx, logger, pulse, jobs.ImportSchedule{Wake: wake, Idle: cfg.IdlePoll, Retry: 2 * time.Second})
	})
	return refused
}
