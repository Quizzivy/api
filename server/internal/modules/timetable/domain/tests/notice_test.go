package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/timetable/domain"
)

const (
	lan  = "0192a7c0-0000-7000-8000-0000000000a1"
	khoa = "0192a7c0-0000-7000-8000-0000000000a2"
)

// telling is a class's notice, from Monday 23 November 2026 at 10:00 on, and
// the session its writers change.
type telling struct {
	t      *testing.T
	now    time.Time
	notice domain.Notice
}

func newTelling(t *testing.T) *telling {
	t.Helper()
	return &telling{t: t, now: local(t, domain.DefaultZone, "2026-11-23 10:00")}
}

func (n *telling) by(note string) domain.Writer {
	w := domain.Writer{ActorID: lan, Now: n.now, Tell: domain.Telling{Notify: true}}
	if note != "" {
		w.Tell.Note = &note
	}
	return w
}

func (n *telling) take(m domain.Move, notify bool) bool {
	return n.notice.Take(m, lan, notify, n.now)
}

// says is the notice's lines, each as "change when (was when) [fields]", with
// what the email leaves out in brackets.
func (n *telling) says(want ...string) {
	n.t.Helper()
	var got []string
	at := func(v time.Time) string { return v.In(domain.LocationOf(domain.DefaultZone)).Format("02/01 15:04") }
	for _, c := range n.notice.Changes(n.now) {
		line := c.Change + " " + at(c.Meeting.StartsAt)
		if c.Previous != nil {
			line += fmt.Sprintf(" was %s %v", at(c.Previous.StartsAt), c.Fields)
		}
		if c.LastDate != nil {
			line += " last " + c.LastDate.Format("02/01")
		}
		if c.Note != nil {
			line += " note " + *c.Note
		}
		if !c.Net {
			line = "(" + line + ")"
		}
		got = append(got, line)
	}
	if strings.Join(got, "; ") != strings.Join(want, "; ") {
		n.t.Errorf("the class is told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// oneOff is a stored one-off session, and edited what a change makes of it.
type oneOff struct{ found domain.Found }

func (n *telling) oneOff(starts string) *oneOff {
	n.t.Helper()
	row := domain.Row{ID: "0192a7c0-0000-7000-8000-0000000000b1", ClassID: "class", StartsAt: local(n.t, domain.DefaultZone, starts), DurationMinutes: 90, Room: ptr("P.2")}
	return &oneOff{domain.Found{ID: domain.OneOffID(row.ID), Row: &row}}
}

func (o *oneOff) edit(change func(*domain.Row)) domain.Move {
	next := *o.found.Row
	change(&next)
	m := o.found.Moved(domain.Edit{Fields: domain.FieldsOf(next), Changed: true})
	o.found.Row = &next
	return m
}

func (n *telling) to(starts string) func(*domain.Row) {
	return func(r *domain.Row) { r.StartsAt = local(n.t, domain.DefaultZone, starts) }
}

func (n *telling) cancel(r *domain.Row) { r.CancelledAt = &n.now }

func restore(r *domain.Row) { r.CancelledAt = nil }

// TestTheChangesOfTenMinutesTellOnlyWhereASessionEndsUp follows one session
// through several changes in one notice: the class reads the time it knew
// beside the time that holds, and a change taken back is told in the app, where
// somebody may have read it, and left out of the email.
func TestTheChangesOfTenMinutesTellOnlyWhereASessionEndsUp(t *testing.T) {
	n := newTelling(t)
	o := n.oneOff("2026-11-25 18:00")
	n.take(o.edit(n.to("2026-11-26 18:00")), true)
	n.says("changed 26/11 18:00 was 25/11 18:00 [time]")
	n.take(o.edit(func(r *domain.Row) { n.to("2026-11-27 19:30")(r); r.Room = ptr("P.5"); r.DurationMinutes = 60 }), true)
	n.says("changed 27/11 19:30 was 25/11 18:00 [time length room]")
	n.take(o.edit(n.cancel), true)
	n.says("cancelled 25/11 18:00", "cancelled 27/11 19:30")
	n.take(o.edit(func(r *domain.Row) {
		restore(r)
		n.to("2026-11-25 18:00")(r)
		r.Room = ptr("P.2")
		r.DurationMinutes = 90
	}), true)
	n.says("(restored 25/11 18:00)")
	if len(n.notice.Entries) != 1 {
		t.Errorf("one session has %d entries", len(n.notice.Entries))
	}
}

func TestACancelledSessionIsToldAsRestoredAndANewOneAsAdded(t *testing.T) {
	n := newTelling(t)
	o := n.oneOff("2026-11-25 18:00")
	o.found.Row.CancelledAt = ptr(n.now.Add(-24 * time.Hour))
	if n.take(o.edit(n.to("2026-11-26 18:00")), true) {
		t.Error("moving a session that stays cancelled is told, want nothing: nobody comes to either time")
	}
	n.take(o.edit(restore), true)
	n.says("restored 26/11 18:00")

	n = newTelling(t)
	o = n.oneOff("2026-11-25 18:00")
	o.found.Row.Note = ptr("Mang tai nghe")
	n.take(domain.Created{Row: o.found.Row}.Move(n.by("Mang tai nghe")), true)
	n.says("added 25/11 18:00 note Mang tai nghe")
	n.take(o.edit(n.to("2026-11-26 18:00")), true)
	n.says("added 26/11 18:00 note Mang tai nghe")
	n.take(o.found.Deleted(), true)
	n.says("(cancelled 26/11 18:00)")
}

// TestASessionThatIsOverTellsNobody changes yesterday's session, and moves
// yesterday's to tomorrow, which is news.
func TestASessionThatIsOverTellsNobody(t *testing.T) {
	n := newTelling(t)
	o := n.oneOff("2026-11-22 18:00")
	if n.take(o.edit(func(r *domain.Row) { r.Room = ptr("P.9") }), true) || n.take(o.edit(n.cancel), true) || n.take(o.found.Deleted(), true) {
		t.Error("a change to a session that is over is told")
	}
	if n.take(n.oneOff("2026-11-23 08:00").edit(n.cancel), true) {
		t.Error("cancelling a session that ended at 9:30 this morning is told at 10:00")
	}
	if !n.take(n.oneOff("2026-11-23 09:00").edit(n.cancel), true) {
		t.Error("cancelling a session that is on until 10:30 tells nobody at 10:00")
	}
	n = newTelling(t)
	n.take(n.oneOff("2026-11-22 18:00").edit(n.to("2026-11-24 18:00")), true)
	n.says("changed 24/11 18:00 was 22/11 18:00 [time]")
}

// TestAChangeNobodyAskedToTellOnlyCorrectsWhatWasTold leaves the box clear: the
// class hears nothing, unless the open notice already told it another time.
func TestAChangeNobodyAskedToTellOnlyCorrectsWhatWasTold(t *testing.T) {
	n := newTelling(t)
	o := n.oneOff("2026-11-25 18:00")
	if n.take(o.edit(n.to("2026-11-26 18:00")), false) {
		t.Error("a change nobody asked to tell opened a notice")
	}
	n.take(o.edit(n.to("2026-11-27 18:00")), true)
	n.says("changed 27/11 18:00 was 26/11 18:00 [time]")
	if !n.take(o.edit(n.to("2026-11-28 18:00")), false) {
		t.Error("a silent change left the class with a time that no longer holds")
	}
	n.says("changed 28/11 18:00 was 26/11 18:00 [time]")
}

func TestANoteAloneIsAChange(t *testing.T) {
	n := newTelling(t)
	n.take(n.oneOff("2026-11-25 18:00").edit(func(r *domain.Row) { r.Note = ptr("Mang tai nghe") }), true)
	n.says("changed 25/11 18:00 was 25/11 18:00 [note] note Mang tai nghe")
}

func (n *telling) split(s domain.Series, change domain.SeriesChange, from string) (domain.Series, domain.Move) {
	n.t.Helper()
	split, err := s.SplitAt(change, date(from), date("2026-11-23"), nil)
	if err != nil {
		n.t.Fatal(err)
	}
	next := split.Next
	if !split.InPlace {
		next.ID = s.ID + "-next"
	}
	return next, s.Moved(split, next, n.by("Phòng 2 đang sửa"))
}

// TestAWholeSeriesIsOneLineAndTakesItsDatesWithIt moves one date of a Monday
// series, then the series: one line is told, with the first date still to come,
// and the date the change dropped is not told beside it. An earlier date, which
// the change leaves alone, is.
func TestAWholeSeriesIsOneLineAndTakesItsDatesWithIt(t *testing.T) {
	n := newTelling(t)
	s := weekly("0192a7c0-0000-7000-8000-0000000000c1", domain.DefaultZone, 1, "18:00", "2026-09-07", ptr("2027-01-11"))
	for _, day := range []string{"2026-11-23", "2026-12-07"} {
		found := domain.Found{ID: domain.OccurrenceID(s.ID, date(day)), Series: &s}
		fields := found.Fields()
		fields.StartsAt = fields.StartsAt.Add(time.Hour)
		n.take(found.Moved(domain.Edit{Fields: fields, Changed: true}), true)
	}
	n.says("changed 23/11 19:00 was 23/11 18:00 [time]", "changed 07/12 19:00 was 07/12 18:00 [time]")

	friday := domain.Weekday(5)
	next, move := n.split(s, domain.SeriesChange{Weekday: &friday}, "2026-11-30")
	n.take(move, true)
	n.says("changed 23/11 19:00 was 23/11 18:00 [time]", "weekly_changed 04/12 18:00 was 30/11 18:00 [time] note Phòng 2 đang sửa")

	room := domain.TextPatch{Set: true, Value: ptr("P.7")}
	_, move = n.split(next, domain.SeriesChange{Room: room}, "2026-11-30")
	n.take(move, true)
	n.says("changed 23/11 19:00 was 23/11 18:00 [time]", "weekly_changed 04/12 18:00 was 30/11 18:00 [time room] note Phòng 2 đang sửa")
}

func (n *telling) end(s domain.Series, last, note string) domain.Move {
	n.t.Helper()
	ending, err := s.EndOn(date(last), date("2026-11-23"))
	if err != nil {
		n.t.Fatal(err)
	}
	return s.Ended(ending, n.by(note))
}

// TestAnEndedSeriesNamesItsLastMeeting ends a Monday series on a Thursday: the
// last date told is the Monday before it. Ending it earlier replaces the line,
// and an end that takes no further date away leaves it.
func TestAnEndedSeriesNamesItsLastMeeting(t *testing.T) {
	n := newTelling(t)
	s := weekly("0192a7c0-0000-7000-8000-0000000000c1", domain.DefaultZone, 1, "18:00", "2026-09-07", ptr("2027-01-11"))
	if n.take(n.end(s, "2027-01-11", ""), true) {
		t.Error("an end that takes no date away is told")
	}
	n.take(n.end(s, "2026-12-24", "Hết chương trình"), true)
	n.says("weekly_ended 28/12 18:00 last 21/12 note Hết chương trình")
	s.EndsOn = ptr(date("2026-12-24"))
	n.take(n.end(s, "2026-12-10", ""), true)
	n.says("weekly_ended 14/12 18:00 last 07/12 note Hết chương trình")
	s.EndsOn = ptr(date("2026-12-10"))
	n.take(n.end(s, "2026-12-08", ""), true)
	n.says("weekly_ended 14/12 18:00 last 07/12 note Hết chương trình")
}

func TestASeriesAddedAndRemovedInOneNoticeIsTakenBack(t *testing.T) {
	n := newTelling(t)
	s := weekly("0192a7c0-0000-7000-8000-0000000000c1", domain.DefaultZone, 2, "18:00", "2026-11-24", nil)
	n.take(domain.Created{Series: &s}.Move(n.by("")), true)
	n.says("weekly_added 24/11 18:00")
	n.take(n.end(s, "2026-11-23", ""), true)
	n.says("(weekly_ended 24/11 18:00)")
}

// TestAStoppedSeriesThatNeverMetIsRemoved ends a Tuesday series that began on
// Saturday, two days ago: it has met on no date, so there is no last one to
// name.
func TestAStoppedSeriesThatNeverMetIsRemoved(t *testing.T) {
	n := newTelling(t)
	s := weekly("0192a7c0-0000-7000-8000-0000000000c1", domain.DefaultZone, 2, "18:00", "2026-11-21", nil)
	n.take(n.end(s, "2026-11-22", ""), true)
	n.says("weekly_ended 24/11 18:00")
}

// TestTheTeacherIsToldOfTheirColleaguesChangesOnly names the latest other
// writer to the class's own teacher, and the latest of all to its students.
func TestTheTeacherIsToldOfTheirColleaguesChangesOnly(t *testing.T) {
	n := newTelling(t)
	mine, theirs := n.oneOff("2026-11-25 18:00"), n.oneOff("2026-11-26 18:00")
	theirs.found.Row.ID = "0192a7c0-0000-7000-8000-0000000000b2"
	theirs.found.ID = domain.OneOffID(theirs.found.Row.ID)
	n.notice.Take(theirs.edit(n.cancel), khoa, true, n.now)
	n.notice.Take(mine.edit(n.cancel), lan, true, n.now)
	if got := n.notice.Author(""); got != lan {
		t.Errorf("the students read that %s made the change, want the latest", got)
	}
	if got := n.notice.Author(lan); got != khoa {
		t.Errorf("the teacher reads that %s made the change, want their colleague", got)
	}
	changes := n.notice.Changes(n.now)
	if changes[0].Theirs(lan) || !changes[1].Theirs(lan) || !changes[0].Theirs(khoa) {
		t.Errorf("the changes made by somebody else are read wrong: %+v", changes)
	}
	if (domain.Notice{Authors: []string{lan}}).Author(lan) != "" {
		t.Error("a teacher who made every change is named to themselves")
	}
}
