//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"quizzivy/internal/modules/notifications/domain"
	timetabledomain "quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/platform/email"
)

// told stores a notice of w.class as the timetable's writer does: each move by
// the writer given, in the order given.
func (w *dueWorld) told(moves ...func(*timetabledomain.Notice)) string {
	w.t.Helper()
	var n timetabledomain.Notice
	for _, move := range moves {
		move(&n)
	}
	entries, err := json.Marshal(n.Entries)
	if err != nil {
		w.t.Fatal(err)
	}
	return w.id(`INSERT INTO app.class_session_notices (class_id, opened_at, entries, authors) VALUES ($1::uuid, $2, $3, $4::uuid[]) RETURNING id::text`,
		w.class, w.now, entries, n.Authors)
}

// changes is one session of w.class that by moved from one time to another, or
// cancelled with no other.
func (w *dueWorld) changes(id, by string, from time.Time, to *time.Time) func(*timetabledomain.Notice) {
	return func(n *timetabledomain.Notice) {
		room := "P.2"
		row := timetabledomain.Row{ID: id, ClassID: w.class, StartsAt: from, DurationMinutes: 90, Room: &room}
		found := timetabledomain.Found{ID: timetabledomain.OneOffID(id), Row: &row}
		fields := found.Fields()
		if fields.CancelledAt = &w.now; to != nil {
			fields.StartsAt, fields.CancelledAt = *to, nil
		}
		n.Take(found.Moved(timetabledomain.Edit{Fields: fields, Changed: true}), by, true, w.now)
	}
}

const (
	oneSession     = "0192a7c0-0000-7000-8000-0000000000b1"
	anotherSession = "0192a7c0-0000-7000-8000-0000000000b2"
)

// TestTheEmailAboutSessionsWaitsForTheTenMinutesAndTheStudentsSwitch queues one
// email for a notice however often it is brought up to date, ten minutes out and
// holding the notice's id alone; a student who turned Changes to sessions off
// gets the item and no email, and a teacher's follows Work with colleagues.
func TestTheEmailAboutSessionsWaitsForTheTenMinutesAndTheStudentsSwitch(t *testing.T) {
	w := newDueWorld(t)
	const notice = "0192a7c0-0000-7000-8000-0000000000d1"
	params := domain.SessionsChanged{ClassName: "Lớp thử", TeacherName: "Cô Lan", Changes: []domain.SessionChange{
		{Change: domain.SessionCancelled, StartsAt: w.now.Add(24 * time.Hour), DurationMinutes: 90}}}
	item := func(user string, byColleague bool) domain.Notice {
		p, route := params, domain.RouteStudentWeek
		if p.ByColleague = byColleague; byColleague {
			route = domain.RouteCalendar
		}
		return domain.Notice{UserID: user, Kind: p.Kind(), Params: p, Target: &domain.Target{Route: route, ClassID: w.class, Date: "2026-10-11"}, DedupeKey: domain.SessionsKey(notice)}
	}
	w.mail(item(w.student, false), w.now)
	w.mail(item(w.student, false), w.now.Add(4*time.Minute))
	w.mail(item(w.creator, true), w.now)
	for user, template := range map[string]string{w.student: "session_changed", w.creator: "session_changed_by_colleague"} {
		got := w.outbox(user)
		if len(got) != 1 || got[0].template != template || got[0].params != `{"noticeId": "`+notice+`"}` || !got[0].deliverAfter.Equal(w.now.Add(10*time.Minute)) {
			t.Errorf("%s is queued as %+v, want one row of the notice's id ten minutes out", template, got)
		}
	}
	off, colleague := w.user("student"), w.user("teacher")
	w.prefer(off, domain.EventSessionChanged, false)
	w.emailSwitch(colleague, domain.EventContentShared, true, false)
	w.mail(item(off, false), w.now)
	w.mail(item(colleague, true), w.now)
	if a, b := w.outbox(off), w.outbox(colleague); len(a) != 0 || len(b) != 0 {
		t.Errorf("a reader who turned the email off is queued %+v and %+v", a, b)
	}
}

