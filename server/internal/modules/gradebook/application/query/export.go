package query

import (
	"context"

	"quizzivy/internal/modules/gradebook/application/internal/support"
	"quizzivy/internal/modules/gradebook/domain"
)

// Export asks for the gradebooks of an export (T-R9.3): class ClassID (or
// the first, as Gradebook picks it), or, with All, every class of the tabs;
// each with all its rows, for the term Gradebook would show. Nothing is
// written before every cap is checked: past one, domain.ErrExportTooLarge.
type Export struct {
	domain.Query
	ViewerID string
	All      bool
}

// Exported is what an export holds: its term (nil: every assignment) and one
// gradebook per class, in the tabs' order.
type Exported struct {
	Term  *domain.Term
	Books []domain.Gradebook
}

type ExportHandler struct {
	*support.Service
}

func (h ExportHandler) Handle(ctx context.Context, q Export) (Exported, error) {
	var out Exported
	zone, err := h.ZoneOf(ctx, q.ViewerID)
	if err != nil {
		return out, err
	}
	reached, err := h.Repo.Classes(ctx, q.Scope, q.ClassID)
	if err != nil {
		return out, err
	}
	tabs, shown := pickClass(reached, q.ClassID)
	classes := tabs
	switch {
	case q.ClassID != "" && shown == nil:
		return out, domain.ErrNotFound
	case !q.All && shown == nil:
		return out, domain.ErrNotFound
	case !q.All:
		classes = []domain.Class{*shown}
	}
	caps := h.Caps()
	if len(classes) > caps.Classes {
		return out, domain.ErrExportTooLarge
	}
	terms, err := h.Repo.Terms(ctx)
	if err != nil {
		return out, err
	}
	if out.Term, err = pickTerm(terms, q.TermID, q.AllTerms, h.Today(zone)); err != nil {
		return out, err
	}
	out.Books = make([]domain.Gradebook, 0, len(classes))
	for i := range classes {
		book, err := h.book(ctx, classes[i], out.Term, zone, caps)
		if err != nil {
			return out, err
		}
		out.Books = append(out.Books, book)
	}
	return out, nil
}

// book reads one class's whole gradebook within caps.
func (h ExportHandler) book(ctx context.Context, class domain.Class, term *domain.Term, zone string, caps domain.ExportCaps) (domain.Gradebook, error) {
	book := domain.Gradebook{Class: &class, Term: term, Page: 1}
	var err error
	if book.Columns, err = h.Repo.Columns(ctx, domain.ColumnsQuery{ClassID: class.ID, Term: term, Zone: zone}); err != nil {
		return book, err
	}
	if len(book.Columns) > caps.Columns {
		return book, domain.ErrExportTooLarge
	}
	if book.Total, err = h.Repo.Students(ctx, class.ID); err != nil {
		return book, err
	}
	if book.Total*len(book.Columns) > caps.Cells {
		return book, domain.ErrExportTooLarge
	}
	book.Limit = book.Total
	if book.Total == 0 {
		book.Rows = []domain.Row{}
		return book, nil
	}
	ids := make([]string, len(book.Columns))
	for i, c := range book.Columns {
		ids[i] = c.AssignmentID
	}
	book.Rows, err = h.Repo.Rows(ctx, domain.RowsQuery{ClassID: class.ID, AssignmentIDs: ids, Limit: book.Total})
	return book, err
}
