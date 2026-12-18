package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
)

// schedulerLockKey is the notification scheduler's key in the 73819
// advisory-lock space (20-data-model.md), whose runs extend the windows.
const schedulerLockKey = 42

const extendable = `
		  FROM app.assignments a
		  JOIN app.course_lessons l ON l.id = a.course_lesson_id
		  JOIN app.course_units u ON u.id = l.unit_id
		 WHERE a.closed_at IS NULL AND a.closes_at > $1::timestamptz
		   AND EXISTS (SELECT 1 FROM app.course_classes cc JOIN app.classes c ON c.id = cc.class_id AND c.archived_at IS NULL
		                 JOIN app.assignment_classes ac ON ac.class_id = c.id AND ac.assignment_id = a.id
		                WHERE cc.course_id = u.course_id)`

// ExtendWindows implements domain.Repository.
func (p *Postgres) ExtendWindows(ctx context.Context, now time.Time) (extended int, busy bool, err error) {
	err = p.InTx(ctx, "courses: extend windows", func(tx pgx.Tx) error {
		var locked bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(73819, $1)`, schedulerLockKey).Scan(&locked); err != nil {
			return fmt.Errorf("courses: the scheduler's lock: %w", err)
		}
		if !locked {
			busy = true
			return nil
		}
		courses, err := ending(ctx, tx, `DISTINCT u.course_id::text`, now, "")
		if err != nil {
			return err
		}
		for _, course := range courses {
			count, err := p.extendCourse(ctx, tx, course, now)
			if err != nil {
				return err
			}
			extended += count
		}
		return nil
	})
	return extended, busy, err
}

func (p *Postgres) extendCourse(ctx context.Context, tx pgx.Tx, courseID string, now time.Time) (int, error) {
	if err := lockSync(ctx, tx, courseID); err != nil {
		return 0, err
	}
	assignments, err := ending(ctx, tx, `a.id::text`, now, courseID)
	if err != nil {
		return 0, err
	}
	for _, id := range assignments {
		if err := p.assignments.Lengthen(ctx, tx, id, domain.AssignmentWindow, now); err != nil {
			return 0, fmt.Errorf("courses: extend window: %w", err)
		}
	}
	return len(assignments), nil
}

func ending(ctx context.Context, tx pgx.Tx, column string, now time.Time, courseID string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT `+column+extendable+`
		   AND a.closes_at < $2::timestamptz AND ($3::uuid IS NULL OR u.course_id = $3::uuid) ORDER BY 1`, now, now.Add(domain.WindowMargin), orNil(courseID))
	if err != nil {
		return nil, fmt.Errorf("courses: read ending windows: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("courses: read ending windows: %w", err)
	}
	return ids, nil
}

// NextExtension implements domain.Repository.
func (p *Postgres) NextExtension(ctx context.Context, now time.Time) (*time.Time, error) {
	var closes *time.Time
	if err := p.QueryRow(ctx, `SELECT min(a.closes_at)`+extendable, now).Scan(&closes); err != nil {
		return nil, fmt.Errorf("courses: read the next ending window: %w", err)
	}
	if closes == nil {
		return nil, nil
	}
	// The margin is passed, not met, at the moment after it.
	due := closes.Add(time.Second - domain.WindowMargin)
	return &due, nil
}
