package domain_test

import (
	"testing"
	"time"

	"quizzivy/internal/modules/notifications/domain"
)

// TestTheMorningAfterACloseIsTheFirstSevenInTheStudentsZone fails when a close
// in the night is told a day late, one at seven at that very moment, or a day of
// 23 or 25 hours at another hour.
func TestTheMorningAfterACloseIsTheFirstSevenInTheStudentsZone(t *testing.T) {
	zone := func(name string) *time.Location {
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	saigon, paris := zone("Asia/Ho_Chi_Minh"), zone("Europe/Paris")
	for name, c := range map[string]struct{ closes, want time.Time }{
		"in the evening":        {time.Date(2026, 12, 24, 21, 0, 0, 0, saigon), time.Date(2026, 12, 25, 7, 0, 0, 0, saigon)},
		"in the night":          {time.Date(2026, 12, 25, 2, 0, 0, 0, saigon), time.Date(2026, 12, 25, 7, 0, 0, 0, saigon)},
		"at seven":              {time.Date(2026, 12, 25, 7, 0, 0, 0, saigon), time.Date(2026, 12, 26, 7, 0, 0, 0, saigon)},
		"over the year's end":   {time.Date(2026, 12, 31, 23, 59, 0, 0, saigon), time.Date(2027, 1, 1, 7, 0, 0, 0, saigon)},
		"as the clocks go on":   {time.Date(2027, 3, 27, 23, 0, 0, 0, paris), time.Date(2027, 3, 28, 7, 0, 0, 0, paris)},
		"as the clocks go back": {time.Date(2027, 10, 30, 7, 0, 0, 0, paris), time.Date(2027, 10, 31, 7, 0, 0, 0, paris)},
	} {
		if got := domain.MissedMoment(c.closes, c.want.Location()); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	if now := time.Date(2026, 12, 24, 21, 0, 0, 0, saigon); true {
		if next, ok := (domain.Upcoming{Missed: now.Add(time.Hour), Release: now.Add(2 * time.Hour)}).Next(now); !ok || !next.Equal(now.Add(time.Hour)) {
			t.Errorf("the scheduler next runs at %v (%v), want the morning after", next, ok)
		}
	}
}
