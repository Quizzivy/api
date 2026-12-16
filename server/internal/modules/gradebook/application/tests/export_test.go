//go:build integration

package tests

import (
	"context"
	"errors"
	"testing"

	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/shared/access"
)

func (w *world) export(t *testing.T, caps domain.ExportCaps, q query.Export) (query.Exported, error) {
	t.Helper()
	return w.app("2091-03-15").WithExportCaps(caps).Queries.Export.Handle(context.Background(), q)
}

func TestAClassExportHoldsEveryRowWithEmailsAndNotes(t *testing.T) {
	w := newWorld(t, true)
	w.id(t, `UPDATE app.attempts SET teacher_note = 'Tốt' WHERE assignment_id = $1 AND student_id = $2 AND score_earned = 9 RETURNING id::text`, w.a1, w.an)
	got, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.a}}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Term == nil || got.Term.ID != w.hk1 || len(got.Books) != 1 {
		t.Fatalf("term %+v, %d books, want HK1 and Lớp A alone", got.Term, len(got.Books))
	}
	book := got.Books[0]
	if book.Class.ID != w.classA || book.Total != 2 || len(book.Rows) != 2 || !equal(columnIDs(book), []string{w.a1, w.a2}) {
		t.Fatalf("book %+v, want Lớp A's two rows and two columns", book)
	}
	an := book.Rows[0]
	if an.Email == "" || an.Cells[0].Note != "Tốt" || an.Cells[0].Score != 9 {
		t.Errorf("An's row %+v, want the email and the counted attempt's note", an)
	}
}

func TestAnExportOfEveryClassHoldsTheTabsInOrder(t *testing.T) {
	w := newWorld(t, true)
	second := w.class(t, "Lớp C", w.a, w.binh)
	got, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.a}}, All: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Books) != 2 || got.Books[0].Class.ID != w.classA || got.Books[1].Class.ID != second {
		t.Fatalf("books %d, want Lớp A then Lớp C, the archived class left out", len(got.Books))
	}
	if got.Books[1].Total != 1 || len(got.Books[1].Columns) != 0 || len(got.Books[1].Rows) != 1 {
		t.Errorf("Lớp C %+v, want Bình and no column", got.Books[1])
	}
}

func TestAnExportPastACapIsRefusedBeforeAnything(t *testing.T) {
	w := newWorld(t, true)
	all := query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.a}}, All: true}
	one := query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.a}}}
	for name, c := range map[string]struct {
		caps domain.ExportCaps
		q    query.Export
		ok   bool
	}{
		"classes":      {domain.ExportCaps{Classes: 0, Columns: 200, Cells: 20_000}, all, false},
		"columns":      {domain.ExportCaps{Classes: 40, Columns: 1, Cells: 20_000}, one, false},
		"cells":        {domain.ExportCaps{Classes: 40, Columns: 200, Cells: 3}, one, false},
		"exactly fits": {domain.ExportCaps{Classes: 1, Columns: 2, Cells: 4}, one, true},
	} {
		_, err := w.export(t, c.caps, c.q)
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, domain.ErrExportTooLarge)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnExportReachesOnlyTheCallersClasses(t *testing.T) {
	w := newWorld(t, true)
	if _, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.b}, ClassID: w.classA}}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another teacher's class: %v, want ErrNotFound", err)
	}
	if _, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.lonely}}}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("one class for a teacher without classes: %v, want ErrNotFound", err)
	}
	none, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.lonely}}, All: true})
	if err != nil || len(none.Books) != 0 {
		t.Errorf("every class of a teacher without classes: %+v, %v, want an empty export", none, err)
	}
}
