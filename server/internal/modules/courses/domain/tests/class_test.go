package domain_test

import (
	"testing"
	"time"

	"quizzivy/internal/modules/courses/domain"
)

func TestAClassHasStartedTheUnitsItsStartAndPaceLetThrough(t *testing.T) {
	for _, c := range []struct {
		name  string
		start int
		pace  domain.Pace
		today int
		want  int
	}{
		{"before the start, at one's own pace", 10, domain.SelfPaced, 9, 0},
		{"before the start, a unit a week", 10, domain.UnitPerWeek, 9, 0},
		{"the first day, at one's own pace", 10, domain.SelfPaced, 10, 4},
		{"the first day, a unit a week", 10, domain.UnitPerWeek, 10, 1},
		{"the last day of the first week", 10, domain.UnitPerWeek, 16, 1},
		{"the second week", 10, domain.UnitPerWeek, 17, 2},
		{"past the last unit", 1, domain.UnitPerWeek, 31, 4},
	} {
		if got := domain.Started(on(c.start), c.pace, 4, on(c.today)); got != c.want {
			t.Errorf("%s: %d units, want %d", c.name, got, c.want)
		}
	}
}

func TestTheCentresDayBeginsAtItsOwnMidnight(t *testing.T) {
	for at, want := range map[string]int{"2027-01-09T16:59:00Z": 9, "2027-01-09T17:00:00Z": 10} {
		now, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := domain.Today(now); got != on(want) {
			t.Errorf("%s is %v, want the %dth", at, got, want)
		}
	}
}
