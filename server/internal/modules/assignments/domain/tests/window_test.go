package domain_test

import (
	"testing"
	"time"

	"quizzivy/internal/modules/assignments/domain"
)

// TestAWindowMovesOnlyWhereStudentsReadIt fails when saving an assignment as it
// is, or with its seconds dropped, tells students of a move, when a new opening
// that is as past as the old one does, or when a move they plan by does not.
func TestAWindowMovesOnlyWhereStudentsReadIt(t *testing.T) {
	now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	open := domain.Window{OpensAt: now.Add(-time.Hour + 41*time.Second), ClosesAt: now.Add(48 * time.Hour)}
	ahead := domain.Window{OpensAt: now.Add(24 * time.Hour), ClosesAt: now.Add(48 * time.Hour)}
	for name, c := range map[string]struct {
		was, next domain.Window
		moved     bool
	}{
		"saved as it is":                 {open, open, false},
		"its seconds dropped":            {open, domain.Window{OpensAt: open.OpensAt.Truncate(time.Minute), ClosesAt: open.ClosesAt}, false},
		"a later close":                  {open, domain.Window{OpensAt: open.OpensAt, ClosesAt: now.Add(72 * time.Hour)}, true},
		"an earlier close":               {open, domain.Window{OpensAt: open.OpensAt, ClosesAt: now.Add(time.Hour)}, true},
		"a close one minute later":       {open, domain.Window{OpensAt: open.OpensAt, ClosesAt: open.ClosesAt.Add(time.Minute)}, true},
		"another opening, both past":     {open, domain.Window{OpensAt: now.Add(-5 * time.Hour), ClosesAt: open.ClosesAt}, false},
		"an opening put off":             {ahead, domain.Window{OpensAt: now.Add(30 * time.Hour), ClosesAt: ahead.ClosesAt}, true},
		"an opening brought forward":     {ahead, domain.Window{OpensAt: now.Add(-time.Minute), ClosesAt: ahead.ClosesAt}, true},
		"opened already, now to open on": {open, domain.Window{OpensAt: now.Add(time.Hour), ClosesAt: open.ClosesAt}, true},
	} {
		got := c.was.MovedFrom(c.next, now)
		if (got != nil) != c.moved {
			t.Errorf("%s: moved from %v, want a move = %v", name, got, c.moved)
		}
		if got != nil && *got != c.was {
			t.Errorf("%s: moved from %v, want the window it had, %v", name, *got, c.was)
		}
	}
}
