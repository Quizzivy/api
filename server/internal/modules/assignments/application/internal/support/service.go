package support

import (
	"context"
	"log/slog"
	"time"

	"quizzivy/internal/modules/assignments/application/ports"
	"quizzivy/internal/modules/assignments/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/cqrs"
)

// Service carries what the service handlers share: their ports and the helpers they call.
type Service struct {
	Repo     domain.Repository
	Notifier ports.Notifier
	Logger   *slog.Logger
	Schedule ports.ScheduleNudge
}

func NewService(repo domain.Repository) *Service {
	return &Service{Repo: repo}
}

// Nudge tells the notification scheduler, when there is one, that a write
// committed that can move a close.
func (s *Service) Nudge() {
	if s.Schedule != nil {
		s.Schedule.Nudge()
	}
}

// TellMoved tells the students whose close an extension of the assignment
// moved what it now is and that actorID moved it, after the extension has
// committed. A failure is logged and never returned.
func (s *Service) TellMoved(ctx context.Context, assignmentID, actorID string) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "assignment extended", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		moved, err := s.Repo.ClosesMoved(ctx, assignmentID, actorID)
		return extended(assignmentID, moved), err
	})
}

// TellGranted tells those of studentIDs whom an override gave time past the
// assignment's own close what their close now is and that actorID gave it,
// after the override has committed. A failure is logged and never returned.
func (s *Service) TellGranted(ctx context.Context, assignmentID, actorID string, studentIDs []string) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "assignment override", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		granted, err := s.Repo.ClosesGranted(ctx, assignmentID, actorID, studentIDs)
		return extended(assignmentID, granted), err
	})
}

// TellRescheduled tells the students whose window actorID moved away from was,
// and who have not handed in, what it now is, after the update has committed.
// A failure is logged and never returned.
func (s *Service) TellRescheduled(ctx context.Context, assignmentID, actorID string, was domain.Window, now time.Time) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "assignment rescheduled", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		moved, err := s.Repo.WindowMoved(ctx, assignmentID, actorID, was, now)
		return toEach(assignmentID, moved, notificationsdomain.RescheduledKey(assignmentID), notificationsdomain.Renew, func(closes time.Time) notificationsdomain.Params {
			return notificationsdomain.Rescheduled{Title: moved.Title, OpensAt: moved.OpensAt, ClosesAt: closes, TeacherName: moved.TeacherName}
		}), err
	})
}

// TellReopened tells the students who have not handed in that actorID opened the
// assignment again and when it now closes for them, after the reopening has
// committed. A failure is logged and never returned.
func (s *Service) TellReopened(ctx context.Context, assignmentID, actorID string, now time.Time) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "assignment reopened", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		open, err := s.Repo.Unfinished(ctx, assignmentID, actorID, now)
		return toEach(assignmentID, open, notificationsdomain.ReopenedKey(assignmentID), notificationsdomain.Renew, func(closes time.Time) notificationsdomain.Params {
			return notificationsdomain.Reopened{Title: open.Title, ClosesAt: closes, TeacherName: open.TeacherName}
		}), err
	})
}

// TellDeleted tells the students of tell that the assignment is gone, which
// leaves the notification nothing to open. A failure is logged and never
// returned.
func (s *Service) TellDeleted(ctx context.Context, assignmentID string, tell domain.Extension) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "assignment deleted", func(context.Context) ([]notificationscommand.Notify, error) {
		out := toEach(assignmentID, tell, notificationsdomain.DeletedKey(assignmentID), notificationsdomain.Replace, func(time.Time) notificationsdomain.Params {
			return notificationsdomain.Deleted{Title: tell.Title, TeacherName: tell.TeacherName}
		})
		for i := range out {
			out[i].Target = nil
		}
		return out, nil
	})
}

func extended(assignmentID string, e domain.Extension) []notificationscommand.Notify {
	return toEach(assignmentID, e, notificationsdomain.ExtendedKey(assignmentID), notificationsdomain.Replace, func(closes time.Time) notificationsdomain.Params {
		return notificationsdomain.Extended{Title: e.Title, ClosesAt: closes, TeacherName: e.TeacherName}
	})
}

// toEach is one notice for each student of e, which opens the assignment and
// says what params makes of the student's own close.
func toEach(assignmentID string, e domain.Extension, key string, merge notificationsdomain.Merge, params func(closes time.Time) notificationsdomain.Params) []notificationscommand.Notify {
	out := make([]notificationscommand.Notify, len(e.Students))
	for i, student := range e.Students {
		p := params(student.ClosesAt)
		out[i] = notificationscommand.Notify{
			UserID:    student.StudentID,
			Kind:      p.Kind(),
			Params:    p,
			Target:    &notificationsdomain.Target{Route: notificationsdomain.RouteStudentAssignment, AssignmentID: assignmentID},
			DedupeKey: key,
			Merge:     merge,
		}
	}
	return out
}
