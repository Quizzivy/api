package application

import (
	"time"

	"quizzivy/internal/modules/notifications/application/command"
	"quizzivy/internal/modules/notifications/application/internal/support"
	"quizzivy/internal/modules/notifications/application/ports"
	"quizzivy/internal/modules/notifications/application/query"
	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/cqrs"
)

// Application is every use case of the module: commands change it, queries read it.
type Application struct {
	Commands Commands
	Queries  Queries
	service  *support.Service
}

// SetClock replaces the clock Prune counts the retention from.
func (a *Application) SetClock(now func() time.Time) {
	a.service.Now = now
}

// WithUnreadMessages sets the messaging module's count behind the summary's
// unread messages. Without it the count is 0.
func (a *Application) WithUnreadMessages(port ports.UnreadMessages) *Application {
	a.service.Messages = port
	return a
}

// WithPractice sets the vocabulary module's answer to whether a student should
// be reminded to practise. Without it nobody is.
func (a *Application) WithPractice(port ports.Practice) *Application {
	a.service.Practice = port
	return a
}

// WithMail sets the email channel Notify hands each notice to, after its
// in-app write (T-R7.13). Without it Notify sends no email.
func (a *Application) WithMail(mailer ports.Mailer) *Application {
	a.service.Mail = mailer
	return a
}

// WithSchedule sets the store the notification scheduler runs on (T-R7.14)
// and NOTIFY_EMAIL_EVENTS, by domain.EmailTemplate.Event name (nil sends
// every email). Without it RunSchedule, SendDueEmails and SendWeeklySummary
// refuse to run and NextDue answers nothing due.
func (a *Application) WithSchedule(store domain.Scheduled, sends func(event string) bool) *Application {
	a.service.Schedule, a.service.Sends = store, sends
	return a
}

type Commands struct {
	Notify            cqrs.CommandHandler[command.Notify, cqrs.Nothing]
	MaterialiseDue    cqrs.CommandHandler[command.MaterialiseDue, int]
	MarkRead          cqrs.CommandHandler[command.MarkRead, cqrs.Nothing]
	MarkAllRead       cqrs.CommandHandler[command.MarkAllRead, cqrs.Nothing]
	MarkKeyRead       cqrs.CommandHandler[command.MarkKeyRead, cqrs.Nothing]
	UpdatePreferences cqrs.CommandHandler[command.UpdatePreferences, []domain.Preference]
	Prune             cqrs.CommandHandler[command.Prune, int64]
	SendDueEmails     cqrs.CommandHandler[command.SendDueEmails, command.Scheduled]
	SendWeeklySummary cqrs.CommandHandler[command.SendWeeklySummary, command.Scheduled]
	RunSchedule       cqrs.CommandHandler[command.RunSchedule, command.Scheduled]
}

type Queries struct {
	List        cqrs.QueryHandler[query.List, domain.Page]
	Summary     cqrs.QueryHandler[query.Summary, domain.Summary]
	Preferences cqrs.QueryHandler[query.Preferences, []domain.Preference]
	NextDue     cqrs.QueryHandler[query.NextDue, query.Due]
}

func New(repo domain.Repository) *Application {
	service := support.NewService(repo)
	return &Application{
		Commands: Commands{
			Notify:            command.NotifyHandler{Service: service},
			MaterialiseDue:    command.MaterialiseDueHandler{Service: service},
			MarkRead:          command.MarkReadHandler{Service: service},
			MarkAllRead:       command.MarkAllReadHandler{Service: service},
			MarkKeyRead:       command.MarkKeyReadHandler{Service: service},
			UpdatePreferences: command.UpdatePreferencesHandler{Service: service},
			Prune:             command.PruneHandler{Service: service},
			SendDueEmails:     command.SendDueEmailsHandler{Service: service},
			SendWeeklySummary: command.SendWeeklySummaryHandler{Service: service},
			RunSchedule:       command.RunScheduleHandler{Service: service},
		},
		Queries: Queries{
			List:        query.ListHandler{Service: service},
			Summary:     query.SummaryHandler{Service: service},
			Preferences: query.PreferencesHandler{Service: service},
			NextDue:     query.NextDueHandler{Service: service},
		},
		service: service,
	}
}
