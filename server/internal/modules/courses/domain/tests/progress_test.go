package domain_test

import (
	"fmt"
	"testing"
	"time"

	"quizzivy/internal/modules/courses/domain"
)

func taking(paced bool, finished map[string]time.Time) domain.Taking {
	t := domain.Taking{StartsOn: on(4), AssignedAt: at(2, 9), Pace: domain.SelfPaced, Zone: saigon, Finished: finished}
	if paced {
		t.Pace = domain.UnitPerWeek
	}
	return t
}

func TestALockedLessonNamesWhatComesFirst(t *testing.T) {
	type finished = map[string]time.Time
	const open, after = domain.ReleaseOpen, domain.ReleaseAfterPrevious
	course := []domain.UnitOutline{unit(open, "a", "b", "c"), unit(after), unit(after, "d"), dated(20, "e")}
	for name, c := range map[string]struct {
		units    []domain.UnitOutline
		finished finished
		paced    bool
		lesson   string
		want     string
	}{
		"an open lesson":                    {units: course, lesson: "a", want: "open"},
		"a lesson done":                     {units: course, finished: finished{"a": at(5, 9)}, lesson: "a", want: "open"},
		"the first one not done":            {units: course, finished: finished{"a": at(5, 9)}, lesson: "c", want: "after_lesson in 1: b, unit 0, day 0"},
		"a unit, past one with no lesson":   {units: course, lesson: "d", want: "after_unit in 2: , unit 1, day 0"},
		"a day":                             {units: course, lesson: "e", want: "on_date in 3: , unit 0, day 20"},
		"the class's week":                  {units: []domain.UnitOutline{unit(open, "a"), unit(open, "b")}, paced: true, lesson: "b", want: "pace in 2: , unit 0, day 11"},
		"the day an empty unit waits for":   {units: []domain.UnitOutline{dated(20), unit(after, "a")}, lesson: "a", want: "on_date in 1: , unit 0, day 20"},
		"a lesson the course does not have": {units: course, lesson: "z", want: "open"},
	} {
		got := "open"
		if lock := (domain.Taken{Units: c.units, Taking: ptr(taking(c.paced, c.finished))}).Locked(c.lesson, at(6, 12)); lock != nil {
			got = fmt.Sprintf("%s in %d: %s, unit %d, day %d", lock.Reason, lock.UnitNo, lock.LessonID, lock.AfterUnitNo, lock.OpensOn.Day)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestALessonIsNewInAUnitTheStudentHadFinished(t *testing.T) {
	type finished = map[string]time.Time
	for name, c := range map[string]struct {
		published time.Time
		finished  finished
		want      bool
	}{
		"published after the unit was finished":  {published: at(8, 9), finished: finished{"a": at(5, 9), "b": at(6, 9)}, want: true},
		"published while it was not":             {published: at(5, 12), finished: finished{"a": at(5, 9), "b": at(6, 9)}},
		"published before anything was finished": {published: at(4, 9), finished: finished{"a": at(5, 9), "b": at(6, 9)}},
		"done since":                             {published: at(8, 9), finished: finished{"a": at(5, 9), "b": at(6, 9), "late": at(8, 10)}},
		"in a unit not finished":                 {published: at(8, 9), finished: finished{"a": at(5, 9)}},
		"in a unit nobody had begun":             {published: at(8, 9)},
	} {
		units := []domain.UnitOutline{late(unit(domain.ReleaseOpen, "a", "late", "b"), "late", c.published)}
		if got := domain.Release(units, taking(false, c.finished), at(9, 9))[0].Lessons[1].New; got != c.want {
			t.Errorf("%s: new %v", name, got)
		}
	}
}

func TestWhoNeedsALook(t *testing.T) {
	type finished = map[string]time.Time
	const open, after = domain.ReleaseOpen, domain.ReleaseAfterPrevious
	weekly := []domain.UnitOutline{unit(open, "a", "b"), unit(after, "c"), unit(after), unit(after, "d")}
	for name, c := range map[string]struct {
		units    []domain.UnitOutline
		finished finished
		paced    bool
		joined   time.Time
		now      time.Time
		want     string
	}{
		"before the class starts":               {units: weekly, now: at(3, 12), want: "0/4  in 0"},
		"two days in, nothing done":             {units: weekly, now: at(6, 23), want: "0/4 a in 1"},
		"three days in, nothing done":           {units: weekly, now: at(7, 0), want: "0/4 a in 1 not_started 3"},
		"came into the class yesterday":         {units: weekly, joined: at(9, 9), now: at(10, 9), want: "0/4 a in 1"},
		"on one lesson for two days":            {units: weekly, finished: finished{"a": at(5, 23)}, now: at(7, 23), want: "1/4 b in 1"},
		"on one lesson for three":               {units: weekly, finished: finished{"a": at(5, 23)}, now: at(8, 0), want: "1/4 b in 1 stuck 3"},
		"a unit behind the week":                {units: weekly, finished: finished{"a": at(10, 9)}, paced: true, now: at(11, 9), want: "1/4 b in 1 behind_pace 1, 1 behind"},
		"a unit with no lesson is not one more": {units: weekly, finished: finished{"a": at(24, 9)}, paced: true, now: at(25, 9), want: "1/4 b in 1 behind_pace 1, 2 behind"},
		"on the week's unit":                    {units: weekly, finished: finished{"a": at(5, 9), "b": at(10, 9)}, paced: true, now: at(11, 9), want: "2/4 c in 2"},
		"nothing but a date ahead": {units: []domain.UnitOutline{unit(open, "a", "b"), dated(30, "c")}, finished: finished{"a": at(10, 9)}, paced: true, now: at(11, 9),
			want: "1/3 b in 1"},
		"all that is open is done": {units: []domain.UnitOutline{unit(open, "a"), dated(30, "c")}, finished: finished{"a": at(5, 9)}, now: at(20, 9),
			want: "1/2  in 0"},
		"a late lesson counts from the day it came": {units: []domain.UnitOutline{late(unit(open, "a", "b"), "b", at(19, 9))}, finished: finished{"a": at(5, 9)}, now: at(20, 9),
			want: "1/2 b in 1"},
		"an earlier unit finished later": {units: []domain.UnitOutline{unit(open, "a"), unit(open, "b", "c")}, finished: finished{"b": at(5, 9), "a": at(9, 9)}, now: at(10, 9),
			want: "2/3 c in 2"},
	} {
		s := domain.Stand(c.units, taking(c.paced, c.finished), c.joined, c.now)
		got := fmt.Sprintf("%d/%d %s in %d", s.Done, s.Total, s.LessonID, s.UnitNo)
		if s.Reason != "" {
			got += fmt.Sprintf(" %s %d", s.Reason, s.Days)
		}
		if s.UnitsBehind > 0 {
			got += fmt.Sprintf(", %d behind", s.UnitsBehind)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
