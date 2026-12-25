package adapters

import (
	"context"
	"maps"
	"time"

	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/email"
)

// NotificationFacts are the reads a notification email's Preparer makes when
// R5's dispatcher is about to send it: the notifications module's email store
// (repositories.Mail). Recipient answers the recipient's name and whether the
// email column of the switch sw (nil for none), or its default, is on for
// them and they are enabled. Each other read takes a row's params, which hold
// ids, and answers them filled as the database stands at now, and false when
// the email is no longer true: the paper was voided or unflagged, the
// assignment closed, was begun or was handed in, the reminder waited past its
// place, the result is no longer shown, the
// grant was revoked, the class changed hands again, its sessions are as they
// were or are over, no paper came in, an attempt a teacher reset was begun
// again, a mark is back where it was, the
// thread was read, the teacher is no longer past the warning share, the
// request was decided or its manager lost ai.credits.manage, or the
// recipient no longer reaches what it names.
type NotificationFacts interface {
	Recipient(ctx context.Context, userID string, sw *notificationsdomain.Event) (string, bool, error)
	Flagged(ctx context.Context, userID string, p email.AttemptFlaggedParams, now time.Time) (email.AttemptFlaggedParams, bool, error)
	Extended(ctx context.Context, userID string, p email.AssignmentExtendedParams, now time.Time) (email.AssignmentExtendedParams, bool, error)
	Opened(ctx context.Context, userID string, p email.AssignmentOpenedParams, now time.Time) (email.AssignmentOpenedParams, bool, error)
	DueSoon(ctx context.Context, userID string, p email.AssignmentDueSoonParams, now time.Time) (email.AssignmentDueSoonParams, bool, error)
	Closing(ctx context.Context, userID string, p email.AssignmentClosingParams, now time.Time) (email.AssignmentClosingParams, bool, error)
	Ready(ctx context.Context, userID string, p email.ResultReadyParams, now time.Time) (email.ResultReadyParams, bool, error)
	Shared(ctx context.Context, userID string, p email.ContentSharedParams, now time.Time) (email.ContentSharedParams, bool, error)
	TeacherChanged(ctx context.Context, userID string, p email.ClassTeacherChangedParams, now time.Time) (email.ClassTeacherChangedParams, bool, error)
	Sessions(ctx context.Context, userID string, p email.SessionChangedParams, now time.Time) (email.SessionChangedParams, bool, error)
	ColleagueSessions(ctx context.Context, userID string, p email.SessionChangedByColleagueParams, now time.Time) (email.SessionChangedByColleagueParams, bool, error)
	Digest(ctx context.Context, userID string, p email.SubmissionsDigestParams, now time.Time) (email.SubmissionsDigestParams, bool, error)
	Message(ctx context.Context, userID string, p email.MessageReceivedParams, now time.Time) (email.MessageReceivedParams, bool, error)
	AllowanceWarning(ctx context.Context, userID string, p email.AIAllowanceWarningParams, now time.Time) (email.AIAllowanceWarningParams, bool, error)
	CreditRequest(ctx context.Context, userID string, p email.AICreditRequestParams, now time.Time) (email.AICreditRequestParams, bool, error)
	CreditDecision(ctx context.Context, userID string, p email.AICreditRequestDecidedParams, now time.Time) (email.AICreditRequestDecidedParams, bool, error)
	Rescheduled(ctx context.Context, userID string, p email.AssignmentRescheduledParams, now time.Time) (email.AssignmentRescheduledParams, bool, error)
	Reopened(ctx context.Context, userID string, p email.AssignmentReopenedParams, now time.Time) (email.AssignmentReopenedParams, bool, error)
	Deleted(ctx context.Context, userID string, p email.AssignmentDeletedParams, now time.Time) (email.AssignmentDeletedParams, bool, error)
	Missed(ctx context.Context, userID string, p email.AssignmentMissedParams, now time.Time) (email.AssignmentMissedParams, bool, error)
	MoreTime(ctx context.Context, userID string, p email.AttemptExtendedParams, now time.Time) (email.AttemptExtendedParams, bool, error)
	Reset(ctx context.Context, userID string, p email.AttemptResetParams, now time.Time) (email.AttemptResetParams, bool, error)
	Voided(ctx context.Context, userID string, p email.AttemptVoidedParams, now time.Time) (email.AttemptVoidedParams, bool, error)
	MarkChanged(ctx context.Context, userID string, p email.ResultChangedParams, now time.Time) (email.ResultChangedParams, bool, error)
}

