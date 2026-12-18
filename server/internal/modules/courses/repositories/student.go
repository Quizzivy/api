package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

// Taken implements domain.Repository.
func (p *Postgres) Taken(ctx context.Context, studentID, lessonID string) (domain.Taken, error) {
	var courseID string
	err := p.QueryRow(ctx, `SELECT u.course_id::text FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id WHERE l.id = $1::uuid`, lessonID).Scan(&courseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Taken{}, nil
	}
	if err != nil {
		return domain.Taken{}, fmt.Errorf("courses: read the lesson's course: %w", err)
	}
	takings, err := takingsOf(ctx, p, studentID, courseID)
	if err != nil || len(takings) == 0 {
		return domain.Taken{}, err
	}
	units, err := outlineOf(ctx, p, courseID)
	return domain.Taken{Units: units, Takings: takings}, err
}

func takingsOf(ctx context.Context, q db.Querier, studentID, courseID string) ([]domain.Taking, error) {
	finished, err := finishedBy(ctx, q, studentID, courseID)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT cc.starts_on, cc.assigned_at, cc.pace, cc.started_units, coalesce(s.time_zone, '')
		  FROM app.course_classes cc
		  JOIN app.classes c ON c.id = cc.class_id AND c.archived_at IS NULL
		  JOIN app.class_members m ON m.class_id = c.id AND m.user_id = $1::uuid
		  JOIN app.users s ON s.id = m.user_id
		 WHERE cc.course_id = $2::uuid ORDER BY lower(c.name), c.id`, studentID, courseID)
	if err != nil {
		return nil, fmt.Errorf("courses: read the student's classes: %w", err)
	}
	takings, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Taking, error) {
		taking := domain.Taking{Finished: finished}
		var on time.Time
		var zone string
		err := row.Scan(&on, &taking.AssignedAt, &taking.Pace, &taking.StartedUnits, &zone)
		taking.StartsOn, taking.Zone = domain.DateOf(on), domain.ZoneOf(zone)
		return taking, err
	})
	if err != nil {
		return nil, fmt.Errorf("courses: read the student's classes: %w", err)
	}
	return takings, nil
}

// finishedWith is when a student first handed in a paper of each test lesson,
// on any assignment of it: one whose time has run out counts from that moment.
const finishedWith = `SELECT a.course_lesson_id AS lesson_id, at.student_id, min(coalesce(at.submitted_at, at.deadline_at)) AS at
		  FROM app.attempts at JOIN app.assignments a ON a.id = at.assignment_id
		 WHERE (at.status IN ('submitted','timed_out','graded') OR (at.status = 'in_progress' AND at.deadline_at <= now()))`

func finishedBy(ctx context.Context, q db.Querier, studentID, courseID string) (map[string]time.Time, error) {
	rows, err := q.Query(ctx, `SELECT x.lesson_id::text, min(x.at) FROM (
		    SELECT p.lesson_id, p.completed_at AS at FROM app.lesson_progress p WHERE p.student_id = $1::uuid
		     UNION ALL
		    SELECT h.lesson_id, h.at FROM (`+finishedWith+` AND at.student_id = $1::uuid AND a.course_lesson_id IS NOT NULL GROUP BY 1, 2) h
		  ) x JOIN app.course_lessons l ON l.id = x.lesson_id JOIN app.course_units u ON u.id = l.unit_id
		 WHERE u.course_id = $2::uuid GROUP BY x.lesson_id`, studentID, courseID)
	if err != nil {
		return nil, fmt.Errorf("courses: read finished lessons: %w", err)
	}
	finished := map[string]time.Time{}
	var id string
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&id, &at}, func() error {
		finished[id] = at
		return nil
	}); err != nil {
		return nil, fmt.Errorf("courses: read finished lessons: %w", err)
	}
	return finished, nil
}

func outlineOf(ctx context.Context, q db.Querier, courseID string) ([]domain.UnitOutline, error) {
	rows, err := q.Query(ctx, `SELECT u.id::text, u.release_rule, u.release_on, l.id::text, l.published_at
		  FROM app.course_units u LEFT JOIN app.course_lessons l ON l.unit_id = u.id AND l.status = 'published'
		 WHERE u.course_id = $1::uuid ORDER BY u.ordinal, l.ordinal`, courseID)
	if err != nil {
		return nil, fmt.Errorf("courses: read the outline: %w", err)
	}
	var units []domain.UnitOutline
	var unit domain.UnitOutline
	var on, published *time.Time
	var lesson *string
	if _, err := pgx.ForEachRow(rows, []any{&unit.ID, &unit.Rule, &on, &lesson, &published}, func() error {
		if len(units) == 0 || units[len(units)-1].ID != unit.ID {
			next := domain.UnitOutline{ID: unit.ID, Rule: unit.Rule}
			if on != nil {
				next.ReleaseOn = domain.DateOf(*on)
			}
			units = append(units, next)
		}
		if lesson != nil {
			last := &units[len(units)-1]
			last.Lessons = append(last.Lessons, domain.LessonOutline{ID: *lesson, PublishedAt: *published})
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("courses: read the outline: %w", err)
	}
	return units, nil
}
