package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

const unitColumns = `u.id::text, u.title, u.release_rule, u.release_on`

func scanUnit(row pgx.Row) (domain.Unit, error) {
	var unit domain.Unit
	var on *time.Time
	if err := row.Scan(&unit.ID, &unit.Title, &unit.Rule, &on); err != nil {
		return domain.Unit{}, err
	}
	if on != nil {
		unit.ReleaseOn = domain.DateOf(*on)
	}
	return unit, nil
}

// AddUnit puts the unit at the end of the course.
func (p *Postgres) AddUnit(ctx context.Context, w domain.Write, courseID string, unit domain.Unit) (added domain.Unit, err error) {
	err = p.InTx(ctx, "courses: add unit", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byCourse, courseID, domain.ErrCourseNotFound)
		if err != nil {
			return err
		}
		held, err := db.Count(ctx, tx, `SELECT count(*) FROM app.course_units WHERE course_id = $1::uuid`, course.id)
		if err != nil {
			return fmt.Errorf("courses: count units: %w", err)
		}
		if held >= domain.MaxUnits {
			return &domain.FullError{Limit: domain.LimitUnits}
		}
		added, err = scanUnit(tx.QueryRow(ctx, `INSERT INTO app.course_units AS u (course_id, ordinal, title, release_rule, release_on)
			 VALUES ($1::uuid, (SELECT coalesce(max(ordinal) + 1, 0) FROM app.course_units WHERE course_id = $1::uuid), $2, $3, $4)
			 RETURNING `+unitColumns, course.id, unit.Title, unit.Rule, dayOrNil(unit.ReleaseOn)))
		if err != nil {
			return fmt.Errorf("courses: insert unit: %w", err)
		}
		if err := record(ctx, tx, w, "course_unit.created", "course_unit", added.ID, map[string]any{titleField: added.Title, courseField: course.id}); err != nil {
			return err
		}
		return touchCourse(ctx, tx, w, course.id)
	})
	return added, err
}

// UpdateUnit changes the unit, and audits each field that changed. A change that
// leaves it as it is writes nothing.
func (p *Postgres) UpdateUnit(ctx context.Context, w domain.Write, id string, fields domain.UnitFields) (unit domain.Unit, err error) {
	err = p.InTx(ctx, "courses: update unit", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byUnit, id, domain.ErrUnitNotFound)
		if err != nil {
			return err
		}
		held, err := unitOf(ctx, tx, course.id, id)
		if err != nil {
			return err
		}
		if unit, err = fields.Apply(held); err != nil {
			return err
		}
		diff := changes{}
		diff.add(titleField, held.Title, unit.Title)
		diff.add("releaseRule", held.Rule, unit.Rule)
		diff.add("releaseOn", dayText(held.ReleaseOn), dayText(unit.ReleaseOn))
		if len(diff) == 0 {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE app.course_units SET title = $2, release_rule = $3, release_on = $4 WHERE id = $1::uuid`,
			id, unit.Title, unit.Rule, dayOrNil(unit.ReleaseOn)); err != nil {
			return fmt.Errorf("courses: update unit: %w", err)
		}
		if err := record(ctx, tx, w, "course_unit.updated", "course_unit", id, diff); err != nil {
			return err
		}
		return touchCourse(ctx, tx, w, course.id)
	})
	if err != nil {
		return domain.Unit{}, err
	}
	return unit, nil
}

func unitOf(ctx context.Context, tx pgx.Tx, courseID, id string) (domain.Unit, error) {
	units, err := unitsOf(ctx, tx, courseID)
	if err != nil {
		return domain.Unit{}, err
	}
	for _, unit := range units {
		if unit.ID == id {
			return unit, nil
		}
	}
	return domain.Unit{}, domain.ErrUnitNotFound
}

// DeleteUnit removes the unit with its lessons and what students finished in
// them.
func (p *Postgres) DeleteUnit(ctx context.Context, w domain.Write, id string) error {
	return p.InTx(ctx, "courses: delete unit", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byUnit, id, domain.ErrUnitNotFound)
		if err != nil {
			return err
		}
		unit, err := unitOf(ctx, tx, course.id, id)
		if err != nil {
			return err
		}
		if err := p.releaseAll(ctx, tx, w, `u.id`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app.course_units WHERE id = $1::uuid`, id); err != nil {
			return fmt.Errorf("courses: delete unit: %w", err)
		}
		if err := record(ctx, tx, w, "course_unit.deleted", "course_unit", id, map[string]any{
			titleField: unit.Title, courseField: course.id, "lessons": len(unit.Lessons),
		}); err != nil {
			return err
		}
		return touchCourse(ctx, tx, w, course.id)
	})
}
