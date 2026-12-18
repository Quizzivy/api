package domain_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/courses/domain"
)

var saigon = time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)

// at is a moment of January 2027 in the student's zone. The class starts on
// Monday the 4th, and every lesson is published on the 1st unless a case says
// otherwise.
func at(day, hour int) time.Time { return time.Date(2027, 1, day, hour, 0, 0, 0, saigon) }

func on(day int) domain.Date { return domain.Date{Year: 2027, Month: 1, Day: day} }

func unit(rule domain.ReleaseRule, lessons ...string) domain.UnitOutline {
	u := domain.UnitOutline{Rule: rule}
	for _, id := range lessons {
		u.Lessons = append(u.Lessons, domain.LessonOutline{ID: id, PublishedAt: at(1, 9)})
	}
	return u
}

func dated(day int, lessons ...string) domain.UnitOutline {
	u := unit(domain.ReleaseOnDate, lessons...)
	u.ReleaseOn = on(day)
	return u
}

// late moves the moment one lesson of u was published.
func late(u domain.UnitOutline, id string, when time.Time) domain.UnitOutline {
	for i := range u.Lessons {
		if u.Lessons[i].ID == id {
			u.Lessons[i].PublishedAt = when
		}
	}
	return u
}

// told writes a release as one line: each unit's state, why it is locked and
// until when, and its lessons.
func told(units []domain.UnitRelease) string {
	var out []string
	for _, u := range units {
		s := string(u.State)
		if u.Reason != "" {
			s += " " + string(u.Reason)
		}
		if u.OpensOn != (domain.Date{}) {
			s += fmt.Sprintf(" %d", u.OpensOn.Day)
		}
		for _, lesson := range u.Lessons {
			s += " " + string(lesson.State[:1])
		}
		out = append(out, s)
	}
	return strings.Join(out, " | ")
}

