//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/access"
)

func (w *reachWorld) gradebookOf(t *testing.T, id string) domain.Gradebook {
	t.Helper()
	a, err := w.store.Get(context.Background(), access.Scope{All: true}, id)
	if err != nil {
		t.Fatal(err)
	}
	return a.Gradebook
}

// R9 (T-R9.1): a create without a gradebook counts as a test of weight 10;
// one that names it stores it; an update that names none keeps it, so a
// v0.15.x tab cannot reset a weight; and a duplicate copies it.
func TestTheGradebookIsWrittenReadKeptAndCopied(t *testing.T) {
	w := newReachWorld(t)
	if got := w.gradebookOf(t, w.mineA); got != domain.DefaultGradebook {
		t.Errorf("a create without a gradebook reads %+v, want %+v", got, domain.DefaultGradebook)
	}
	homework := domain.Gradebook{Category: domain.GradebookHomework, Weight: 25}
	in := input(w.versionA, []string{w.classA}, nil)
	in.OpensAt, in.ClosesAt, in.Gradebook = time.Now().Add(time.Hour), time.Now().Add(48*time.Hour), &homework
	id := w.create(t, as(w.a, false), in)
	if got := w.gradebookOf(t, id); got != homework {
		t.Fatalf("a create naming %+v reads %+v", homework, got)
	}
	in.Gradebook, in.DurationMin = nil, 50
	if err := w.update(id, in); err != nil {
		t.Fatal(err)
	}
	if got := w.gradebookOf(t, id); got != homework {
		t.Errorf("an update naming no gradebook left %+v, want the stored %+v", got, homework)
	}
	req := as(w.a, false)
	req.ID = id
	copied, err := w.store.Duplicate(context.Background(), req, []string{w.classA}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if copied.Gradebook != homework {
		t.Errorf("the duplicate reads %+v, want the original's %+v", copied.Gradebook, homework)
	}
}

// The gradebook is outside the "Test & timing" lock (DG-65): an open
// assignment with an attempt still takes a new category and weight, and a
// weight out of range is refused as a validation error, not stored.
func TestTheGradebookChangesWhileOpenAndRefusesAWeightOutOfRange(t *testing.T) {
	w := newReachWorld(t)
	in := input(w.versionA, []string{w.classA}, nil)
	in.OpensAt, in.ClosesAt = time.Now().Add(-time.Hour), time.Now().Add(5*time.Hour)
	open := w.create(t, as(w.a, false), in)
	w.sitting(t, open, w.studentA, time.Minute, time.Now().Add(time.Hour), "voided")

	zero := domain.Gradebook{Category: domain.GradebookHomework, Weight: 0}
	in.Gradebook = &zero
	if err := w.update(open, in); err != nil {
		t.Fatalf("a gradebook change on an open assignment with an attempt was refused: %v", err)
	}
	if got := w.gradebookOf(t, open); got != zero {
		t.Errorf("the open assignment reads %+v, want %+v", got, zero)
	}

	tooHeavy := domain.Gradebook{Category: domain.GradebookTest, Weight: 101}
	in.Gradebook = &tooHeavy
	var invalid *domain.ValidationError
	if err := w.update(open, in); !errors.As(err, &invalid) {
		t.Errorf("a weight of 101: %v, want a validation error", err)
	}
	if got := w.gradebookOf(t, open); got != zero {
		t.Errorf("after the refused update the assignment reads %+v, want %+v", got, zero)
	}
}
