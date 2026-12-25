package repositories

import (
	"context"
	"time"

	"quizzivy/internal/modules/notifications/domain"
	timetabledomain "quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/platform/email"
	"quizzivy/internal/shared/visibility"
)

// Sessions reads what a class's notice tells the student userID at now: the
// changes that still stand, about sessions still to come. It answers false when
// there is none, when the class is archived, and when they have left it.
func (m *Mail) Sessions(ctx context.Context, userID string, p email.SessionChangedParams, now time.Time) (email.SessionChangedParams, bool, error) {
	read, ok, err := m.sessions(ctx, userID, p.NoticeID, `EXISTS (SELECT 1 FROM app.class_members m WHERE m.class_id = c.id AND m.user_id = $1::uuid)
		   AND EXISTS (SELECT 1 FROM app.users s WHERE s.id = $1::uuid AND `+visibility.StudentLike("s")+`)`,
		func(timetabledomain.Change) bool { return true }, "", now)
	if !ok || err != nil {
		return p, false, err
	}
	p.SessionNotice = read
	return p, true, nil
}

// ColleagueSessions reads what a class's notice tells userID, who teaches it, of
// the changes other people made, as Sessions does for a student. It answers
// false once somebody else teaches the class.
func (m *Mail) ColleagueSessions(ctx context.Context, userID string, p email.SessionChangedByColleagueParams, now time.Time) (email.SessionChangedByColleagueParams, bool, error) {
	read, ok, err := m.sessions(ctx, userID, p.NoticeID, `c.teacher_id = $1::uuid`,
		func(c timetabledomain.Change) bool { return c.Theirs(userID) }, userID, now)
	if !ok || err != nil {
		return p, false, err
	}
	p.SessionNotice = read
	return p, true, nil
}

func (m *Mail) sessions(ctx context.Context, userID, noticeID, reaches string, tells func(timetabledomain.Change) bool, except string, now time.Time) (email.SessionNotice, bool, error) {
	var out email.SessionNotice
	var notice timetabledomain.Notice
	var names map[string]string
	var zone string
	ok, err := one(m.QueryRow(ctx, `
		SELECT c.name, n.entries, n.authors::text[],
		       coalesce((SELECT jsonb_object_agg(w.id, coalesce(nullif(w.display_name, ''), w.full_name))
		                   FROM app.users w WHERE w.id = ANY(n.authors)), '{}'),
		       coalesce((SELECT u.time_zone FROM app.users u WHERE u.id = $1::uuid), $3::text)
		  FROM app.class_session_notices n
		  JOIN app.classes c ON c.id = n.class_id AND c.archived_at IS NULL
		 WHERE n.id = $2::uuid AND `+reaches, userID, noticeID, domain.DefaultZone).
		Scan(&out.ClassName, &notice.Entries, &notice.Authors, &names, &zone), "sessions")
	if !ok || err != nil {
		return out, false, err
	}
	for _, c := range notice.Changes(now) {
		if !c.Net || !tells(c) {
			continue
		}
		if out.Count++; out.Count <= domain.MaxSessionChanges {
			out.Changes = append(out.Changes, sessionLine(c))
		}
	}
	if out.Count == 0 {
		return out, false, nil
	}
	out.TeacherName = names[notice.Author(except)]
	out.Day = timetabledomain.Day(out.Changes[0].StartsAt.In(timetabledomain.LocationOf(zone)))
	return out, true, nil
}

func sessionLine(c timetabledomain.Change) email.SessionLine {
	out := email.SessionLine{
		Change: c.Change, StartsAt: c.Meeting.StartsAt, DurationMinutes: c.Meeting.DurationMinutes, Room: c.Meeting.Room, Fields: c.Fields,
		LastDate: c.LastDate, Note: c.Note,
	}
	if c.Previous != nil {
		out.PreviousStartsAt, out.PreviousRoom = c.Previous.StartsAt, c.Previous.Room
	}
	return out
}
