package support

import (
	"context"
	"errors"
	"time"

	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/shared/cqrs"
)

// TellClass tells a class what its notice noticeID says, after the change that
// joined it has committed: every student, and the class's teacher where somebody
// else made a change. Each holds one item for the notice, which a later change
// brings up to date. An empty noticeID tells nobody, and a failure is logged and
// never returned.
func (s *Service) TellClass(ctx context.Context, noticeID string) {
	if noticeID == "" {
		return
	}
	cqrs.Announce(ctx, s.Notifier, s.Logger, "class sessions changed", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		notice, err := s.Repo.ClassNotice(ctx, noticeID)
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return notices(notice, s.Now()), nil
	})
}

func notices(n domain.ClassNotice, now time.Time) []notificationscommand.Notify {
	var out []notificationscommand.Notify
	changes := n.Changes(now)
	if len(changes) == 0 {
		return nil
	}
	for _, student := range n.Students {
		out = append(out, notice(n, student, changes, n.Author(""), notificationsdomain.RouteStudentWeek))
	}
	if n.Teacher == nil {
		return out
	}
	var theirs []domain.Change
	for _, c := range changes {
		if c.Theirs(n.Teacher.ID) {
			theirs = append(theirs, c)
		}
	}
	if len(theirs) > 0 {
		out = append(out, notice(n, *n.Teacher, theirs, n.Author(n.Teacher.ID), notificationsdomain.RouteCalendar))
	}
	return out
}

func notice(n domain.ClassNotice, reader domain.Reader, changes []domain.Change, author string, route notificationsdomain.Route) notificationscommand.Notify {
	params := notificationsdomain.SessionsChanged{
		ClassName: n.ClassName, TeacherName: n.Names[author], ByColleague: route == notificationsdomain.RouteCalendar,
	}
	for _, c := range changes {
		params.Changes = append(params.Changes, told(c))
	}
	return notificationscommand.Notify{
		UserID: reader.ID, Kind: params.Kind(), Params: params,
		Target:    &notificationsdomain.Target{Route: route, ClassID: n.ClassID, Date: changes[0].Meeting.StartsAt.In(domain.LocationOf(reader.Zone)).Format(time.DateOnly)},
		DedupeKey: notificationsdomain.SessionsKey(n.ID), Merge: notificationsdomain.Replace,
	}
}

func told(c domain.Change) notificationsdomain.SessionChange {
	out := notificationsdomain.SessionChange{
		Change: c.Change, StartsAt: c.Meeting.StartsAt, DurationMinutes: c.Meeting.DurationMinutes, Room: c.Meeting.Room, Fields: c.Fields, Note: c.Note,
	}
	if c.Previous != nil {
		out.PreviousStartsAt, out.PreviousRoom = &c.Previous.StartsAt, c.Previous.Room
	}
	if c.LastDate != nil {
		out.LastDate = new(c.LastDate.Format(time.DateOnly))
	}
	return out
}
