package repositories

import (
	"context"
	"fmt"
	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/schedule"
	"quizzivy/internal/shared/visibility"
	"time"

	"github.com/jackc/pgx/v5"
)

func closesOf(also string) string {
	return `
	SELECT t.title, ` + actor.NameSQL(2) + `, greatest(a.opens_at, a.published_at), s.id::text, ` + schedule.CloseOf("o") + `
	  FROM app.assignments a
	  JOIN app.tests t ON t.id = a.test_id
	  JOIN app.users s ON s.id IN ` + visibility.Roster("a.id") + `
	  ` + schedule.OverrideJoin("s.id") + `
	 WHERE a.id = $1::uuid AND a.published_at IS NOT NULL
	   AND s.disabled_at IS NULL
	   AND s.role_id IN (SELECT r.id FROM app.student_like_roles r)
	   AND ` + also + `
	 ORDER BY s.id`
}

var (
	closesMovedQuery   = closesOf(`(o.closes_at IS NULL OR o.closes_at < ` + schedule.CloseOf("") + `)`)
	closesGrantedQuery = closesOf(`s.id = ANY($3::uuid[]) AND o.closes_at > ` + schedule.CloseOf(""))
	unfinishedQuery    = closesOf(unfinished)
	windowMovedQuery   = closesOf(unfinished + `
	   AND (` + schedule.CloseOf("o") + ` <> greatest(least(a.closed_at, $5::timestamptz), o.closes_at)
	        OR a.opens_at <> $4::timestamptz AND greatest(a.opens_at, $4::timestamptz) > $3::timestamptz)`)
	deletedQuery = closesOf(`a.course_lesson_id IS NULL
	   AND greatest(a.opens_at, a.published_at) < least(` + schedule.CloseOf("") + `, $3::timestamptz)`)
)

// unfinished is a student who has not handed in, with their own close after $3.
var unfinished = schedule.CloseOf("o") + ` > $3::timestamptz
	   AND NOT EXISTS (SELECT 1 FROM app.attempts at
	                    WHERE at.assignment_id = a.id AND at.student_id = s.id
	                      AND (at.status IN ('submitted','timed_out','graded')
	                           OR (at.status = 'in_progress' AND at.deadline_at <= $3::timestamptz)))`

// ClosesMoved reads the enabled students of a published assignment whose own
// close the assignment's last extension changed, each with the close they now
// have, and the name of actorID, who moved it. It reads the state as it stands,
// outside the extension's transaction.
func (s *Postgres) ClosesMoved(ctx context.Context, assignmentID, actorID string) (domain.Extension, error) {
	return s.closes(ctx, closesMovedQuery, assignmentID, actorID)
}

// ClosesGranted reads those of studentIDs, enabled students of a published
// assignment, whose override closes after the assignment's own close, each
// with the close they now have, and the name of actorID, who gave it.
func (s *Postgres) ClosesGranted(ctx context.Context, assignmentID, actorID string, studentIDs []string) (domain.Extension, error) {
	return s.closes(ctx, closesGrantedQuery, assignmentID, actorID, studentIDs)
}

// WindowMoved reads whom a move of the assignment's window from was reached:
// domain.Repository says who they are.
func (s *Postgres) WindowMoved(ctx context.Context, assignmentID, actorID string, was domain.Window, now time.Time) (domain.Extension, error) {
	return s.closes(ctx, windowMovedQuery, assignmentID, actorID, now, was.OpensAt, was.ClosesAt)
}

// Unfinished reads the students who have not handed in and still can.
func (s *Postgres) Unfinished(ctx context.Context, assignmentID, actorID string, now time.Time) (domain.Extension, error) {
	return s.closes(ctx, unfinishedQuery, assignmentID, actorID, now)
}

type closeRow struct {
	title   string
	teacher string
	opens   time.Time
	student domain.StudentClose
}

func (s *Postgres) closes(ctx context.Context, sql string, args ...any) (domain.Extension, error) {
	return closes(ctx, s, sql, args...)
}

func closes(ctx context.Context, q db.Querier, sql string, args ...any) (domain.Extension, error) {
	rows, err := db.QueryMany(ctx, q, sql, args, func(rows pgx.Rows) (closeRow, error) {
		var r closeRow
		err := rows.Scan(&r.title, &r.teacher, &r.opens, &r.student.StudentID, &r.student.ClosesAt)
		return r, err
	})
	if err != nil {
		return domain.Extension{}, fmt.Errorf("assignments: read moved closes: %w", err)
	}
	var out domain.Extension
	for _, r := range rows {
		out.Title, out.TeacherName, out.OpensAt = r.title, r.teacher, r.opens
		out.Students = append(out.Students, r.student)
	}
	return out, nil
}
