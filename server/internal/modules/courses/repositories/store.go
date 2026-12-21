// Package repositories keeps the courses module's data in Postgres.
package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/audit"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

// Postgres is the courses module's domain.Repository.
type Postgres struct {
	db.Repository
	files       Files
	assignments Assignments
	copies      Copies
}

// Files holds a file still while a lesson is given it.
type Files interface {
	// Lock takes the file's row until tx ends, so the file cannot be deleted
	// before the lesson names it, and is false for a file that is missing,
	// deleted or no longer stored.
	Lock(ctx context.Context, tx pgx.Tx, assetID string) (bool, error)
}

// NewPostgres builds the repository over dbx. files locks what lessons play and
// show, and assignments delivers the test lessons.
func NewPostgres(dbx db.Context, files Files, assignments Assignments) *Postgres {
	return &Postgres{Repository: db.NewRepository(dbx), files: files, assignments: assignments}
}

// Copies copies what a lesson uses for the actor of a course's copy, in its
// transaction. What the course uses is read through the course, whoever may
// read it alone.
type Copies interface {
	WordList(ctx context.Context, tx pgx.Tx, w domain.Write, id string) (string, error)
	Test(ctx context.Context, tx pgx.Tx, w domain.Write, id string) (string, error)
}

// WithCopies supplies what CopyCourse needs.
func (p *Postgres) WithCopies(copies Copies) *Postgres {
	p.copies = copies
	return p
}

var _ domain.Repository = (*Postgres)(nil)

const (
	titleField  = "title"
	courseField = "courseId"
)

const personName = `coalesce(nullif(p.display_name, ''), p.full_name)`

func matches(column string, placeholder int) string {
	return fmt.Sprintf(`app.immutable_unaccent(lower(%s)) LIKE '%%' || app.immutable_unaccent(lower($%d)) || '%%'`, column, placeholder)
}

type lockedCourse struct {
	id     string
	owner  string
	access domain.Access
	status domain.Status
}

const (
	byCourse = `$1::uuid`
	byUnit   = `(SELECT u.course_id FROM app.course_units u WHERE u.id = $1::uuid)`
	byLesson = `(SELECT u.course_id FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id WHERE l.id = $1::uuid)`
)

func lockCourse(ctx context.Context, tx pgx.Tx, scope access.Scope, course, id string, missing error) (lockedCourse, error) {
	var locked lockedCourse
	err := tx.QueryRow(ctx, `SELECT k.id::text, k.owner_id::text, `+visibility.CourseAccess("k", 2, 3)+`, k.status FROM app.courses k
		 WHERE k.id = `+course+` AND k.deleted_at IS NULL AND `+visibility.CourseAccess("k", 2, 3)+` IS NOT NULL
		   FOR UPDATE OF k`, id, scope.All, opt.String(scope.UserID)).Scan(&locked.id, &locked.owner, &locked.access, &locked.status)
	if err != nil {
		return lockedCourse{}, fmt.Errorf("courses: lock course: %w", notFoundAs(err, missing))
	}
	return locked, nil
}

func lockForEdit(ctx context.Context, tx pgx.Tx, scope access.Scope, course, id string, missing error) (lockedCourse, error) {
	locked, err := lockCourse(ctx, tx, scope, course, id, missing)
	if err != nil {
		return locked, err
	}
	return locked, locked.access.CanEdit()
}

func touchCourse(ctx context.Context, tx pgx.Tx, w domain.Write, id string) error {
	if _, err := tx.Exec(ctx, `UPDATE app.courses SET updated_by = $1::uuid WHERE id = $2::uuid`, w.ID, id); err != nil {
		return fmt.Errorf("courses: touch course: %w", err)
	}
	return nil
}

func notFoundAs(err, as error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return as
	}
	return err
}

func record(ctx context.Context, tx pgx.Tx, w domain.Write, action, entity, id string, diff map[string]any) error {
	encoded, err := json.Marshal(diff)
	if err != nil {
		return fmt.Errorf("courses: audit: %w", err)
	}
	return audit.Write(ctx, tx, audit.Entry{
		ActorUserID: &w.ID, Action: action, Entity: entity, EntityID: &id, OccurredAt: w.Now,
		IP: w.IPValue(), UserAgent: w.UserAgentValue(), Diff: encoded,
	})
}

type changes map[string]any

func (c changes) add(field string, old, became any) {
	if old != became {
		c[field] = map[string]any{"old": old, "new": became}
	}
}

func orNil(text string) any {
	if text == "" {
		return nil
	}
	return text
}

func dayOrNil(day domain.Date) *time.Time {
	if day == (domain.Date{}) {
		return nil
	}
	midnight := day.Time()
	return &midnight
}

func dayText(day domain.Date) any {
	if day == (domain.Date{}) {
		return nil
	}
	return day.Time().Format(time.DateOnly)
}