// TestTheEmailAboutSessionsReadsHowTheyStandWhenItIsSent reads a notice as its
// email does: what a change took back is left out, the class's teacher reads a
// colleague's changes alone, and there is no email once every session told of is
// over, for a student who has left, for a teacher who no longer has the class,
// and for a class that is archived or gone.
func TestTheEmailAboutSessionsReadsHowTheyStandWhenItIsSent(t *testing.T) {
	w := newDueWorld(t)
	ctx, store := context.Background(), w.mailStore()
	colleague := w.user("teacher")
	w.exec(`UPDATE app.users SET display_name = 'Thầy Khoa' WHERE id = $1::uuid`, colleague)
	w.exec(`UPDATE app.users SET time_zone = 'America/Los_Angeles' WHERE id = $1::uuid`, w.student)
	first, later := w.now.Add(30*time.Hour), w.now.Add(54*time.Hour)
	id := w.told(w.changes(oneSession, colleague, first, &later), w.changes(anotherSession, w.creator, w.now.Add(20*time.Hour), nil))

	read := func(user string, now time.Time) (email.SessionChangedParams, bool) {
		t.Helper()
		p, ok, err := store.Sessions(ctx, user, email.SessionChangedParams{NoticeID: id}, now)
		if err != nil {
			t.Fatal(err)
		}
		return p, ok
	}
	asTeacher := func(user string) (email.SessionChangedByColleagueParams, bool) {
		t.Helper()
		p, ok, err := store.ColleagueSessions(ctx, user, email.SessionChangedByColleagueParams{NoticeID: id}, w.now)
		if err != nil {
			t.Fatal(err)
		}
		return p, ok
	}
	got, ok := read(w.student, w.now)
	if !ok || got.NoticeID != id || got.ClassName != "Lớp thử" || got.TeacherName != "Thành viên" || got.Count != 2 || got.More() != 0 ||
		got.Changes[0].Change != domain.SessionCancelled || got.Day.Format(time.DateOnly) != "2026-10-11" {
		t.Errorf("a student reads %+v (%v)", got, ok)
	}
	if c := got.Changes[1]; c.Change != domain.SessionEdited || !c.StartsAt.Equal(later) || !c.PreviousStartsAt.Equal(first) || !c.Altered("time") || *c.Room != "P.2" {
		t.Errorf("the moved session reads %+v", c)
	}
	if p, ok := asTeacher(w.creator); !ok || p.Count != 1 || p.TeacherName != "Thầy Khoa" || p.Changes[0].Change != domain.SessionEdited {
		t.Errorf("the class's teacher reads %+v (%v), want their colleague's change alone", p, ok)
	}
	if _, ok := asTeacher(colleague); ok {
		t.Error("a teacher who does not have the class is sent its sessions")
	}
	if got, ok := read(w.student, w.now.Add(40*time.Hour)); !ok || got.Count != 1 {
		t.Errorf("once the cancelled session is over the email reads %+v (%v)", got, ok)
	}
	if _, ok := read(w.student, w.now.Add(60*time.Hour)); ok {
		t.Error("an email held until both sessions were over is still sent")
	}

	back := w.now.Add(30 * time.Hour)
	id = w.told(w.changes(oneSession, colleague, first, &later), w.changes(oneSession, colleague, later, &back))
	if _, ok := read(w.student, w.now); ok {
		t.Error("a move taken back within the ten minutes is still emailed")
	}

	id = w.told(w.changes(oneSession, colleague, first, &later))
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1::uuid`, w.class)
	if _, ok := read(w.student, w.now); ok {
		t.Error("the students of an archived class are sent its sessions")
	}
	w.exec(`UPDATE app.classes SET archived_at = NULL WHERE id = $1::uuid`, w.class)
	w.exec(`DELETE FROM app.class_members WHERE user_id = $1::uuid`, w.student)
	if _, ok := read(w.student, w.now); ok {
		t.Error("a student who has left the class is sent its sessions")
	}
	w.exec(`DELETE FROM app.class_session_notices WHERE id = $1::uuid`, id)
	if _, ok := asTeacher(w.creator); ok {
		t.Error("a notice that is gone is sent")
	}
}

// TestALongNoticeListsTenChangesAndCountsTheRest keeps the email as short as the
// item in the app.
func TestALongNoticeListsTenChangesAndCountsTheRest(t *testing.T) {
	w := newDueWorld(t)
	var moves []func(*timetabledomain.Notice)
	for i := range 12 {
		moves = append(moves, w.changes("0192a7c0-0000-7000-8000-0000000001"+string(rune('a'+i%6))+string(rune('0'+i)), w.creator, w.now.Add(time.Duration(i+1)*24*time.Hour), nil))
	}
	p, ok, err := w.mailStore().Sessions(context.Background(), w.student, email.SessionChangedParams{NoticeID: w.told(moves[:10]...)}, w.now)
	if err != nil || !ok || p.Count != 10 || p.More() != 0 {
		t.Errorf("ten changes read %d, %d more (%v %v)", p.Count, p.More(), ok, err)
	}
	p, ok, err = w.mailStore().Sessions(context.Background(), w.student, email.SessionChangedParams{NoticeID: w.told(moves...)}, w.now)
	if err != nil || !ok || p.Count != 12 || len(p.Changes) != domain.MaxSessionChanges || p.More() != 2 {
		t.Errorf("twelve changes read %d, %d listed, %d more (%v %v)", p.Count, len(p.Changes), p.More(), ok, err)
	}
}
