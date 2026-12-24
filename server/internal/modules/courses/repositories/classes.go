package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

const classField = "classId"

type heldClass struct {
	domain.CourseClass
	started int
}

// AddClasses gives the course to those of the classes that do not have it yet.
// It takes the course's lock, which a deletion takes too, so a course is never
// given while it is being deleted.
func (p *Postgres) AddClasses(ctx context.Context, w domain.Write, courseID string, classIDs []string, settings domain.ClassSettings) (classes []domain.CourseClass, err error) {
	err = p.InTx(ctx, "courses: add classes", func(tx pgx.Tx) error {
		course, err := lockCourse(ctx, tx, w.Scope, byCourse, courseID, domain.ErrCourseNotFound)
		if err != nil {
			return err
		}
		if course.status != domain.Published {
			return domain.ErrCourseNotPublished
		}
		if err := lockTaught(ctx, tx, w, classIDs); err != nil {
			return err
		}
		if err := giveCourse(ctx, tx, w, courseID, classIDs, settings); err != nil {
			return err
		}
		if err := p.syncLessons(ctx, tx, w, courseID); err != nil {
			return err
		}
		held, err := classesOf(ctx, tx, w, courseID, classIDs)
		for _, class := range held {
			classes = append(classes, class.CourseClass)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return classes, nil
}

func giveCourse(ctx context.Context, tx pgx.Tx, w domain.Write, courseID string, classIDs []string, settings domain.ClassSettings) error {
	rows, err := tx.Query(ctx, `INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by, assigned_at)
		 SELECT $1::uuid, c.id, $3::date, $4, $5::uuid, $6 FROM unnest($2::uuid[]) c(id) ORDER BY c.id
		 ON CONFLICT (course_id, class_id) DO NOTHING RETURNING class_id::text`,
		courseID, classIDs, dayOrNil(*settings.StartsOn), *settings.Pace, w.ID, w.Now)
	if err != nil {
		return fmt.Errorf("courses: give course: %w", err)
	}
	given, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("courses: give course: %w", err)
	}
	for _, id := range given {
		if err := record(ctx, tx, w, "course.class_added", "course", courseID, map[string]any{
			classField: id, "startsOn": dayText(*settings.StartsOn), "pace": *settings.Pace,
		}); err != nil {
			return err
		}
	}
	return nil
}

func lockTaught(ctx context.Context, tx pgx.Tx, w domain.Write, ids []string) error {
	rows, err := tx.Query(ctx, `SELECT c.archived_at IS NOT NULL FROM app.classes c
		 WHERE c.id = ANY($1::uuid[]) AND c.id IN `+visibility.TaughtClassIDs(2)+` ORDER BY c.id FOR SHARE OF c`, ids, opt.String(w.Scope.UserID))
	if err != nil {
		return fmt.Errorf("courses: lock classes: %w", err)
	}
	archived, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	if err != nil {
		return fmt.Errorf("courses: lock classes: %w", err)
	}
	if len(archived) < len(ids) {
		return domain.ErrClassNotFound
	}
	for _, is := range archived {
		if is {
			return domain.ErrClassArchived
		}
	}
	return nil
}

func classesOf(ctx context.Context, tx pgx.Tx, w domain.Write, courseID string, classIDs []string) ([]heldClass, error) {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.name, cc.starts_on, cc.pace, cc.started_units
		  FROM app.course_classes cc JOIN app.classes c ON c.id = cc.class_id
		 WHERE cc.course_id = $1::uuid AND c.id = ANY($2::uuid[]) AND c.archived_at IS NULL AND c.id IN `+visibility.TaughtClassIDs(3)+`
		 ORDER BY lower(c.name), c.id FOR UPDATE OF cc`, courseID, classIDs, opt.String(w.Scope.UserID))
	if err != nil {
		return nil, fmt.Errorf("courses: read classes: %w", err)
	}
	classes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (heldClass, error) {
		var class heldClass
		var on time.Time
		if err := row.Scan(&class.Class.ID, &class.Class.Name, &on, &class.Pace, &class.started); err != nil {
			return class, err
		}
		class.StartsOn = domain.DateOf(on)
		return class, nil
	})
	if err != nil {
		return nil, fmt.Errorf("courses: read classes: %w", err)
	}
	return classes, nil
}

// UpdateClass changes when one class starts the course, or its pace, and keeps
// count of the units the old ones had let through. A change that leaves both as
// they are writes nothing.
func (p *Postgres) UpdateClass(ctx context.Context, w domain.Write, courseID, classID string, settings domain.ClassSettings) (class domain.CourseClass, err error) {
	err = p.InTx(ctx, "courses: update class", func(tx pgx.Tx) error {
		if _, err := lockCourse(ctx, tx, w.Scope, byCourse, courseID, domain.ErrCourseNotFound); err != nil {
			return err
		}
		held, err := classesOf(ctx, tx, w, courseID, []string{classID})
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return domain.ErrClassNotFound
		}
		class = held[0].CourseClass
		diff := changes{}
		if settings.StartsOn != nil {
			class.StartsOn = *settings.StartsOn
		}
		if settings.Pace != nil {
			class.Pace = *settings.Pace
		}
		diff.add("startsOn", dayText(held[0].StartsOn), dayText(class.StartsOn))
		diff.add("pace", held[0].Pace, class.Pace)
		if len(diff) == 0 {
			return nil
		}
		if err := rewriteClass(ctx, tx, w, courseID, held[0], class); err != nil {
			return err
		}
		diff[classField] = classID
		return record(ctx, tx, w, "course.class_updated", "course", courseID, diff)
	})
	return class, err
}

func rewriteClass(ctx context.Context, tx pgx.Tx, w domain.Write, courseID string, held heldClass, class domain.CourseClass) error {
	var units int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.course_units WHERE course_id = $1::uuid`, courseID).Scan(&units); err != nil {
		return fmt.Errorf("courses: count units: %w", err)
	}
	started := max(held.started, domain.Started(held.StartsOn, held.Pace, units, domain.Today(w.Now)))
	if _, err := tx.Exec(ctx, `UPDATE app.course_classes SET starts_on = $3::date, pace = $4, started_units = $5
		 WHERE course_id = $1::uuid AND class_id = $2::uuid`, courseID, class.Class.ID, dayOrNil(class.StartsOn), class.Pace, started); err != nil {
		return fmt.Errorf("courses: update class: %w", err)
	}
	return nil
}

// RemoveClass takes the course away from one of the caller's classes. It asks
// nothing about the course itself, since the class is the caller's even when a
// share of the course has ended.
func (p *Postgres) RemoveClass(ctx context.Context, w domain.Write, courseID, classID string) error {
	return p.InTx(ctx, "courses: remove class", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM app.courses WHERE id = $1::uuid FOR UPDATE`, courseID); err != nil {
			return fmt.Errorf("courses: lock course: %w", err)
		}
		held, err := classesOf(ctx, tx, w, courseID, []string{classID})
		if err != nil {
			return err
		}
		if len(held) == 0 {
			return domain.ErrClassNotFound
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app.course_classes WHERE course_id = $1::uuid AND class_id = $2::uuid`, courseID, classID); err != nil {
			return fmt.Errorf("courses: remove class: %w", err)
		}
		if err := p.syncLessons(ctx, tx, w, courseID); err != nil {
			return err
		}
		return record(ctx, tx, w, "course.class_removed", "course", courseID, map[string]any{classField: classID})
	})
}

