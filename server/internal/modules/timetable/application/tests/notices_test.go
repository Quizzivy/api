//go:build integration

package application_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/modules/timetable/application/command"
	"quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// mailbox is what the timetable tells, in place of the notifications module.
type mailbox struct {
	sent []notificationscommand.Notify
	err  error
}

func (m *mailbox) Handle(_ context.Context, n notificationscommand.Notify) (cqrs.Nothing, error) {
	m.sent = append(m.sent, n)
	return cqrs.Nothing{}, m.err
}

// take is what was told since the last take.
func (m *mailbox) take() []notificationscommand.Notify {
	out := m.sent
	m.sent = nil
	return out
}

func (w *world) told() *mailbox {
	m := &mailbox{}
	w.app.WithNotifier(m, slog.New(slog.DiscardHandler))
	return m
}

func (w *world) join(class, user string) {
	w.t.Helper()
	w.exec(`INSERT INTO app.class_members (class_id, user_id, joined_via, added_by) VALUES ($1, $2, 'admin', $2)`, class, user)
}

// everywhere is who, with an admin's reach.
func everywhere(who string) actor.Actor {
	a := by(who)
	a.Scope = access.Scope{UserID: who, All: true}
	return a
}

func (w *world) edit(who actor.Actor, id string, p domain.Patch, notify bool) domain.Session {
	w.t.Helper()
	s, err := w.app.Commands.UpdateSession.Handle(context.Background(), command.UpdateSession{Actor: who, SessionID: id, Patch: p, Notify: notify})
	if err != nil {
		w.t.Fatalf("patching %s: %v", id, err)
	}
	return s
}

func startsAt(clock string) domain.Patch {
	c, err := domain.ParseClock(clock)
	if err != nil {
		panic(err)
	}
	return domain.Patch{Start: &c}
}

func params(n notificationscommand.Notify) notificationsdomain.SessionsChanged {
	return n.Params.(notificationsdomain.SessionsChanged)
}

// TestAClassIsToldOnceOfTheChangesOfTenMinutes changes two sessions of a class
// through a colleague: each student who can sign in, and the class's own
// teacher, hold one item, whose second telling has both changes; a change ten
// minutes after the first opens another. The week a link opens is read in the
// reader's own zone.
func TestAClassIsToldOnceOfTheChangesOfTenMinutes(t *testing.T) {
	w := newWorld(t)
	box := w.told()
	class := w.class(w.a, ptr("P.2"))
	near, far, gone := w.student(), w.student(), w.student()
	for _, s := range []string{near, far, gone} {
		w.join(class, s)
	}
	w.exec(`UPDATE app.users SET time_zone = 'America/Los_Angeles' WHERE id = $1::uuid`, far)
	w.exec(`UPDATE app.users SET disabled_at = now() WHERE id = $1::uuid`, gone)
	first, second := w.create(w.a, class, once("2026-11-30", "09:00")), w.create(w.a, class, once("2026-12-02", "18:00"))
	if got := box.take(); len(got) != 0 {
		t.Fatalf("sessions added without asking to tell the class told %d readers", len(got))
	}

	colleague := everywhere(w.b)
	w.edit(colleague, first.ID.String(), startsAt("10:30"), true)
	got := box.take()
	if len(got) != 3 {
		t.Fatalf("the first change told %d readers, want two students and the teacher", len(got))
	}
	slices.SortFunc(got[:2], func(a, b notificationscommand.Notify) int {
		return map[string]int{near: 0, far: 1}[a.UserID] - map[string]int{near: 0, far: 1}[b.UserID]
	})
	for i, want := range []struct {
		user string
		kind notificationsdomain.Kind
		to   notificationsdomain.Target
	}{
		{near, notificationsdomain.SessionChanged, notificationsdomain.Target{Route: notificationsdomain.RouteStudentWeek, ClassID: class, Date: "2026-11-30"}},
		{far, notificationsdomain.SessionChanged, notificationsdomain.Target{Route: notificationsdomain.RouteStudentWeek, ClassID: class, Date: "2026-11-29"}},
		{w.a, notificationsdomain.SessionChangedByColleague, notificationsdomain.Target{Route: notificationsdomain.RouteCalendar, ClassID: class, Date: "2026-11-30"}},
	} {
		n, p := got[i], params(got[i])
		if n.UserID != want.user || n.Kind != want.kind || *n.Target != want.to || n.Merge != notificationsdomain.Replace || n.DedupeKey != got[0].DedupeKey {
			t.Errorf("reader %d is told %+v (to %+v), want %+v", i, n, n.Target, want)
		}
		if p.TeacherName != "Thầy Bình "+w.marker || len(p.Changes) != 1 || p.Changes[0].Change != notificationsdomain.SessionEdited ||
			!p.Changes[0].StartsAt.Equal(at("2026-11-30 10:30")) || !p.Changes[0].PreviousStartsAt.Equal(at("2026-11-30 09:00")) || *p.Changes[0].Room != "P.2" {
			t.Errorf("reader %d reads %+v", i, p)
		}
	}
	key := got[0].DedupeKey

	w.now = w.now.Add(9 * time.Minute)
	w.edit(by(w.a), second.ID.String(), domain.Patch{Cancelled: ptr(true)}, true)
	got = box.take()
	if len(got) != 3 || got[0].DedupeKey != key || len(params(got[0]).Changes) != 2 || params(got[0]).TeacherName != "Cô An "+w.marker {
		t.Fatalf("a change nine minutes later tells %+v, want the same item with both changes, by the latest writer", got)
	}
	if theirs := params(got[2]); len(theirs.Changes) != 1 || theirs.TeacherName != "Thầy Bình "+w.marker {
		t.Errorf("the class's teacher reads %+v, want their colleague's change alone", theirs)
	}

	w.now = w.now.Add(time.Minute)
	w.edit(by(w.a), second.ID.String(), domain.Patch{Cancelled: ptr(false)}, true)
	got = box.take()
	if len(got) != 2 || got[0].DedupeKey == key || len(params(got[0]).Changes) != 1 || params(got[0]).Changes[0].Change != notificationsdomain.SessionRestored {
		t.Errorf("a change ten minutes after the first tells %+v, want the students alone, in a new item", got)
	}
}