type notificationRead[P email.Params] func(ctx context.Context, userID string, p P, now time.Time) (P, bool, error)

// NotificationPreparers are the Preparer of every notification email (T-R7.13,
// the AI assistant's three of T-R7.23 and the nine of T-V11.14) for R5's
// dispatcher. Each drops the row when NOTIFY_EMAIL_EVENTS (sends)
// turned its email off, when the recipient turned its switch off or was
// disabled since it was written, or when facts finds it no longer true, and
// otherwise fills it with the recipient's name and what it says. The weekly
// summary carries its figures, so its Preparer checks the switches alone, and a
// student's digest carries none: the dispatcher prepares each email it lists by
// that email's own Preparer.
func NotificationPreparers(facts NotificationFacts, sends func(event string) bool) email.Preparers {
	sw := func(e notificationsdomain.Event) *notificationsdomain.Event { return &e }
	preparers := workPreparers(facts, sends)
	maps.Copy(preparers, email.Preparers{
		email.AttemptFlagged: notificationPreparer(facts, sends, sw(notificationsdomain.EventAttemptFlagged), facts.Flagged,
			func(p email.AttemptFlaggedParams, name string) email.AttemptFlaggedParams {
				p.FullName = name
				return p
			}),
		email.AssignmentExtended: notificationPreparer(facts, sends, sw(notificationsdomain.EventAssignmentOpened), facts.Extended,
			func(p email.AssignmentExtendedParams, name string) email.AssignmentExtendedParams {
				p.FullName = name
				return p
			}),
		email.AssignmentOpened: notificationPreparer(facts, sends, sw(notificationsdomain.EventAssignmentOpened), facts.Opened,
			func(p email.AssignmentOpenedParams, name string) email.AssignmentOpenedParams {
				p.FullName = name
				return p
			}),
		email.AssignmentDueSoon: notificationPreparer(facts, sends, sw(notificationsdomain.EventAssignmentDueSoon), facts.DueSoon,
			func(p email.AssignmentDueSoonParams, name string) email.AssignmentDueSoonParams {
				p.FullName = name
				return p
			}),
		email.AssignmentClosing: notificationPreparer(facts, sends, sw(notificationsdomain.EventAssignmentClosing), facts.Closing,
			func(p email.AssignmentClosingParams, name string) email.AssignmentClosingParams {
				p.FullName = name
				return p
			}),
		email.ResultReady: notificationPreparer(facts, sends, sw(notificationsdomain.EventResultReady), facts.Ready,
			func(p email.ResultReadyParams, name string) email.ResultReadyParams { p.FullName = name; return p }),
		email.ContentShared: notificationPreparer(facts, sends, sw(notificationsdomain.EventContentShared), facts.Shared,
			func(p email.ContentSharedParams, name string) email.ContentSharedParams { p.FullName = name; return p }),
		email.ClassTeacherChanged: notificationPreparer(facts, sends, sw(notificationsdomain.EventContentShared), facts.TeacherChanged,
			func(p email.ClassTeacherChangedParams, name string) email.ClassTeacherChangedParams {
				p.FullName = name
				return p
			}),
		email.SessionChanged: notificationPreparer(facts, sends, sw(notificationsdomain.EventSessionChanged), facts.Sessions,
			func(p email.SessionChangedParams, name string) email.SessionChangedParams {
				p.FullName = name
				return p
			}),
		email.SessionChangedByColleague: notificationPreparer(facts, sends, sw(notificationsdomain.EventContentShared), facts.ColleagueSessions,
			func(p email.SessionChangedByColleagueParams, name string) email.SessionChangedByColleagueParams {
				p.FullName = name
				return p
			}),
		email.SubmissionsDigest: notificationPreparer(facts, sends, sw(notificationsdomain.EventAttemptSubmitted), facts.Digest,
			func(p email.SubmissionsDigestParams, name string) email.SubmissionsDigestParams {
				p.FullName = name
				return p
			}),
		email.MessageReceived: notificationPreparer(facts, sends, sw(notificationsdomain.EventMessageReceived), facts.Message,
			func(p email.MessageReceivedParams, name string) email.MessageReceivedParams {
				p.FullName = name
				return p
			}),
		email.WeeklySummary: notificationPreparer(facts, sends, sw(notificationsdomain.EventSummaryWeekly), nil,
			func(p email.WeeklySummaryParams, name string) email.WeeklySummaryParams { p.FullName = name; return p }),
		email.AIAllowanceWarning: notificationPreparer(facts, sends, nil, facts.AllowanceWarning,
			func(p email.AIAllowanceWarningParams, name string) email.AIAllowanceWarningParams {
				p.FullName = name
				return p
			}),
		email.AICreditRequest: notificationPreparer(facts, sends, nil, facts.CreditRequest,
			func(p email.AICreditRequestParams, name string) email.AICreditRequestParams {
				p.FullName = name
				return p
			}),
		email.AICreditRequestDecided: notificationPreparer(facts, sends, nil, facts.CreditDecision,
			func(p email.AICreditRequestDecidedParams, name string) email.AICreditRequestDecidedParams {
				p.FullName = name
				return p
			}),
	})
	return preparers
}

