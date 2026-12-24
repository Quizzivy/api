// Package wiring is the composition root's assembly: every module built against the live database, its ports satisfied by platform adapters or by another module's handlers.
package wiring

import (
	"context"
	"fmt"
	"log/slog"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/core/jobs"
	"quizzivy/internal/core/router"
	accessapp "quizzivy/internal/modules/access/application"
	accesshttp "quizzivy/internal/modules/access/http"
	aiapp "quizzivy/internal/modules/ai/application"
	aiports "quizzivy/internal/modules/ai/application/ports"
	attemptsrepo "quizzivy/internal/modules/attempts/repositories"
	classesapp "quizzivy/internal/modules/classes/application"
	classesdomain "quizzivy/internal/modules/classes/domain"
	coursesapp "quizzivy/internal/modules/courses/application"
	exportsapp "quizzivy/internal/modules/exports/application"
	identityapp "quizzivy/internal/modules/identity/application"
	identitytoken "quizzivy/internal/modules/identity/application/token"
	importsworker "quizzivy/internal/modules/imports/application/worker"
	mediaapp "quizzivy/internal/modules/media/application"
	messagingapp "quizzivy/internal/modules/messaging/application"
	notificationsapp "quizzivy/internal/modules/notifications/application"
	notificationsrepo "quizzivy/internal/modules/notifications/repositories"
	organizationapp "quizzivy/internal/modules/organization/application"
	"quizzivy/internal/platform/config"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/platform/imagesafe"
)

// Assembly is what Build produces: the transports the router serves, the token verifiers the auth middleware and the docs gate need, the access application that resolves who a request acts as, and the identity, classes, notifications, organization, exports and media applications, the mail outbox and dispatcher, the notification scheduler's nudge and the import sweeper the background jobs drive.
type Assembly struct {
	Modules       router.Modules
	Principals    *accessapp.Application
	Tokens        *identitytoken.Issuer
	Docs          *identitytoken.Issuer
	Identity      *identityapp.Application
	Classes       *classesapp.Application
	Notifications *notificationsapp.Application
	// Courses is the courses, whose windows the notification scheduler extends.
	Courses       *coursesapp.Application
	Organization  *organizationapp.Application
	ImportSweeper *importsworker.Sweeper
	// Exports is the data export, nil without import storage and the worker.
	Exports *exportsapp.Application
	Media   *mediaapp.Application
	// Messaging is the conversations, whose file sweeps the housekeeping runs.
	Messaging   *messagingapp.Application
	Maintenance httpx.MaintenanceSource
	// Mail is the outbox the modules enqueue into and the dispatcher that sends it.
	Mail Mail
	// ScheduleNudge is the signal assignment writes send the notification
	// scheduler, which runs on the notifications application.
	ScheduleNudge *jobs.Nudge
	// AI is the provider behind the AI assistant's port, nil when no ANTHROPIC_API_KEY is set.
	AI aiports.Completer
	// AICredits is the credits model the AI operations reserve and settle through and the console sets allowances through. It is built with or without the provider.
	AICredits *aiapp.Application
}

// Option changes how Build assembles the application.
type Option func(*options)

type options struct {
	completer    aiports.Completer
	hasCompleter bool
}

// WithCompleter serves the AI assistant from completer in place of the configured provider, a nil one turning the assistant off. It is for tests that drive the whole application against a provider they control.
func WithCompleter(completer aiports.Completer) Option {
	return func(o *options) { o.completer, o.hasCompleter = completer, true }
}

