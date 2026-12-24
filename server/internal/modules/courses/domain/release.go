// Package domain holds the courses module's rules: a course, owned by a
// teacher, is units of ordered lessons that open by rule, and each student's
// progress through them.
package domain

import "time"

// ReleaseRule is what opens a unit to a class.
type ReleaseRule string

const (
	// ReleaseOpen opens a unit with the course.
	ReleaseOpen ReleaseRule = "open"
	// ReleaseAfterPrevious opens it once the unit before it is done.
	ReleaseAfterPrevious ReleaseRule = "after_previous"
	// ReleaseOnDate opens it on a date.
	ReleaseOnDate ReleaseRule = "on_date"
)

// Pace is how fast a class goes through a course's units.
type Pace string

const (
	SelfPaced Pace = "self_paced"
	// UnitPerWeek also holds each unit back to its week, counted from the
	// class's start day.
	UnitPerWeek Pace = "unit_per_week"
)

// UnitOutline is one unit of a course, in course order. ReleaseOn is set only
// for ReleaseOnDate.
type UnitOutline struct {
	ID        string
	Title     string
	Rule      ReleaseRule
	ReleaseOn Date
	Lessons   []LessonOutline
}

// LessonOutline is one published lesson of a unit, in unit order. A draft is
// left out of an outline: no student sees one, and none holds another back.
type LessonOutline struct {
	ID          string
	Title       string
	PublishedAt time.Time
}

// Date is a calendar day with no time zone. The zero Date is no day.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

func (d Date) in(zone *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, zone)
}

func (d Date) addDays(n int) Date {
	year, month, day := time.Date(d.Year, d.Month, d.Day+n, 0, 0, 0, 0, time.UTC).Date()
	return Date{year, month, day}
}

// Taking is one student's hold on a course: how their class has it, the time
// zone their days run in, and when they finished each lesson, by lesson id.
// StartedUnits counts the units, from the first, that the class's start day and
// pace had let through when either last changed: neither holds them back again.
type Taking struct {
	StartsOn     Date
	AssignedAt   time.Time
	Pace         Pace
	StartedUnits int
	Zone         *time.Location
	Finished     map[string]time.Time
}

type UnitState string

const (
	UnitDone   UnitState = "done"
	UnitOpen   UnitState = "open"
	UnitLocked UnitState = "locked"
)

// LockReason is why a unit is locked: the unit before it, a date, or the
// class's pace.
type LockReason string

const (
	LockedAfterUnit LockReason = "after_unit"
	LockedOnDate    LockReason = "on_date"
	LockedByPace    LockReason = "pace"
)

type LessonState string

const (
	LessonDone LessonState = "done"
	// LessonCurrent is the first open lesson of the course that is not done.
	LessonCurrent   LessonState = "current"
	LessonAvailable LessonState = "available"
	LessonLocked    LessonState = "locked"
)

// UnitRelease is where a student stands with one unit. Reason is set only when
// it is locked, and OpensOn only when a day alone will open it. OpenedAt is when
// it opened, and zero while it is locked. Lessons answers for each lesson of the
// outline, in its order.
type UnitRelease struct {
	State    UnitState
	Reason   LockReason
	OpensOn  Date
	OpenedAt time.Time
	Lessons  []LessonRelease
}

// LessonRelease is where a student stands with one lesson. OpenedAt is when it
// opened to them, and zero while it is locked. A New lesson was published after
// the student had finished its unit, and is not done.
type LessonRelease struct {
	State    LessonState
	OpenedAt time.Time
	New      bool
}

// Release answers what of a course is open to a student at now. It is the only
// place that decides it: the student's pages, the gate in front of a test and
// the reach of a lesson's media all ask it.
//
// A unit opens when its rule holds, once the class has started and its week has
// come. Inside an open unit a lesson opens when the ones before it are done.
// What has opened stays open: a lesson published late joins the course where
// its teacher put it and locks nothing a student had already reached, and a
// start day moved later closes no unit the class had started.
func Release(units []UnitOutline, taking Taking, now time.Time) []UnitRelease {
	released := make([]UnitRelease, len(units))
	var previous opening
	current := false
	for i, unit := range units {
		day, reason := unitDay(unit, taking, i)
		from := taking.AssignedAt
		if day != (Date{}) {
			from = latest(from, day.in(taking.Zone))
		}
		opened := opening{at: from, ok: !from.After(now)}
		if unit.Rule == ReleaseAfterPrevious && i > 0 {
			opened = opening{}
			if previous.ok {
				opened = doneSince(units[i-1].Lessons, taking.Finished, latest(from, previous.at), now)
			}
		}
		released[i] = unitRelease(unit, taking.Finished, opened, now, &current)
		if !opened.ok {
			released[i].Reason, released[i].OpensOn = lock(units, taking.Finished, i, previous, day, reason)
			if i > 0 && released[i].Reason == LockedAfterUnit && len(units[i-1].Lessons) == 0 {
				released[i].Reason, released[i].OpensOn = released[i-1].Reason, released[i-1].OpensOn
			}
		}
		previous = opened
	}
	return released
}

