package repositories

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
)

// Assignments makes and changes the assignments that deliver test lessons, in
// the transaction that changes the course.
type Assignments interface {
	Give(ctx context.Context, tx pgx.Tx, w domain.Write, delivery domain.Delivery) error
	// Target gives the assignment exactly the classes, and opens it again when
	// its last class had left it. With no class it closes.
	Target(ctx context.Context, tx pgx.Tx, w domain.Write, id string, delivery domain.Delivery) error
	// Release closes the assignment, which keeps its classes and papers as one a
	// teacher made by hand.
	Release(ctx context.Context, tx pgx.Tx, w domain.Write, id, lessonID string) error
	// Lengthen moves the assignment's close later by the given time, as the
	// system and telling nobody.
	Lengthen(ctx context.Context, tx pgx.Tx, id string, by time.Duration, now time.Time) error
}

type deliveryKey struct{ lesson, teacher string }

type delivered struct {
	id       string
	testID   string
	classIDs []string
}

type wanted struct {
	domain.Delivery
	testID string
}

// syncLessons brings the assignments of the course's test lessons in line with
// its classes: one for each published test lesson and each teacher with classes
// on the course. A run that finds them so writes nothing. The lock is the
// course's own, for the writers that do not hold its row.
func (p *Postgres) syncLessons(ctx context.Context, tx pgx.Tx, w domain.Write, courseID string) error {
	if err := lockSync(ctx, tx, courseID); err != nil {
		return err
	}
	held, err := deliveredBy(ctx, tx, `u.course_id`, courseID)
	if err != nil {
		return err
	}
	deliveries, err := wantedBy(ctx, tx, courseID)
	if err != nil {
		return err
	}
	for _, want := range deliveries {
		key := deliveryKey{want.LessonID, want.TeacherID}
		have, found := held[key]
		delete(held, key)
		if err := p.deliver(ctx, tx, w, want, have, found); err != nil {
			return err
		}
	}
	return p.leave(ctx, tx, w, courseID, held)
}

func lockSync(ctx context.Context, tx pgx.Tx, courseID string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('course:' || $1::text, 0))`, courseID); err != nil {
		return fmt.Errorf("courses: lock assignments: %w", err)
	}
	return nil
}

func (p *Postgres) deliver(ctx context.Context, tx pgx.Tx, w domain.Write, want wanted, have delivered, found bool) error {
	if found && have.testID != want.testID {
		if err := p.replace(ctx, tx, w, have.id, want.LessonID); err != nil {
			return err
		}
		found = false
	}
	if !found {
		return p.assignments.Give(ctx, tx, w, want.Delivery)
	}
	if slices.Equal(have.classIDs, want.ClassIDs) {
		return nil
	}
	return p.assignments.Target(ctx, tx, w, have.id, want.Delivery)
}

// leave takes the classes that no longer have the course off the assignments
// that no published lesson wants, such as one whose lesson went back to draft.
func (p *Postgres) leave(ctx context.Context, tx pgx.Tx, w domain.Write, courseID string, held map[deliveryKey]delivered) error {
	for key, have := range held {
		classes, err := classesStillWith(ctx, tx, courseID, have.classIDs)
		if err != nil {
			return err
		}
		if slices.Equal(have.classIDs, classes) {
			continue
		}
		if err := p.assignments.Target(ctx, tx, w, have.id, domain.Delivery{LessonID: key.lesson, TeacherID: key.teacher, ClassIDs: classes}); err != nil {
			return err
		}
	}
	return nil
}

func classesStillWith(ctx context.Context, tx pgx.Tx, courseID string, classIDs []string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT class_id::text FROM app.course_classes
		 WHERE course_id = $1::uuid AND class_id = ANY($2::uuid[]) ORDER BY class_id`, courseID, classIDs)
	if err != nil {
		return nil, fmt.Errorf("courses: read the classes still taught: %w", err)
	}
	classes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("courses: read the classes still taught: %w", err)
	}
	return classes, nil
}