// Build refuses when app.permissions lacks a key this binary was compiled with, or when the join-code keys derive a zero or shared key id, then assembles every module against the pool in dependency order: notifications depends on no module and is built first, so that its Notify command can be handed to any module as a port; the mail outbox is built before identity, which writes its set-password links to it, and leads, which writes the notice of a stored consultation request to it, and is handed to notifications, whose Notify writes each notice's email to it and whose scheduler writes the due-time emails and weekly summaries to it, nudged by assignments' writes; attempts' student statistics feed classes and identity, classes' enrolment feeds identity's Google sign-in, media feeds questions, tests and attempts, and tests and questions feed sharing, whose count feeds the dashboard, and identity signs the photos messaging shows, whose files keep to the media bucket, whose posts ring through notifications, and whose unread counts feed notifications' summary and the dashboard; identity's zones and organization's terms feed the timetable, whose active series feed classes' schedules and rooms and whose sessions feed the dashboard's day.
func Build(ctx context.Context, cfg config.Config, logger *slog.Logger, pool *db.Pool, opts ...Option) (Assembly, error) {
	var chosen options
	for _, opt := range opts {
		opt(&chosen)
	}
	dbx := db.NewContext(pool.Pool)
	principals, err := accessModule(ctx, dbx)
	if err != nil {
		return Assembly{}, err
	}
	notificationsApp := notifications(dbx)
	images := imagesafe.New(imagesafe.NewGate(photoDecodeSlots))
	organizationApp, err := organization(ctx, cfg, logger, dbx, images)
	if err != nil {
		return Assembly{}, err
	}
	stats := attemptsrepo.NewStudentStats(dbx)

	keys, err := classesdomain.NewJoinCodeKeys(cfg.JoinCodeKey, cfg.JoinCodeKeyPrevious)
	if err != nil {
		return Assembly{}, fmt.Errorf("JOIN_CODE_KEY: %w", err)
	}
	previousKeyID, rotating := keys.PreviousID()
	logger.Info("join code keys", "current_key_id", keys.CurrentID(), "previous_key_id", previousKeyID, "rotating", rotating)
	classesApp := classes(dbx, stats, keys, notificationsApp.Commands.Notify, logger).WithSignInPolicy(organizationApp.Queries.SignInPolicy)
	mail, err := BuildMail(cfg, dbx, organizationApp.Queries.Branding, logger)
	if err != nil {
		return Assembly{}, err
	}
	organizationApp.WithMail(mail.Outbox)
	notificationsApp.WithMail(NotificationMail(cfg, dbx, mail))
	notificationsApp.WithSchedule(notificationsrepo.NewSchedule(dbx, mail.Outbox, logger), cfg.Email.Sends)
	nudge := jobs.NewNudge()
	identityApp, tokens, err := identity(cfg, logger, dbx, stats, classesApp.Commands.EnrolNewMember, mail.Outbox, principals.Queries.AssignableRole)
	if err != nil {
		return Assembly{}, err
	}
	contentTransfer(dbx, identityApp, notificationsApp.Commands.Notify)
	identityApp.SetPrincipals(principals)
	identityApp.SetSignInPolicy(organizationApp.Queries.SignInPolicy)
	organizationApp.WithZones(adapters.ProfileZone{Query: identityApp.Queries.EffectiveZone})
	attachClassPorts(classesApp, identityApp, stats)
	if err := attachIdentityPorts(ctx, cfg, logger, dbx, identityApp, principals.Queries.RoleChoices, images); err != nil {
		return Assembly{}, err
	}
	docs, err := identitytoken.NewDocsIssuer(cfg.JWTSigningKey)
	if err != nil {
		return Assembly{}, err
	}
	completer, err := ai(cfg, logger)
	if err != nil {
		return Assembly{}, err
	}
	if chosen.hasCompleter {
		completer = chosen.completer
	}
	exportsTransport, exportsApp, err := exports(ctx, cfg, logger, dbx)
	if err != nil {
		return Assembly{}, err
	}
	mediaApp, mediaRepo, objects, err := media(ctx, cfg, logger, dbx)
	if err != nil {
		return Assembly{}, err
	}
	importsTransport, sweeper, err := imports(ctx, cfg, logger, dbx, mediaApp)
	if err != nil {
		return Assembly{}, err
	}
	importsTransport = importsTransport.WithAI(completer != nil)
	questionsApp, questionsRepo := questions(dbx, mediaApp)
	testsApp := tests(dbx, questionsRepo, mediaRepo, mediaApp).WithNotifier(notificationsApp.Commands.Notify, logger)
	questionsApp.WithTests(adapters.EditableTests{Tests: testsApp.Queries.Ownership})
	coursesApp := courses(dbx, mediaApp).WithNotifier(notificationsApp.Commands.Notify, logger)
	attemptsApp := attempts(dbx, notificationsApp.Commands.Notify, logger).WithGroupContexts(testsApp.Queries.GroupContexts).WithLessons(coursesApp.Queries.LessonOpenFor).WithZones(adapters.ProfileZone{Query: identityApp.Queries.EffectiveZone})
	availabilityApp, availabilityTransport := availability(dbx, logger, cfg.AIEnabled())
	aiApp, aiTransport, err := aiAssistant(cfg, dbx, notificationsApp.Commands.Notify, logger, completer, aiModules{
		access: principals, identity: identityApp, questions: questionsApp, tests: testsApp, attempts: attemptsApp,
	})
	if err != nil {
		return Assembly{}, err
	}

	vocabularyApp, vocabularyTransport := vocabulary(dbx, mediaApp, notificationsApp, coursesApp)
	sharingApp, sharingTransport := sharing(dbx, sharingModules{
		tests: testsApp, questions: questionsApp, vocabulary: vocabularyApp, courses: coursesApp, identity: identityApp, notifier: notificationsApp.Commands.Notify,
	}, logger)
	messagingApp, messagingTransport, studentMessagingTransport := messaging(logger, dbx, objects, images, identityApp, attemptsApp, notificationsApp)
	timetableApp, timetableTransport := timetable(dbx, identityApp, organizationApp, notificationsApp.Commands.Notify, logger)
	attachClassSchedules(classesApp, timetableApp)
	auditApp, auditTransport := audit(dbx, identityApp, logger)
	dashboardTransport, err := dashboard(cfg, dbx, dashboardModules{
		notifications: notificationsApp, identity: identityApp, organization: organizationApp, audit: auditApp, ai: aiApp, sharing: sharingApp,
		messaging: messagingApp, timetable: timetableApp,
	}, completer != nil)
	if err != nil {
		return Assembly{}, err
	}

	return Assembly{
		Mail:          mail,
		ScheduleNudge: nudge,
		Modules: router.Modules{
			Access:        accesshttp.NewAccess(principals),
			AI:            aiTransport,
			Audit:         auditTransport,
			Imports:       importsTransport,
			Dashboard:     dashboardTransport,
			Classes:       classesTransport(classesApp),
			Identity:      identityTransport(cfg, identityApp, docs),
			Questions:     questionsTransport(questionsApp, mediaApp),
			Media:         mediaTransport(mediaApp),
			Tests:         testsTransport(testsApp, mediaApp),
			Assignments:   assignments(dbx, notificationsApp.Commands.Notify, nudge, logger),
			Attempts:      attemptsTransport(attemptsApp, mediaApp, identityApp, logger),
			Availability:  availabilityTransport,
			Notifications: notificationsTransport(notificationsApp, logger),
			Organization:  organizationTransport(organizationApp, cfg),
			Exports:       exportsTransport,
			Leads:         leads(dbx, mail.Outbox, logger),
			Sharing:       sharingTransport,
			Messaging:     messagingTransport,
			Timetable:     timetableTransport,
			Gradebook:     gradebook(dbx, identityApp),
			Vocabulary:    vocabularyTransport,
			Courses:       coursesTransport(coursesApp, mediaApp),

			StudentMessaging: studentMessagingTransport,
		},
		Principals:    principals,
		Maintenance:   adapters.MaintenanceGate{Current: availabilityApp.Queries.CurrentWindow},
		AI:            completer,
		AICredits:     aiApp,
		ImportSweeper: sweeper,
		Exports:       exportsApp,
		Media:         mediaApp,
		Messaging:     messagingApp,
		Tokens:        tokens,
		Docs:          docs,
		Identity:      identityApp,
		Classes:       classesApp,
		Notifications: notificationsApp,
		Courses:       coursesApp,
		Organization:  organizationApp,
	}, nil
}