// opening is the moment something opened, or not ok while it has not.
type opening struct {
	at time.Time
	ok bool
}

// unitDay is the day that alone would open a unit: the latest of the class's
// start, the unit's own date and its week. A unit the class has started waits
// for its own date only, and for no day when it has none.
func unitDay(unit UnitOutline, taking Taking, i int) (Date, LockReason) {
	started := i < taking.StartedUnits
	day, reason := taking.StartsOn, LockedOnDate
	if started {
		day = Date{}
	}
	if unit.Rule == ReleaseOnDate && (day == Date{} || unit.ReleaseOn.in(time.UTC).After(day.in(time.UTC))) {
		day = unit.ReleaseOn
	}
	if !started && taking.Pace == UnitPerWeek {
		if week := taking.StartsOn.addDays(7 * i); week.in(time.UTC).After(day.in(time.UTC)) {
			day, reason = week, LockedByPace
		}
	}
	return day, reason
}

// lock says why a unit is closed. One that waits for the unit before it names
// no day, since none would open it by itself. Release gives one behind a unit
// with no lesson that unit's own reason, since there is nothing there to finish.
func lock(units []UnitOutline, finished map[string]time.Time, i int, previous opening, day Date, reason LockReason) (LockReason, Date) {
	if units[i].Rule == ReleaseAfterPrevious && i > 0 && (!previous.ok || !allDone(units[i-1].Lessons, finished)) {
		return LockedAfterUnit, Date{}
	}
	return reason, day
}

func unitRelease(unit UnitOutline, finished map[string]time.Time, opened opening, now time.Time, current *bool) UnitRelease {
	released := UnitRelease{State: UnitLocked, Lessons: make([]LessonRelease, len(unit.Lessons))}
	if opened.ok {
		released.State, released.OpenedAt = UnitOpen, opened.at
		if len(unit.Lessons) > 0 && allDone(unit.Lessons, finished) {
			released.State = UnitDone
		}
	}
	for i, lesson := range unit.Lessons {
		reached := opening{}
		if opened.ok {
			reached = doneSince(unit.Lessons[:i], finished, latest(opened.at, lesson.PublishedAt), now)
		}
		released.Lessons[i] = LessonRelease{State: LessonLocked, OpenedAt: reached.at, New: isNew(unit.Lessons, finished, opened, lesson)}
		switch {
		case !finished[lesson.ID].IsZero():
			released.Lessons[i].State = LessonDone
		case !reached.ok:
		case !*current:
			released.Lessons[i].State, *current = LessonCurrent, true
		default:
			released.Lessons[i].State = LessonAvailable
		}
	}
	return released
}

func isNew(unit []LessonOutline, finished map[string]time.Time, opened opening, lesson LessonOutline) bool {
	if !opened.ok || !finished[lesson.ID].IsZero() {
		return false
	}
	before := lesson.PublishedAt.Add(-1)
	for _, other := range unit {
		if done := finished[other.ID]; !done.IsZero() && !done.After(before) {
			return doneSince(unit, finished, opened.at, before).ok
		}
	}
	return false
}

// doneSince answers the first moment, from from to now, at which every lesson
// published by then was done. Only finishing a lesson can make that true, so
// from and the moments of finishing are the only ones to try.
func doneSince(lessons []LessonOutline, finished map[string]time.Time, from, now time.Time) opening {
	first := opening{}
	try := func(at time.Time) {
		if at.Before(from) || at.After(now) || (first.ok && !at.Before(first.at)) {
			return
		}
		for _, lesson := range lessons {
			done := finished[lesson.ID]
			if !lesson.PublishedAt.After(at) && (done.IsZero() || done.After(at)) {
				return
			}
		}
		first = opening{at: at, ok: true}
	}
	try(from)
	for _, lesson := range lessons {
		if done := finished[lesson.ID]; !done.IsZero() {
			try(done)
		}
	}
	return first
}

func allDone(lessons []LessonOutline, finished map[string]time.Time) bool {
	for _, lesson := range lessons {
		if finished[lesson.ID].IsZero() {
			return false
		}
	}
	return true
}

func latest(times ...time.Time) time.Time {
	last := times[0]
	for _, t := range times[1:] {
		if t.After(last) {
			last = t
		}
	}
	return last
}