// In the expectations a lesson is d(one), c(urrent), a(vailable) or l(ocked).
func TestWhatOfACourseIsOpen(t *testing.T) {
	type finished = map[string]time.Time
	const open, after = domain.ReleaseOpen, domain.ReleaseAfterPrevious
	for name, c := range map[string]struct {
		units    []domain.UnitOutline
		finished finished
		paced    bool
		now      time.Time
		want     string
	}{
		"before the class starts": {units: []domain.UnitOutline{unit(open, "a", "b"), unit(after, "c")}, now: at(3, 23),
			want: "locked on_date 4 l l | locked after_unit l"},
		"from midnight of the first day, where the student is": {units: []domain.UnitOutline{unit(open, "a", "b")}, now: at(4, 0),
			want: "open c l"},
		"lessons open one after another": {units: []domain.UnitOutline{unit(open, "a", "b", "c")}, finished: finished{"a": at(4, 9)}, now: at(4, 10),
			want: "open d c l"},
		"a unit after the one before it": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b", "c"), unit(after, "d")}, finished: finished{"a": at(4, 9)}, now: at(4, 10),
			want: "done d | open c l | locked after_unit l"},
		"two open units have one current lesson": {units: []domain.UnitOutline{unit(open, "a", "b"), unit(open, "c")}, now: at(4, 10),
			want: "open c l | open a"},
		"a date that has not come": {units: []domain.UnitOutline{unit(open, "a"), dated(11, "b")}, finished: finished{"a": at(4, 9)}, now: at(10, 23),
			want: "done d | locked on_date 11 l"},
		"a date that has": {units: []domain.UnitOutline{unit(open, "a"), dated(11, "b")}, now: at(11, 0),
			want: "open c | open a"},
		"a date before the class starts": {units: []domain.UnitOutline{dated(2, "a")}, now: at(3, 12),
			want: "locked on_date 4 l"},

		"a unit a week": {units: []domain.UnitOutline{unit(open, "a"), unit(open, "b"), unit(open, "c")}, paced: true, now: at(11, 0),
			want: "open c | open a | locked pace 18 l"},
		"the week holds back a unit whose turn has come": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b")}, finished: finished{"a": at(4, 9)}, paced: true, now: at(5, 9),
			want: "done d | locked pace 11 l"},
		"a week does not open a unit that waits for another": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b")}, paced: true, now: at(12, 9),
			want: "open c | locked after_unit l"},
		"a later date outlasts the week": {units: []domain.UnitOutline{unit(open, "a"), dated(20, "b")}, paced: true, now: at(12, 9),
			want: "open c | locked on_date 20 l"},

		"a lesson published late locks nothing after it": {units: []domain.UnitOutline{late(unit(open, "a", "new", "b", "c"), "new", at(6, 9))}, finished: finished{"a": at(5, 9)}, now: at(6, 10),
			want: "open d c a l"},
		"even in front of a lesson nobody has finished": {units: []domain.UnitOutline{late(unit(open, "new", "a", "b"), "new", at(6, 9))}, now: at(6, 10),
			want: "open c a l"},
		"nor the unit after it": {units: []domain.UnitOutline{late(unit(open, "a", "new"), "new", at(6, 9)), unit(after, "b")}, finished: finished{"a": at(5, 9)}, now: at(6, 10),
			want: "open d c | open a"},
		"but it counts for who had not got there": {units: []domain.UnitOutline{late(unit(open, "a", "new", "b"), "new", at(6, 9)), unit(after, "c")}, finished: finished{"a": at(7, 9)}, now: at(7, 10),
			want: "open d c l | locked after_unit l"},
		"a late lesson, done, holds back nothing": {units: []domain.UnitOutline{late(unit(open, "a", "new", "b"), "new", at(6, 9))}, finished: finished{"a": at(5, 9), "new": at(6, 12)}, now: at(6, 13),
			want: "open d d c"},
		"lessons published before the start keep their order": {units: []domain.UnitOutline{late(unit(open, "a", "b"), "a", at(2, 9))}, now: at(4, 9),
			want: "open c l"},

		"a unit with nothing published passes its turn on": {units: []domain.UnitOutline{unit(open, "a"), unit(after), unit(after, "b")}, finished: finished{"a": at(4, 9)}, now: at(4, 10),
			want: "done d | open | open c"},
		"and not before its own turn": {units: []domain.UnitOutline{unit(open, "a"), unit(after), unit(after, "b")}, now: at(4, 10),
			want: "open c | locked after_unit | locked after_unit l"},
		"a first unit that names the one before it": {units: []domain.UnitOutline{unit(after, "a")}, now: at(4, 10), want: "open c"},
		"a finished lesson stays done in a locked unit": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b")}, finished: finished{"b": at(4, 9)}, now: at(4, 10),
			want: "open c | locked after_unit d"},
	} {
		taking := domain.Taking{StartsOn: on(4), AssignedAt: at(2, 9), Pace: domain.SelfPaced, Zone: saigon, Finished: c.finished}
		if c.paced {
			taking.Pace = domain.UnitPerWeek
		}
		if got := told(domain.Release(c.units, taking, c.now)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

// TestLessonsPublishedWhileTheCourseWasBuiltKeepTheirOrder fails when a lesson
// counts as reached before its class had the course.
func TestLessonsPublishedWhileTheCourseWasBuiltKeepTheirOrder(t *testing.T) {
	units := []domain.UnitOutline{late(unit(domain.ReleaseOpen, "a", "b"), "a", at(6, 9))}
	taking := domain.Taking{StartsOn: on(4), AssignedAt: at(7, 9), Pace: domain.SelfPaced, Zone: saigon}
	if got := told(domain.Release(units, taking, at(7, 10))); got != "open c l" {
		t.Errorf("a course given after its start day, its first lesson published last: %s, want open c l", got)
	}
}

// TestAStartDayMovedLaterClosesNoUnitTheClassHadStarted fails when a teacher
// who moves the start takes back units students were working in.
func TestAStartDayMovedLaterClosesNoUnitTheClassHadStarted(t *testing.T) {
	const open, after = domain.ReleaseOpen, domain.ReleaseAfterPrevious
	finished := map[string]time.Time{"a": at(5, 9)}
	for name, c := range map[string]struct {
		units   []domain.UnitOutline
		pace    domain.Pace
		started int
		want    string
	}{
		"nothing had started": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b")}, pace: domain.SelfPaced,
			want: "locked on_date 18 d | locked after_unit l"},
		"every unit had, at the class's own pace": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b"), unit(after, "c")}, pace: domain.SelfPaced, started: 3,
			want: "done d | open c | locked after_unit l"},
		// The third unit's week is 14 days from the new start: the 1st of February.
		"two had, at a unit a week": {units: []domain.UnitOutline{unit(open, "a"), unit(after, "b"), unit(open, "c")}, pace: domain.UnitPerWeek, started: 2,
			want: "done d | open c | locked pace 1 l"},
		"a unit's own date still holds it back": {units: []domain.UnitOutline{unit(open, "a"), dated(20, "b")}, pace: domain.SelfPaced, started: 2,
			want: "done d | locked on_date 20 l"},
	} {
		taking := domain.Taking{StartsOn: on(18), AssignedAt: at(2, 9), Pace: c.pace, StartedUnits: c.started, Zone: saigon, Finished: finished}
		if got := told(domain.Release(c.units, taking, at(12, 9))); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}
