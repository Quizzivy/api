package domain_test

import (
	"testing"

	"quizzivy/internal/modules/gradebook/domain"
)

func graded(ratio float64) domain.Cell {
	return domain.Cell{State: domain.Graded, Ratio: &ratio}
}

func TestTheFinalIsTheWeightedMeanOfTheGradedCellsRenormalised(t *testing.T) {
	missing, pending := domain.Cell{State: domain.Missing}, domain.Cell{State: domain.Pending}
	worthless := domain.Cell{State: domain.Graded}
	for _, c := range []struct {
		name    string
		cells   []domain.Cell
		weights []int
		want    *float64
	}{
		{"one cell", []domain.Cell{graded(0.8)}, []int{10}, ptr(80)},
		{"weighted", []domain.Cell{graded(1), graded(0.5)}, []int{30, 10}, ptr(87.5)},
		{"renormalised over the graded", []domain.Cell{graded(0.9), missing, pending}, []int{10, 40, 50}, ptr(90)},
		{"a weight of 0 counts nothing", []domain.Cell{graded(0.2), graded(0.6)}, []int{0, 10}, ptr(60)},
		{"only weights of 0", []domain.Cell{graded(0.2)}, []int{0}, nil},
		{"all pending", []domain.Cell{pending, pending}, []int{10, 10}, nil},
		{"all missing", []domain.Cell{missing}, []int{10}, nil},
		{"no columns", nil, nil, nil},
		{"a graded cell worth nothing is left out", []domain.Cell{worthless, graded(0.5)}, []int{10, 10}, ptr(50)},
		{"one decimal", []domain.Cell{graded(2.0 / 3), graded(1)}, []int{10, 20}, ptr(88.9)},
		{"halves away from zero", []domain.Cell{graded(0.8125)}, []int{10}, ptr(81.3)},
	} {
		got := domain.Final(c.cells, c.weights)
		switch {
		case c.want == nil && got != nil:
			t.Errorf("%s: final %v, want none", c.name, *got)
		case c.want != nil && (got == nil || *got != *c.want):
			t.Errorf("%s: final %v, want %v", c.name, got, *c.want)
		}
	}
}

func TestCategorySharesAreEachCategorysPartOfTheTotalWeight(t *testing.T) {
	book := domain.Gradebook{Columns: []domain.Column{
		{Category: domain.CategoryTest, Weight: 10}, {Category: domain.CategoryTest, Weight: 10}, {Category: domain.CategoryHomework, Weight: 10},
	}}
	if s := book.CategoryShares(); s.Test != 66.7 || s.Homework != 33.3 {
		t.Errorf("shares %+v, want 66.7 / 33.3", s)
	}
	none := domain.Gradebook{Columns: []domain.Column{{Category: domain.CategoryTest}}}
	if s := none.CategoryShares(); s.Test != 0 || s.Homework != 0 {
		t.Errorf("shares %+v without weight, want 0 / 0", s)
	}
}

func ptr(v float64) *float64 { return &v }
