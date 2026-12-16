//go:build integration

package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
)

func (w *world) grades(t *testing.T, today string, q query.StudentGrades) (domain.StudentGrades, error) {
	t.Helper()
	return w.app(today).Queries.StudentGrades.Handle(context.Background(), q)
}

func (w *world) mustGrades(t *testing.T, today string, q query.StudentGrades) domain.StudentGrades {
	t.Helper()
	g, err := w.grades(t, today, q)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func item(g domain.StudentGrades, assignment string) *domain.StudentGradeItem {
	for i := range g.Items {
		if g.Items[i].AssignmentID == assignment {
			return &g.Items[i]
		}
	}
	return nil
}

func (w *world) attemptOf(t *testing.T, assignment, student string, no int) string {
	t.Helper()
	return w.id(t, `SELECT id::text FROM app.attempts WHERE assignment_id = $1 AND student_id = $2 AND attempt_no = $3`, assignment, student, no)
}

func TestTheStudentSeesTheBestGradedScoreAndPendingWithoutNumbers(t *testing.T) {
	w := newWorld(t, true)
	section := w.id(t, `INSERT INTO app.test_version_sections (test_version_id, ordinal, title) VALUES ($1, 0, 'Phần 1') RETURNING id::text`, w.version)
	reading := w.id(t, `INSERT INTO app.test_version_questions (test_version_section_id, ordinal, type, prompt, points, skill) VALUES ($1, 0, 'short_answer', 'Đọc', 6, 'reading') RETURNING id::text`, section)
	writing := w.id(t, `INSERT INTO app.test_version_questions (test_version_section_id, ordinal, type, prompt, points, skill) VALUES ($1, 1, 'short_answer', 'Viết', 4, 'writing') RETURNING id::text`, section)
	best := w.attemptOf(t, w.a1, w.an, 2)
	w.id(t, `INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual, auto_score) VALUES ($1, $2, '{"text":"x"}', false, 6) RETURNING attempt_id::text`, best, reading)
	w.id(t, `INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual, auto_score) VALUES ($1, $2, '{"text":"x"}', false, 3) RETURNING attempt_id::text`, best, writing)
	waiting := w.attemptOf(t, w.a2, w.an, 1)
	w.id(t, `INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual) VALUES ($1, $2, '{"text":"x"}', true) RETURNING attempt_id::text`, waiting, writing)

	g := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.an})
	one := item(g, w.a1)
	if one == nil || one.Display != domain.DisplayScore || one.AttemptID != best || one.Score != 9 || one.Percent == nil || *one.Percent != 90 {
		t.Fatalf("a1 %+v, want the best graded 9/10; the voided 10 ignored", one)
	}
	if one.Class == nil || one.Class.ID != w.classA {
		t.Errorf("a1's class %+v, want Lớp A", one.Class)
	}
	two := item(g, w.a2)
	if two == nil || two.Display != domain.DisplayPending || two.AttemptID != waiting || two.Percent != nil || two.Score != 0 {
		t.Errorf("a2 %+v, want pending with no number", two)
	}
	if g.Average == nil || *g.Average != 90 {
		t.Errorf("average %v, want 90: the pending item counts nothing", g.Average)
	}
	if len(g.Skills) != 2 || g.Skills[0].Skill != "reading" || g.Skills[0].Percent != 100 || g.Skills[1].Skill != "writing" || g.Skills[1].Percent != 75 {
		t.Errorf("skills %+v, want reading 100, writing 75", g.Skills)
	}
	if len(g.Classes) != 1 || g.Classes[0].ID != w.classA {
		t.Errorf("classes %+v, want Lớp A: the archived and B's classes hold no result of An's", g.Classes)
	}
	if b := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.binh}); item(b, w.a1) == nil || item(b, w.a1).Score != 5 || item(b, w.a2) != nil {
		t.Errorf("Bình's grades %+v, want only Bình's own a1", b.Items)
	}
}

func TestAWithheldScoreIsNotShownNorChosenNorAveraged(t *testing.T) {
	w := newWorld(t, true)
	w.id(t, `UPDATE app.assignments SET review_show_score = false WHERE id = $1 RETURNING id::text`, w.a1)
	// Bình's latest attempt on a1 now graded lower than the first.
	latest := w.attemptOf(t, w.a1, w.binh, 2)
	w.id(t, `UPDATE app.attempts SET status = 'graded', graded_at = submitted_at + interval '1 hour', score_earned = 2, score_total = 10 WHERE id = $1 RETURNING id::text`, latest)
	g := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.binh})
	it := item(g, w.a1)
	if it == nil || it.Display != domain.DisplaySubmitted || it.AttemptID != latest || it.Percent != nil || it.Score != 0 || it.Band != nil {
		t.Fatalf("a1 %+v, want the latest handed in with nothing shown", it)
	}
	if g.Average != nil || len(g.Skills) != 0 {
		t.Errorf("average %v, skills %v, want none from a withheld score", g.Average, g.Skills)
	}
}

func TestAScoreReleasedAfterTheCloseWaitsForTheStudentsOwnClose(t *testing.T) {
	w := newWorld(t, true)
	w.id(t, `UPDATE app.assignments SET review_release = 'after_close' WHERE id = $1 RETURNING id::text`, w.a1)
	w.id(t, `INSERT INTO app.assignment_student_overrides (assignment_id, student_id, closes_at, reason, created_by) VALUES ($1, $2, TIMESTAMPTZ '2091-02-20 10:00Z', 'Ốm', $3) RETURNING student_id::text`, w.a1, w.an, w.a)
	before := w.mustGrades(t, "2091-02-15", query.StudentGrades{StudentID: w.an})
	if it := item(before, w.a1); it == nil || it.Display != domain.DisplaySubmitted || it.AttemptID != w.attemptOf(t, w.a1, w.an, 2) {
		t.Errorf("before An's own close: %+v, want submitted, the latest handed in (the voided third never chosen)", it)
	}
	after := w.mustGrades(t, "2091-02-21", query.StudentGrades{StudentID: w.an})
	if it := item(after, w.a1); it == nil || it.Display != domain.DisplayScore || it.Score != 9 {
		t.Errorf("after An's own close: %+v, want the score", it)
	}
}

func TestGradesAreFilteredByOwnClassAndPaged(t *testing.T) {
	w := newWorld(t, true)
	if _, err := w.grades(t, "2091-03-15", query.StudentGrades{StudentID: w.binh, ClassID: w.classB}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("a class Bình is not in: %v, want ErrNotFound", err)
	}
	inB := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.an, ClassID: w.classB})
	if len(inB.Items) != 0 || inB.Average != nil {
		t.Errorf("An through Lớp B: %+v, want nothing: no assignment is given through it", inB.Items)
	}
	page := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.an, Limit: 1})
	if len(page.Items) != 1 || page.Items[0].AssignmentID != w.a2 || page.NextBefore == nil {
		t.Fatalf("first page %+v, want a2, the newest, and a next page", page.Items)
	}
	next := w.mustGrades(t, "2091-03-15", query.StudentGrades{StudentID: w.an, Limit: 1, Before: page.NextBefore})
	if len(next.Items) != 1 || next.Items[0].AssignmentID != w.a1 || next.NextBefore != nil {
		t.Errorf("second page %+v, want a1 and no next page", next.Items)
	}
	if next.Items[0].SubmittedAt.After(*page.NextBefore) || page.NextBefore.Equal(time.Time{}) {
		t.Errorf("the cursor %v does not order the pages", page.NextBefore)
	}
}
