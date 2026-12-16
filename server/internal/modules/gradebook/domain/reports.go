package domain

import (
	"context"
	"errors"
	"time"

	"quizzivy/internal/shared/access"
)

// Reports (T-R9.4): a teacher's figures over their classes, every one read
// in SQL from the results, the attendance and the activity other modules
// write. Nothing is stored.

// ErrNoCurrentTerm answers range=term when no term holds today.
var ErrNoCurrentTerm = errors.New("gradebook: no term holds today")

// Range is what the selector offers.
type Range string

const (
	Range4w   Range = "4w"
	Range8w   Range = "8w"
	Range12w  Range = "12w"
	RangeTerm Range = "term"
)

// Weeks is the number of weeks a week range spans, 0 for RangeTerm.
func (r Range) Weeks() int {
	switch r {
	case Range4w:
		return 4
	case Range12w:
		return 12
	case RangeTerm:
		return 0
	default:
		return 8
	}
}

// Period is calendar days, both inclusive, at midnight UTC as terms hold them.
type Period struct {
	From, To time.Time
}

// Monday is the Monday of day's ISO week.
func Monday(day time.Time) time.Time {
	back := (int(day.Weekday()) + 6) % 7
	return day.AddDate(0, 0, -back)
}

// WeekPeriod is the range of n ISO weeks ending with today's, through
// today, and the n whole weeks before it.
func WeekPeriod(today time.Time, n int) (Period, Period) {
	from := Monday(today).AddDate(0, 0, -7*(n-1))
	return Period{From: from, To: today}, Period{From: from.AddDate(0, 0, -7*n), To: from.AddDate(0, 0, -1)}
}

// TermPeriods is the current term through today and the term before it,
// whole, or nil. terms are newest first; ErrNoCurrentTerm when none holds
// today.
func TermPeriods(terms []Term, today time.Time) (Period, *Period, error) {
	for i, t := range terms {
		if !t.Holds(today) {
			continue
		}
		current := Period{From: t.StartsOn, To: today}
		for _, before := range terms[i+1:] {
			if before.EndsOn.Before(t.StartsOn) {
				return current, &Period{From: before.StartsOn, To: before.EndsOn}, nil
			}
		}
		return current, nil, nil
	}
	return Period{}, nil, ErrNoCurrentTerm
}

// Weeks are the Mondays of the ISO weeks p touches, oldest first.
func (p Period) Weeks() []time.Time {
	out := []time.Time{}
	for w := Monday(p.From); !w.After(p.To); w = w.AddDate(0, 0, 7) {
		out = append(out, w)
	}
	return out
}

// WatchReason is why a student is on the watch list, most urgent first.
type WatchReason string

const (
	WatchAverageDropped    WatchReason = "average_dropped"
	WatchFlaggedAttempts   WatchReason = "flagged_attempts"
	WatchMissedAssignments WatchReason = "missed_assignments"
	WatchNeverSignedIn     WatchReason = "never_signed_in"
)

// Watch-list thresholds (70 §2).
const (
	WatchDropPoints  = 10
	WatchMinAttempts = 2
	WatchMinFlagged  = 2
	WatchMinMissed   = 2
	WatchCap         = 10
)

// Rate is a percentage and its change in points against the previous
// period; nil when there is nothing to measure.
type Rate struct {
	Value *float64
	Delta *float64
}

// Attendance is the roster rate over the range's sessions.
type Attendance struct {
	Rate     float64
	Sessions int
	Delta    *float64
}

// Week is one ISO week's mean percentage, nil without a counted attempt.
type Week struct {
	Monday  time.Time
	Average *float64
}

// ReportSkill is earned over possible on the counted attempts' questions of
// one skill.
type ReportSkill struct {
	Skill   string
	Percent float64
	Answers int
}

// Watch is one row of the watch list.
type Watch struct {
	StudentID, FullName string
	Class               Class
	Reason              WatchReason
	Value               float64
}

// Report is the Reports page.
type Report struct {
	Range          Period
	Previous       *Period
	AverageScore   Rate
	CompletionRate Rate
	Active, Total  int
	ActiveDelta    *int
	Attendance     *Attendance
	Weekly         []Week
	Skills         []ReportSkill
	WatchList      []Watch
}

// ReportQuery is what every report statement reads: the classes, the
// periods as days in Zone, today in Zone and the clock.
type ReportQuery struct {
	ClassIDs []string
	Range    Period
	Previous *Period
	Today    time.Time
	Zone     string
	Now      time.Time
}

// Figures are the KPIs of one statement.
type Figures struct {
	Average, PreviousAverage       *float64
	Completion, PreviousCompletion *float64
	Active, ActiveBefore, Total    int
	Attendance, PreviousAttendance *float64
	Sessions                       int
}

// ReportsRepository reads a report in four statements past the classes and
// the terms.
type ReportsRepository interface {
	Figures(ctx context.Context, q ReportQuery) (Figures, error)
	Weekly(ctx context.Context, q ReportQuery) ([]Week, error)
	Skills(ctx context.Context, q ReportQuery) ([]ReportSkill, error)
	WatchList(ctx context.Context, q ReportQuery) ([]Watch, error)
}

// ReportRequest asks for Scope's report over ClassID, or every class the
// scope reaches.
type ReportRequest struct {
	Scope   access.Scope
	ClassID string
	Range   Range
}
