package domain_test

import (
	"reflect"
	"testing"
	"time"

	"quizzivy/internal/modules/courses/domain"
)

// TestTheDayThatOpensAUnitIsRemindedOf fails when a unit is reminded of on any
// day but the one that opened it, or when one is that the student opened
// themself, has finished or finds empty.
func TestTheDayThatOpensAUnitIsRemindedOf(t *testing.T) {
	type finished = map[string]time.Time
	named := func(title string, u domain.UnitOutline) domain.UnitOutline {
		u.Title = title
		return u
	}
	const open, after = domain.ReleaseOpen, domain.ReleaseAfterPrevious
	for name, c := range map[string]struct {
		units    []domain.UnitOutline
		finished finished
		paced    bool
		given    time.Time
		started  int
		now      time.Time
		want     []string
	}{
		"its own date":           {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", dated(12, "b"))}, now: at(12, 19), want: []string{"hai"}},
		"the day before":         {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", dated(12, "b"))}, now: at(11, 23)},
		"the day after":          {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", dated(12, "b"))}, now: at(13, 0)},
		"the class's start":      {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", unit(open, "b"))}, now: at(4, 0), want: []string{"một", "hai"}},
		"its week":               {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", unit(open, "b"))}, paced: true, now: at(11, 19), want: []string{"hai"}},
		"its week, in turn":      {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", unit(after, "b"))}, finished: finished{"a": at(6, 9)}, paced: true, now: at(11, 19), want: []string{"hai"}},
		"finished into it":       {units: []domain.UnitOutline{named("một", unit(open, "a")), named("hai", unit(after, "b"))}, finished: finished{"a": at(12, 9)}, now: at(12, 19)},
		"given on the day":       {units: []domain.UnitOutline{named("một", unit(open, "a"))}, given: at(4, 10), now: at(4, 19)},
		"done already":           {units: []domain.UnitOutline{named("một", dated(12, "a"))}, finished: finished{"a": at(12, 9)}, now: at(12, 19)},
		"nothing in it":          {units: []domain.UnitOutline{named("một", dated(12))}, now: at(12, 19)},
		"the class had begun it": {units: []domain.UnitOutline{named("một", unit(open, "a"))}, started: 1, now: at(4, 19)},
	} {
		t.Run(name, func(t *testing.T) {
			taking := domain.Taking{StartsOn: on(4), AssignedAt: at(1, 9), Pace: domain.SelfPaced, StartedUnits: c.started, Zone: saigon, Finished: c.finished}
			if c.paced {
				taking.Pace = domain.UnitPerWeek
			}
			if !c.given.IsZero() {
				taking.AssignedAt = c.given
			}
			taken := domain.Taken{Units: c.units, Taking: &taking}
			if got := taken.OpenedToday(c.now); !reflect.DeepEqual(got, c.want) {
				t.Errorf("reminded of %q, want %q", got, c.want)
			}
		})
	}
}
