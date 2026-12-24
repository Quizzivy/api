package support

import (
	"context"
	"log/slog"
	"quizzivy/internal/modules/classes/application/ports"
	"quizzivy/internal/modules/classes/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
	"quizzivy/internal/shared/stats"
	"time"
)

// Service carries what the service handlers share: their ports and the helpers they call.
type Service struct {
	Repo        domain.Repository
	Stats       stats.Source
	ClassScores stats.ClassSource
	Avatars     ports.Avatars
	Schedules   ports.ScheduleSource
	Notifier    ports.Notifier
	Logger      *slog.Logger
	Now         func() time.Time
}

func NewService(repo domain.Repository, stats stats.Source) *Service {
	return &Service{Repo: repo, Stats: stats, Now: time.Now}
}

func (s *Service) AttachStats(ctx context.Context, scope access.Scope, members []domain.Member) error {
	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.UserID
	}
	byStudent, err := s.Stats.StudentStats(ctx, scope, ids)
	if err != nil {
		return err
	}
	for i := range members {
		members[i].Stats = byStudent[members[i].UserID]
	}
	return nil
}

// AttachAverage sets AverageScore on each class from one read of the classes'
// scores. Without a score source every class keeps none. The classes were
// reached by the caller already, so no scope is applied here.
func (s *Service) AttachAverage(ctx context.Context, classes ...*domain.Class) error {
	if s.ClassScores == nil || len(classes) == 0 {
		return nil
	}
	ids := make([]string, len(classes))
	for i, c := range classes {
		ids[i] = c.ID
	}
	scores, err := s.ClassScores.ClassScores(ctx, ids)
	if err != nil {
		return err
	}
	for _, c := range classes {
		if score, ok := scores[c.ID]; ok {
			c.AverageScore = &score
		}
	}
	return nil
}

// TellAdded tells a student that actorID put them in a class, and TellRemoved
// that they took them out of it, once either has committed. Nobody is told of
// what they did themselves, and a failure to tell is logged and never returned.
func (s *Service) TellAdded(ctx context.Context, classID, studentID, actorID string) {
	s.tellMember(ctx, "added to a class", classID, studentID, actorID, func(n domain.MemberNotice) notificationscommand.Notify {
		return notificationscommand.Notify{
			Kind:      notificationsdomain.ClassEnrolled,
			Params:    notificationsdomain.Enrolled{ClassName: n.ClassName, TeacherName: n.TeacherName},
			DedupeKey: notificationsdomain.EnrolledKey(classID),
		}
	})
}

// TellRemoved is TellAdded's other half.
func (s *Service) TellRemoved(ctx context.Context, classID, studentID, actorID string) {
	s.tellMember(ctx, "removed from a class", classID, studentID, actorID, func(n domain.MemberNotice) notificationscommand.Notify {
		return notificationscommand.Notify{
			Kind:      notificationsdomain.ClassRemoved,
			Params:    notificationsdomain.Removed{ClassName: n.ClassName, TeacherName: n.TeacherName},
			DedupeKey: notificationsdomain.RemovedKey(classID),
		}
	})
}

func (s *Service) tellMember(ctx context.Context, what, classID, studentID, actorID string, notice func(domain.MemberNotice) notificationscommand.Notify) {
	if studentID == actorID {
		return
	}
	cqrs.Announce(ctx, s.Notifier, s.Logger, what, func(ctx context.Context) ([]notificationscommand.Notify, error) {
		n, tell, err := s.Repo.MemberNotice(ctx, classID, studentID, actorID)
		if err != nil || !tell {
			return nil, err
		}
		out := notice(n)
		out.UserID, out.Merge = studentID, notificationsdomain.Renew
		out.Target = &notificationsdomain.Target{Route: notificationsdomain.RouteStudentClasses}
		return []notificationscommand.Notify{out}, nil
	})
}
