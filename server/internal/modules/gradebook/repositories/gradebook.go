package repositories

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

// Classes reads, by name, the classes the caller teaches, and classID when
// the scope reaches it: the teacher workspace lists only the caller's own
// classes, the Admin's too, while a class named by id keeps the scope
// (Quizzivy/api#127). Archived classes come only when classID names one.
func (p *Postgres) Classes(ctx context.Context, scope access.Scope, classID string) ([]domain.Class, error) {
	rows, err := p.Query(ctx, `
		SELECT c.id::text, c.name, c.archived_at IS NOT NULL
		  FROM app.classes c
		 WHERE (c.id IN `+visibility.TaughtClassIDs(2)+` OR ($1::boolean AND c.id = $3::uuid))
		   AND (c.archived_at IS NULL OR c.id = $3::uuid)
		 ORDER BY c.name, c.id`,
		scope.All, opt.String(scope.UserID), opt.String(classID))
	if err != nil {
		return nil, fmt.Errorf("gradebook: classes: %w", err)
	}
	defer rows.Close()
	out := []domain.Class{}
	for rows.Next() {
		var c domain.Class
		if err := rows.Scan(&c.ID, &c.Name, &c.Archived); err != nil {
			return nil, fmt.Errorf("gradebook: classes: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Terms reads every term, newest first.
func (p *Postgres) Terms(ctx context.Context) ([]domain.Term, error) {
	rows, err := p.Query(ctx, `SELECT t.id::text, t.name, t.starts_on, t.ends_on FROM app.terms t ORDER BY t.starts_on DESC, t.id`)
	if err != nil {
		return nil, fmt.Errorf("gradebook: terms: %w", err)
	}
	defer rows.Close()
	out := []domain.Term{}
	for rows.Next() {
		var t domain.Term
		if err := rows.Scan(&t.ID, &t.Name, &t.StartsOn, &t.EndsOn); err != nil {
			return nil, fmt.Errorf("gradebook: terms: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Columns reads the published assignments targeting the class whose close,
// read in the caller's zone, is one of the term's days.
func (p *Postgres) Columns(ctx context.Context, q domain.ColumnsQuery) ([]domain.Column, error) {
	var from, to *time.Time
	if q.Term != nil {
		from, to = &q.Term.StartsOn, &q.Term.EndsOn
	}
	rows, err := p.Query(ctx, `
		SELECT a.id::text, t.title, a.gradebook_category, a.gradebook_weight, a.closes_at
		  FROM app.assignment_classes ac
		  JOIN app.assignments a ON a.id = ac.assignment_id
		  JOIN app.tests t ON t.id = a.test_id
		 WHERE ac.class_id = $1::uuid AND a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
		   AND ($2::date IS NULL OR (a.closes_at AT TIME ZONE $4)::date BETWEEN $2::date AND $3::date)
		 ORDER BY a.closes_at, a.id`,
		q.ClassID, from, to, q.Zone)
	if err != nil {
		return nil, fmt.Errorf("gradebook: columns: %w", err)
	}
	defer rows.Close()
	out := []domain.Column{}
	for rows.Next() {
		var c domain.Column
		if err := rows.Scan(&c.AssignmentID, &c.Title, &c.Category, &c.Weight, &c.ClosesAt); err != nil {
			return nil, fmt.Errorf("gradebook: columns: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// students is the class's current, enabled, student-like members, $1 the
// class; a removed member has no row left, so none is read.
const students = `
		  FROM app.class_members m
		  JOIN app.users u ON u.id = m.user_id
		 WHERE m.class_id = $1::uuid AND u.disabled_at IS NULL AND `

// Rows reads one page of students by name and, for each assignment, the
// counted attempt: the best graded one by earned over total (voided ones
// never count), and the latest handed-in attempt that waits for grading.
// One row comes back per student and assignment, in the columns' order; a
// student without columns comes back once, with no assignment.
func (p *Postgres) Rows(ctx context.Context, q domain.RowsQuery) ([]domain.Row, error) {
	rows, err := p.Query(ctx, `
		WITH page AS (
		  SELECT u.id, u.full_name, u.email`+students+visibility.StudentLike("u")+`
		   ORDER BY u.full_name, u.id
		   LIMIT $3 OFFSET $4
		), cols AS (
		  SELECT c.id, c.n FROM unnest($2::uuid[]) WITH ORDINALITY AS c(id, n)
		), graded AS (
		  SELECT DISTINCT ON (at.student_id, at.assignment_id)
		         at.student_id, at.assignment_id, at.id, at.submitted_at, at.score_earned, at.score_total, at.teacher_note
		    FROM app.attempts at
		   WHERE at.student_id IN (SELECT id FROM page) AND at.assignment_id = ANY($2::uuid[])
		     AND at.graded_at IS NOT NULL AND at.status <> 'voided'
		   ORDER BY at.student_id, at.assignment_id,
		            at.score_earned / nullif(at.score_total, 0) DESC NULLS LAST, at.submitted_at DESC, at.id
		), waiting AS (
		  SELECT DISTINCT ON (at.student_id, at.assignment_id)
		         at.student_id, at.assignment_id, at.id, at.submitted_at, at.teacher_note
		    FROM app.attempts at
		   WHERE at.student_id IN (SELECT id FROM page) AND at.assignment_id = ANY($2::uuid[])
		     AND at.graded_at IS NULL AND at.status IN ('submitted', 'timed_out')
		   ORDER BY at.student_id, at.assignment_id, at.submitted_at DESC, at.id
		)
		SELECT p.id::text, p.full_name, p.email, c.id::text,
		       g.id::text, g.submitted_at, g.score_earned::float8, g.score_total::float8, g.teacher_note,
		       w.id::text, w.submitted_at, w.teacher_note
		  FROM page p
		  LEFT JOIN cols c ON true
		  LEFT JOIN graded g ON g.student_id = p.id AND g.assignment_id = c.id
		  LEFT JOIN waiting w ON w.student_id = p.id AND w.assignment_id = c.id
		 ORDER BY p.full_name, p.id, c.n`,
		q.ClassID, q.AssignmentIDs, q.Limit, q.Offset)
	if err != nil {
		return nil, fmt.Errorf("gradebook: rows: %w", err)
	}
	defer rows.Close()
	out := []domain.Row{}
	for rows.Next() {
		var studentID, name, email string
		var assignmentID *string
		var r read
		if err := rows.Scan(&studentID, &name, &email, &assignmentID,
			&r.gradedID, &r.gradedAt, &r.earned, &r.total, &r.gradedNote, &r.waitingID, &r.waitingAt, &r.waitingNote); err != nil {
			return nil, fmt.Errorf("gradebook: rows: %w", err)
		}
		if len(out) == 0 || out[len(out)-1].StudentID != studentID {
			out = append(out, domain.Row{StudentID: studentID, FullName: name, Email: email, Cells: []domain.Cell{}})
		}
		if assignmentID == nil {
			continue
		}
		last := &out[len(out)-1]
		last.Cells = append(last.Cells, r.cell(*assignmentID))
	}
	return out, rows.Err()
}

// read is one row's counted attempt and waiting attempt, as scanned.
type read struct {
	gradedID, waitingID     *string
	gradedAt, waitingAt     *time.Time
	earned, total           *float64
	gradedNote, waitingNote *string
}

func (r read) cell(assignmentID string) domain.Cell {
	c := domain.Cell{AssignmentID: assignmentID, State: domain.Missing, AwaitingGrading: r.waitingID != nil}
	switch {
	case r.gradedID != nil:
		c.State, c.AttemptID, c.SubmittedAt = domain.Graded, *r.gradedID, r.gradedAt
		c.Note = deref(r.gradedNote)
		if r.earned != nil && r.total != nil {
			c.Score, c.Max = *r.earned, *r.total
			if *r.total > 0 {
				ratio := *r.earned / *r.total
				c.Ratio = &ratio
			}
		}
	case r.waitingID != nil:
		c.State, c.AttemptID, c.SubmittedAt, c.Note = domain.Pending, *r.waitingID, r.waitingAt, deref(r.waitingNote)
	}
	return c
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Students counts the class's rows over all pages.
func (p *Postgres) Students(ctx context.Context, classID string) (int, error) {
	var n int
	if err := p.QueryRow(ctx, `SELECT count(*)`+students+visibility.StudentLike("u"), classID).Scan(&n); err != nil {
		return 0, fmt.Errorf("gradebook: students: %w", err)
	}
	return n, nil
}