// workPreparers are the Preparers of the emails about one student's own work,
// and of the digest of the ones a day had no room for (T-V11.14).
func workPreparers(facts NotificationFacts, sends func(event string) bool) email.Preparers {
	opened, due, ready := notificationsdomain.EventAssignmentOpened, notificationsdomain.EventAssignmentDueSoon, notificationsdomain.EventResultReady
	return email.Preparers{
		email.AssignmentRescheduled: notificationPreparer(facts, sends, &opened, facts.Rescheduled,
			func(p email.AssignmentRescheduledParams, name string) email.AssignmentRescheduledParams {
				p.FullName = name
				return p
			}),
		email.AssignmentReopened: notificationPreparer(facts, sends, &opened, facts.Reopened,
			func(p email.AssignmentReopenedParams, name string) email.AssignmentReopenedParams {
				p.FullName = name
				return p
			}),
		email.AssignmentDeleted: notificationPreparer(facts, sends, &opened, facts.Deleted,
			func(p email.AssignmentDeletedParams, name string) email.AssignmentDeletedParams {
				p.FullName = name
				return p
			}),
		email.AssignmentMissed: notificationPreparer(facts, sends, &due, facts.Missed,
			func(p email.AssignmentMissedParams, name string) email.AssignmentMissedParams {
				p.FullName = name
				return p
			}),
		email.AttemptExtended: notificationPreparer(facts, sends, &opened, facts.MoreTime,
			func(p email.AttemptExtendedParams, name string) email.AttemptExtendedParams {
				p.FullName = name
				return p
			}),
		email.AttemptReset: notificationPreparer(facts, sends, nil, facts.Reset,
			func(p email.AttemptResetParams, name string) email.AttemptResetParams { p.FullName = name; return p }),
		email.AttemptVoided: notificationPreparer(facts, sends, nil, facts.Voided,
			func(p email.AttemptVoidedParams, name string) email.AttemptVoidedParams { p.FullName = name; return p }),
		email.ResultChanged: notificationPreparer(facts, sends, &ready, facts.MarkChanged,
			func(p email.ResultChangedParams, name string) email.ResultChangedParams { p.FullName = name; return p }),
		email.StudentDigest: notificationPreparer(facts, nil, nil, nil,
			func(p email.StudentDigestParams, name string) email.StudentDigestParams { p.FullName = name; return p }),
	}
}

func notificationPreparer[P email.Params](facts NotificationFacts, sends func(string) bool, sw *notificationsdomain.Event, read notificationRead[P], greet func(P, string) P) email.Preparer {
	return email.PreparerFunc(func(ctx context.Context, d email.Draft) (email.Params, bool, error) {
		p, ok := d.Params.(P)
		if !ok || d.ToUserID == "" || (sends != nil && !sends(email.Event(p.Template()))) {
			return nil, false, nil
		}
		name, on, err := facts.Recipient(ctx, d.ToUserID, sw)
		if err != nil || !on {
			return nil, false, err
		}
		if read != nil {
			if p, ok, err = read(ctx, d.ToUserID, p, d.Now); err != nil || !ok {
				return nil, false, err
			}
		}
		return greet(p, name), true, nil
	})
}
