//go:build integration

package application_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/modules/courses/application"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/modules/courses/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
)

type library map[string][2]string

func (l library) Kinds(_ context.Context, scope access.Scope, ids []string) (map[string]string, error) {
	kinds := map[string]string{}
	for _, id := range ids {
		if file, held := l[id]; held && (scope.All || file[0] == scope.UserID) {
			kinds[id] = file[1]
		}
	}
	return kinds, nil
}

type world struct {
	t     *testing.T
	ctx   context.Context
	q     db.Querier
	app   *application.Application
	files library
	now   time.Time
	a, b  string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	pool := connect(t)
	tx, err := pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return worldOn(t, tx, db.NewContext(tx))
}

func connect(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func worldOn(t *testing.T, q db.Querier, dbx db.Context) *world {
	t.Helper()
	w := &world{t: t, ctx: context.Background(), q: q, files: library{}, now: time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)}
	w.app = application.New(repositories.NewPostgres(dbx, adapters.LessonFiles{}, adapters.NewLessonAssignments()), w.files)
	w.app.SetClock(func() time.Time { return w.now })
	w.a, w.b = w.user("teacher", "Cô An"), w.user("teacher", "Thầy Bình")
	return w
}

func (w *world) id(sql string, args ...any) string {
	w.t.Helper()
	var id string
	if err := w.q.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.q.Exec(w.ctx, sql, args...); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
}

func (w *world) user(role, name string) string {
	return w.id(`INSERT INTO app.users (email, full_name, role_id) VALUES ($1, $2, (SELECT id FROM app.roles WHERE builtin_key = $3)) RETURNING id::text`,
		uuid.NewString()+"@example.com", name, role)
}

func (w *world) class(teacher, name string, students ...string) string {
	id := w.id(`INSERT INTO app.classes (name, teacher_id) VALUES ($1, $2) RETURNING id::text`, name, teacher)
	for _, student := range students {
		w.exec(`INSERT INTO app.class_members (class_id, user_id, joined_via) VALUES ($1, $2, 'admin')`, id, student)
	}
	return id
}

func (w *world) give(course, class string) {
	w.exec(`INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by)
		 SELECT $1, id, '2026-12-01', 'self_paced', teacher_id FROM app.classes WHERE id = $2`, course, class)
}

func (w *world) file(owner, kind, mime string) string {
	id := w.id(`INSERT INTO app.media_assets (kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
		 VALUES ($1::app.media_kind, gen_random_uuid()::text, $2, 10, CASE WHEN $1 <> 'image' THEN 90000 END, 'a', sha256(gen_random_uuid()::text::bytea), $3, $3) RETURNING id::text`, kind, mime, owner)
	w.files[id] = [2]string{owner, kind}
	return id
}

func (w *world) wordList(owner string) string {
	list := w.id(`INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Từ vựng', $1) RETURNING id::text`, owner)
	w.exec(`INSERT INTO app.words (list_id, ordinal, term) VALUES ($1, 0, 'ga'), ($1, 1, 'tàu')`, list)
	return list
}

func (w *world) test(owner string, published bool) string {
	test := w.id(`INSERT INTO app.tests (title, owner_id, created_by) VALUES ('Đề', $1, $1) RETURNING id::text`, owner)
	if published {
		w.exec(`INSERT INTO app.test_versions (test_id, version, total_points, published_by) VALUES ($1, 1, 1, $2)`, test, owner)
		w.exec(`UPDATE app.tests SET status = 'published', current_version = 1 WHERE id = $1`, test)
	}
	return test
}

func by(user string) actor.Actor { return actor.Actor{ID: user, Scope: access.Scope{UserID: user}} }

func admin(user string) actor.Actor {
	return actor.Actor{ID: user, Scope: access.Scope{UserID: user, All: true}}
}

func ptr[T any](v T) *T { return &v }

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func (w *world) course(owner, title string) string {
	w.t.Helper()
	return must[domain.Course](w.t)(w.app.Commands.CreateCourse.Handle(w.ctx, command.CreateCourse{By: by(owner), Fields: domain.CourseFields{Title: &title}})).ID
}

func (w *world) unit(owner, course, title string) string {
	w.t.Helper()
	return must[domain.Unit](w.t)(w.app.Commands.AddUnit.Handle(w.ctx, command.AddUnit{By: by(owner), CourseID: course,
		Fields: domain.UnitFields{Title: &title, Rule: ptr(domain.ReleaseOpen)}})).ID
}

func (w *world) lesson(owner, unit string, kind domain.Kind, title string) string {
	w.t.Helper()
	return must[domain.Lesson](w.t)(w.app.Commands.AddLesson.Handle(w.ctx, command.AddLesson{By: by(owner), UnitID: unit, Kind: kind, Title: title})).ID
}

func (w *world) save(who actor.Actor, lesson string, fields domain.LessonFields) (domain.Lesson, error) {
	return w.app.Commands.UpdateLesson.Handle(w.ctx, command.UpdateLesson{By: who, ID: lesson, Fields: fields})
}

func (w *world) read(who actor.Actor, course string) domain.Course {
	w.t.Helper()
	return must[domain.Course](w.t)(w.app.Queries.Course.Handle(w.ctx, query.Course{Scope: who.Scope, ID: course}))
}

func shape(course domain.Course) string {
	var out []string
	for _, unit := range course.Units {
		var titles []string
		for _, lesson := range unit.Lessons {
			titles = append(titles, lesson.Title)
		}
		out = append(out, unit.Title+"("+strings.Join(titles, " ")+")")
	}
	return strings.Join(out, " ")
}

func (w *world) audits(actor string) []string {
	w.t.Helper()
	rows, err := w.q.Query(w.ctx, `SELECT action || ' ' || coalesce(diff::text, '') FROM app.audit_log WHERE actor_user_id = $1 ORDER BY id`, actor)
	if err != nil {
		w.t.Fatal(err)
	}
	return must[[]string](w.t)(pgx.CollectRows(rows, pgx.RowTo[string]))
}

func text(words string) *[]byte {
	return ptr([]byte(`{"format":"semantic_v1","blocks":[{"type":"paragraph","content":[{"type":"text","text":"` + words + `","marks":[]}]}]}`))
}