// wantedBy reads what each published test lesson should be delivered as. A class
// given to another teacher stays with the assignment it has, where its papers
// are, and lessons published from then on are the new teacher's.
func wantedBy(ctx context.Context, tx pgx.Tx, courseID string) ([]wanted, error) {
	rows, err := tx.Query(ctx, `SELECT l.id::text, d.teacher_id::text, v.id::text, t.id::text, array_agg(c.id::text ORDER BY c.id)
		  FROM app.course_units u
		  JOIN app.course_lessons l ON l.unit_id = u.id AND l.kind = 'test' AND l.status = 'published'
		  JOIN app.tests t ON t.id = l.test_id AND t.deleted_at IS NULL AND t.status = 'published'
		  JOIN app.test_versions v ON v.test_id = t.id AND v.version = t.current_version
		  JOIN app.course_classes cc ON cc.course_id = u.course_id
		  JOIN app.classes c ON c.id = cc.class_id
		 CROSS JOIN LATERAL (SELECT coalesce((SELECT a.created_by FROM app.assignments a JOIN app.assignment_classes ac ON ac.assignment_id = a.id
		                                       WHERE a.course_lesson_id = l.id AND ac.class_id = c.id ORDER BY a.id LIMIT 1), c.teacher_id) AS teacher_id) d
		 WHERE u.course_id = $1::uuid
		 GROUP BY u.ordinal, l.ordinal, l.id, d.teacher_id, v.id, t.id
		 ORDER BY u.ordinal, l.ordinal, d.teacher_id`, courseID)
	if err != nil {
		return nil, fmt.Errorf("courses: read test lessons: %w", err)
	}
	deliveries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (wanted, error) {
		var want wanted
		return want, row.Scan(&want.LessonID, &want.TeacherID, &want.VersionID, &want.testID, &want.ClassIDs)
	})
	if err != nil {
		return nil, fmt.Errorf("courses: read test lessons: %w", err)
	}
	return deliveries, nil
}

func deliveredBy(ctx context.Context, tx pgx.Tx, column, id string) (map[deliveryKey]delivered, error) {
	rows, err := tx.Query(ctx, `SELECT l.id::text, a.created_by::text, a.id::text, a.test_id::text,
		       ARRAY(SELECT ac.class_id::text FROM app.assignment_classes ac WHERE ac.assignment_id = a.id ORDER BY ac.class_id)
		  FROM app.assignments a
		  JOIN app.course_lessons l ON l.id = a.course_lesson_id
		  JOIN app.course_units u ON u.id = l.unit_id
		 WHERE `+column+` = $1::uuid`, id)
	if err != nil {
		return nil, fmt.Errorf("courses: read assignments: %w", err)
	}
	held := map[deliveryKey]delivered{}
	var key deliveryKey
	var one delivered
	if _, err := pgx.ForEachRow(rows, []any{&key.lesson, &key.teacher, &one.id, &one.testID, &one.classIDs}, func() error {
		held[key] = delivered{one.id, one.testID, slices.Clone(one.classIDs)}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("courses: read assignments: %w", err)
	}
	return held, nil
}

func (p *Postgres) release(ctx context.Context, tx pgx.Tx, w domain.Write, id, lessonID string) error {
	if err := p.assignments.Release(ctx, tx, w, id, lessonID); err != nil {
		return fmt.Errorf("courses: release assignment: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.assignments SET course_lesson_id = NULL WHERE id = $1::uuid`, id); err != nil {
		return fmt.Errorf("courses: detach assignment: %w", err)
	}
	return nil
}

// replace releases the assignment of a lesson whose test has changed. Students
// who handed the old test in keep the lesson as finished, so nothing it had
// opened to them closes.
func (p *Postgres) replace(ctx context.Context, tx pgx.Tx, w domain.Write, id, lessonID string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at)
		 `+finishedWith+` AND a.id = $1::uuid GROUP BY 1, 2
		 ON CONFLICT (lesson_id, student_id) DO NOTHING`, id); err != nil {
		return fmt.Errorf("courses: keep finished lessons: %w", err)
	}
	return p.release(ctx, tx, w, id, lessonID)
}

func (p *Postgres) releaseAll(ctx context.Context, tx pgx.Tx, w domain.Write, column, id string) error {
	held, err := deliveredBy(ctx, tx, column, id)
	if err != nil {
		return err
	}
	for key, have := range held {
		if err := p.release(ctx, tx, w, have.id, key.lesson); err != nil {
			return err
		}
	}
	return nil
}