// TestEveryWriterOfSessionsTellsTheClass adds, changes, ends, removes and
// deletes, each with the note its writer gave, and tells nobody of a change
// that was not asked to be told, that altered nothing or that failed.
func TestEveryWriterOfSessionsTellsTheClass(t *testing.T) {
	w := newWorld(t)
	box := w.told()
	ctx := context.Background()
	class := w.class(w.a, nil)
	w.join(class, w.student())
	one := func(what string, wants ...string) notificationsdomain.SessionChange {
		t.Helper()
		got := box.take()
		if len(got) != 1 {
			t.Fatalf("%s told %d readers, want the class's one student and not the teacher who did it", what, len(got))
		}
		var changes []string
		for _, c := range params(got[0]).Changes {
			changes = append(changes, c.Change)
		}
		if !slices.Equal(changes, wants) {
			t.Fatalf("%s is told as %v, want %v", what, changes, wants)
		}
		w.now = w.now.Add(domain.NoticeWindow)
		return params(got[0]).Changes[len(wants)-1]
	}
	create := func(d domain.Draft, note string) domain.Session {
		t.Helper()
		s, err := w.app.Commands.CreateSession.Handle(ctx, command.CreateSession{Actor: by(w.a), ClassID: class, Draft: d, Note: &note, Notify: true})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	extra := create(once("2026-11-28", "08:00"), "  Buổi học bù ")
	if c := one("a one-off", notificationsdomain.SessionAdded); c.Note == nil || *c.Note != "Buổi học bù" || extra.Note == nil || *extra.Note != "Buổi học bù" {
		t.Errorf("the one-off's note is told as %v and kept as %v", c.Note, extra.Note)
	}
	series := create(weekly("2026-11-25", "18:00"), "Lịch mới")
	if c := one("a weekly session", notificationsdomain.WeeklyAdded); c.Note == nil || *c.Note != "Lịch mới" || !c.StartsAt.Equal(at("2026-11-25 18:00")) || series.Note != nil {
		t.Errorf("the weekly session is told as %+v, and its first date holds the note %v", c, series.Note)
	}
	later, _ := domain.ParseClock("19:00")
	edited, err := w.app.Commands.UpdateSeries.Handle(ctx, command.UpdateSeries{
		Actor: by(w.a), SeriesID: series.Series.ID, FromDate: day("2026-12-02"), Change: domain.SeriesChange{Start: &later}, Note: ptr("Đổi giờ"), Notify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if c := one("a change to the whole series", notificationsdomain.WeeklyChanged); *c.Note != "Đổi giờ" || !c.PreviousStartsAt.Equal(at("2026-12-02 18:00")) || !c.StartsAt.Equal(at("2026-12-02 19:00")) {
		t.Errorf("the change to the series is told as %+v", c)
	}
	end := func(last string, notify bool) {
		t.Helper()
		if _, err := w.app.Commands.EndSeries.Handle(ctx, command.EndSeries{Actor: by(w.a), SeriesID: edited.Series.ID, LastDate: day(last), Note: ptr("Hết khoá"), Notify: notify}); err != nil {
			t.Fatal(err)
		}
	}
	end("2026-12-20", true)
	if c := one("the end of a series", notificationsdomain.WeeklyEnded); *c.LastDate != "2026-12-16" || *c.Note != "Hết khoá" {
		t.Errorf("the end is told as %+v, want its last Wednesday", c)
	}
	end("2026-12-20", true)
	end("2026-12-10", false)
	w.edit(by(w.a), extra.ID.String(), domain.Patch{}, true)
	w.edit(by(w.a), extra.ID.String(), startsAt("08:30"), false)
	if _, err := w.app.Commands.UpdateSession.Handle(ctx, command.UpdateSession{Actor: by(w.b), SessionID: extra.ID.String(), Patch: startsAt("09:00"), Notify: true}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a teacher who does not reach the class: %v", err)
	}
	if got := box.take(); len(got) != 0 {
		t.Errorf("a change that altered nothing, failed or was not asked to be told is told: %+v", got)
	}
	if _, err := w.app.Commands.DeleteSession.Handle(ctx, command.DeleteSession{Actor: by(w.a), SessionID: extra.ID.String(), Notify: true}); err != nil {
		t.Fatal(err)
	}
	if c := one("a deleted one-off", notificationsdomain.SessionCancelled); !c.StartsAt.Equal(at("2026-11-28 08:30")) {
		t.Errorf("the deleted session is told at %s", c.StartsAt)
	}
}

// TestAClassThatCannotBeToldStillKeepsTheChange fails when a telling that goes
// wrong undoes the change or is answered as its failure, and when an archived
// class is told.
func TestAClassThatCannotBeToldStillKeepsTheChange(t *testing.T) {
	w := newWorld(t)
	box := w.told()
	box.err = errors.New("the notifications module is down")
	class := w.class(w.a, nil)
	w.join(class, w.student())
	s := w.create(w.a, class, once("2026-11-28", "08:00"))
	if got := w.edit(by(w.a), s.ID.String(), startsAt("09:00"), true); !got.StartsAt.Equal(at("2026-11-28 09:00")) || len(box.take()) != 1 {
		t.Errorf("the session starts at %s", got.StartsAt)
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1::uuid`, class)
	w.edit(by(w.a), s.ID.String(), startsAt("10:00"), true)
	if got := box.take(); len(got) != 0 {
		t.Errorf("an archived class is told %+v", got)
	}
}

// TestAClassesOldNoticesGoWhenItsNextOneOpens keeps a class's notices for
// thirty days and leaves another class's alone.
func TestAClassesOldNoticesGoWhenItsNextOneOpens(t *testing.T) {
	w := newWorld(t)
	w.told()
	class, other := w.class(w.a, nil), w.class(w.a, nil)
	s, theirs := w.create(w.a, class, once("2027-02-20", "08:00")), w.create(w.a, other, once("2027-02-20", "08:00"))
	kept := func(class string) (n int) {
		t.Helper()
		if err := w.tx.QueryRow(context.Background(), `SELECT count(*) FROM app.class_session_notices WHERE class_id = $1::uuid`, class).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	w.edit(by(w.a), s.ID.String(), startsAt("09:00"), true)
	w.edit(by(w.a), theirs.ID.String(), startsAt("09:00"), true)
	w.now = w.now.Add(20 * 24 * time.Hour)
	w.edit(by(w.a), s.ID.String(), startsAt("10:00"), true)
	if kept(class) != 2 {
		t.Errorf("the class keeps %d notices after twenty days, want both", kept(class))
	}
	w.now = w.now.Add(11 * 24 * time.Hour)
	w.edit(by(w.a), s.ID.String(), startsAt("11:00"), true)
	if kept(class) != 2 || kept(other) != 1 {
		t.Errorf("after thirty-one days the class keeps %d notices and the other %d, want the latest two and one", kept(class), kept(other))
	}
}
