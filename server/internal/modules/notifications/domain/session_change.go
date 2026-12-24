package domain

import (
	"slices"
	"time"
)

// MaxSessionChanges is the most changes one notice about a class's sessions
// lists; its Count says how many there are.
const MaxSessionChanges = 10

// What a SessionChange did, as the contract's SessionChange.change. A one-off
// session that was deleted is SessionCancelled, and a weekly one that was
// stopped or removed WeeklyEnded.
const (
	SessionAdded     = "added"
	SessionEdited    = "changed"
	SessionCancelled = "cancelled"
	SessionRestored  = "restored"
	WeeklyAdded      = "weekly_added"
	WeeklyChanged    = "weekly_changed"
	WeeklyEnded      = "weekly_ended"
)

// What a SessionEdited or WeeklyChanged altered.
const (
	SessionTime   = "time"
	SessionLength = "length"
	SessionRoom   = "room"
	SessionNote   = "note"
)

const (
	minSessionMinutes = 15
	maxSessionMinutes = 480
	maxSessionRoom    = 60
	maxSessionNote    = 200
)

// SessionChange is one change to a class's sessions, as the contract's
// SessionChange: what the session is now and, where it was edited, what it was.
// A repeating session's change is one entry, and never one for each week.
type SessionChange struct {
	Change           string     `json:"change"`
	StartsAt         time.Time  `json:"startsAt"`
	DurationMinutes  int        `json:"durationMinutes"`
	Room             *string    `json:"room"`
	PreviousStartsAt *time.Time `json:"previousStartsAt"`
	PreviousRoom     *string    `json:"previousRoom"`
	Fields           []string   `json:"fields"`
	LastDate         *string    `json:"lastDate"`
	Note             *string    `json:"note"`
}

// Edited reports whether c altered a session that stays, one date or weekly.
func (c SessionChange) Edited() bool {
	return c.Change == SessionEdited || c.Change == WeeklyChanged
}

func (c SessionChange) valid() bool {
	known := oneOf(&c.Change, SessionAdded, SessionEdited, SessionCancelled, SessionRestored, WeeklyAdded, WeeklyChanged, WeeklyEnded)
	if !known || c.StartsAt.IsZero() || !dated(c.PreviousStartsAt) || c.DurationMinutes < minSessionMinutes || c.DurationMinutes > maxSessionMinutes {
		return false
	}
	if c.Edited() != (c.PreviousStartsAt != nil) || c.Edited() != (len(c.Fields) > 0) || c.PreviousRoom != nil && !c.Edited() {
		return false
	}
	for i, field := range c.Fields {
		if !oneOf(&field, SessionTime, SessionLength, SessionRoom, SessionNote) || slices.Contains(c.Fields[:i], field) {
			return false
		}
	}
	return (c.LastDate == nil || c.Change == WeeklyEnded && *c.LastDate != "" && dayOrNone(*c.LastDate)) &&
		within(c.Room, maxSessionRoom) && within(c.PreviousRoom, maxSessionRoom) && within(c.Note, maxSessionNote)
}

// listed is changes as a notice stores them: at most MaxSessionChanges, times
// in UTC, and no null in place of an empty list.
func listed(changes []SessionChange) []SessionChange {
	out := make([]SessionChange, 0, min(len(changes), MaxSessionChanges))
	for _, c := range changes[:min(len(changes), MaxSessionChanges)] {
		c.StartsAt = c.StartsAt.UTC()
		if c.PreviousStartsAt != nil {
			c.PreviousStartsAt = moment(*c.PreviousStartsAt)
		}
		if c.Fields == nil {
			c.Fields = []string{}
		}
		out = append(out, c)
	}
	return out
}

// SessionsChanged is SessionChanged's params, and with ByColleague set
// SessionChangedByColleague's, for the class's own teacher: the class, who made
// the changes, and the changes, by when each session meets. A notice with none
// is not one, and is refused.
type SessionsChanged struct {
	ClassName   string
	TeacherName string
	Changes     []SessionChange
	ByColleague bool
}

func (p SessionsChanged) Kind() Kind {
	if p.ByColleague {
		return SessionChangedByColleague
	}
	return SessionChanged
}

func (p SessionsChanged) fields() fields {
	count := len(p.Changes)
	f := fields{ClassName: &p.ClassName, TeacherName: &p.TeacherName, Count: &count, Changes: listed(p.Changes)}
	f.empty = count == 0
	return f
}
