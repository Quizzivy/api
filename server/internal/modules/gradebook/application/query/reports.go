package query

import (
	"context"
	"time"

	"quizzivy/internal/modules/gradebook/application/internal/support"
	"quizzivy/internal/modules/gradebook/domain"
)

// Reports asks for the Reports page (T-R9.4), dates read in ViewerID's
// zone. A class outside the scope answers domain.ErrNotFound; range=term
// with no term holding today answers domain.ErrNoCurrentTerm.
type Reports struct {
	domain.ReportRequest
	ViewerID string
}

type ReportsHandler struct {
	*support.Service
}

func (h ReportsHandler) Handle(ctx context.Context, q Reports) (domain.Report, error) {
	var out domain.Report
	zone, err := h.ZoneOf(ctx, q.ViewerID)
	if err != nil {
		return out, err
	}
	ids, err := h.classIDs(ctx, q)
	if err != nil {
		return out, err
	}
	today := h.Today(zone)
	if out.Range, out.Previous, err = h.periods(ctx, q.Range, today); err != nil {
		return out, err
	}
	rq := domain.ReportQuery{ClassIDs: ids, Range: out.Range, Previous: out.Previous, Today: today, Zone: zone, Now: h.Now()}
	f, err := h.Repo.Figures(ctx, rq)
	if err != nil {
		return out, err
	}
	out.AverageScore = domain.Rate{Value: f.Average, Delta: delta(f.Average, f.PreviousAverage)}
	out.CompletionRate = domain.Rate{Value: f.Completion, Delta: delta(f.Completion, f.PreviousCompletion)}
	out.Active, out.Total = f.Active, f.Total
	moved := f.Active - f.ActiveBefore
	out.ActiveDelta = &moved
	if f.Attendance != nil {
		out.Attendance = &domain.Attendance{Rate: *f.Attendance, Sessions: f.Sessions, Delta: delta(f.Attendance, f.PreviousAttendance)}
	}
	if out.Weekly, err = h.Repo.Weekly(ctx, rq); err != nil {
		return out, err
	}
	if out.Skills, err = h.Repo.Skills(ctx, rq); err != nil {
		return out, err
	}
	out.WatchList, err = h.Repo.WatchList(ctx, rq)
	return out, err
}

// classIDs is class q.ClassID when it is set and in the scope (else
// domain.ErrNotFound), else every class of the scope not archived.
func (h ReportsHandler) classIDs(ctx context.Context, q Reports) ([]string, error) {
	reached, err := h.Repo.Classes(ctx, q.Scope, q.ClassID)
	if err != nil {
		return nil, err
	}
	tabs, shown := pickClass(reached, q.ClassID)
	if q.ClassID != "" {
		if shown == nil {
			return nil, domain.ErrNotFound
		}
		return []string{shown.ID}, nil
	}
	ids := make([]string, len(tabs))
	for i, c := range tabs {
		ids[i] = c.ID
	}
	return ids, nil
}

// periods is the range and what its deltas compare with: whole weeks, or
// the current term and the one before.
func (h ReportsHandler) periods(ctx context.Context, r domain.Range, today time.Time) (domain.Period, *domain.Period, error) {
	if weeks := r.Weeks(); weeks > 0 {
		current, previous := domain.WeekPeriod(today, weeks)
		return current, &previous, nil
	}
	terms, err := h.Repo.Terms(ctx)
	if err != nil {
		return domain.Period{}, nil, err
	}
	return domain.TermPeriods(terms, today)
}

// delta is now minus before in points, nil when either is missing.
func delta(now, before *float64) *float64 {
	if now == nil || before == nil {
		return nil
	}
	d := domain.Round1(*now - *before)
	return &d
}