var givenQuery = `SELECT k.title, ` + actor.NameSQL(2) + `, s.id::text, min(c.name)
	  FROM app.course_classes cc
	  JOIN app.courses k ON k.id = cc.course_id
	  JOIN app.classes c ON c.id = cc.class_id
	  JOIN app.class_members m ON m.class_id = c.id
	  JOIN app.users s ON s.id = m.user_id AND s.disabled_at IS NULL AND ` + visibility.StudentLike("s") + `
	 WHERE cc.course_id = $1::uuid AND cc.class_id = ANY($3::uuid[]) AND cc.assigned_by = $2::uuid AND cc.assigned_at = $4
	   AND NOT EXISTS (SELECT 1 FROM app.class_members held
	                     JOIN app.classes other ON other.id = held.class_id AND other.archived_at IS NULL
	                     JOIN app.course_classes before ON before.class_id = other.id
	                    WHERE held.user_id = s.id AND before.course_id = cc.course_id AND before.assigned_at < $4)
	 GROUP BY k.title, s.id ORDER BY s.id`

// Given implements domain.Repository.
func (p *Postgres) Given(ctx context.Context, w domain.Write, courseID string, classIDs []string) (domain.Given, error) {
	var given domain.Given
	students, err := db.QueryMany(ctx, p, givenQuery, []any{courseID, w.ID, classIDs, w.Now}, func(rows pgx.Rows) (domain.GivenTo, error) {
		var to domain.GivenTo
		err := rows.Scan(&given.Title, &given.TeacherName, &to.StudentID, &to.ClassName)
		return to, err
	})
	if err != nil {
		return domain.Given{}, fmt.Errorf("courses: read whom a course reached: %w", err)
	}
	given.Students = students
	return given, nil
}
