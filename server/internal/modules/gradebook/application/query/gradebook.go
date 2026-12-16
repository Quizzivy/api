// Package query is the gradebook's reads.
package query

import (
	"context"
	"time"

	"quizzivy/internal/modules/gradebook/application/internal/support"
	"quizzivy/internal/modules/gradebook/domain"
)

// Gradebook asks for domain.Query's gradebook, reading dates in ViewerID's
// zone. A class outside the scope, an unknown class and an unknown term
// answer domain.ErrNotFound.
type Gradebook struct {
	domain.Query
	ViewerID string
}

type GradebookHandler struct {
	*support.Service
}

func (h GradebookHandler) Handle(ctx context.Context, q Gradebook) (domain.Gradebook, error) {
	out := domain.Gradebook{Page: max(q.Page, 1), Limit: q.Limit}
	if out.Limit <= 0 {
		out.Limit = domain.DefaultLimit
	}
	out.Limit = min(out.Limit, domain.MaxLimit)
	zone, err := h.ZoneOf(ctx, q.ViewerID)
	if err != nil {
		return out, err
	}
	reached, err := h.Repo.Classes(ctx, q.Scope, q.ClassID)
	if err != nil {
		return out, err
	}
	out.Classes, out.Class = pickClass(reached, q.ClassID)
	if q.ClassID != "" && out.Class == nil {
		return out, domain.ErrNotFound
	}
	if out.Terms, err = h.Repo.Terms(ctx); err != nil {
		return out, err
	}
	if out.Term, err = pickTerm(out.Terms, q.TermID, q.AllTerms, h.Today(zone)); err != nil {
		return out, err
	}
	if out.Class == nil {
		return out, nil
	}
	if out.Columns, err = h.Repo.Columns(ctx, domain.ColumnsQuery{ClassID: out.Class.ID, Term: out.Term, Zone: zone}); err != nil {
		return out, err
	}
	ids := make([]string, len(out.Columns))
	for i, c := range out.Columns {
		ids[i] = c.AssignmentID
	}
	rows := domain.RowsQuery{ClassID: out.Class.ID, AssignmentIDs: ids, Offset: (out.Page - 1) * out.Limit, Limit: out.Limit}
	if out.Rows, err = h.Repo.Rows(ctx, rows); err != nil {
		return out, err
	}
	out.Total, err = h.Repo.Students(ctx, out.Class.ID)
	return out, err
}

// pickClass splits what Classes read into the tabs, the classes not
// archived, and the class shown: classID when it is among them, else the
// first tab, else none.
func pickClass(reached []domain.Class, classID string) ([]domain.Class, *domain.Class) {
	tabs := make([]domain.Class, 0, len(reached))
	var shown *domain.Class
	for i, c := range reached {
		if !c.Archived {
			tabs = append(tabs, c)
		}
		if classID != "" && c.ID == classID {
			shown = &reached[i]
		}
	}
	if classID == "" && len(tabs) > 0 {
		shown = &tabs[0]
	}
	return tabs, shown
}

// pickTerm is nil (every assignment) when all, else term termID, else the
// term that holds today, else the latest past one, else nil. terms are
// newest first.
func pickTerm(terms []domain.Term, termID string, all bool, today time.Time) (*domain.Term, error) {
	if all {
		return nil, nil
	}
	if termID != "" {
		for i := range terms {
			if terms[i].ID == termID {
				return &terms[i], nil
			}
		}
		return nil, domain.ErrNotFound
	}
	for i := range terms {
		if terms[i].Holds(today) {
			return &terms[i], nil
		}
	}
	for i := range terms {
		if terms[i].EndsOn.Before(today) {
			return &terms[i], nil
		}
	}
	return nil, nil
}
