//go:build integration

package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
)

type recordings map[string]string

func (r recordings) Readable(_ context.Context, scope access.Scope, id string) (bool, error) {
	return r[id] != "" && (scope.All || r[id] == scope.UserID), nil
}

type world struct {
	t     *testing.T
	tx    pgx.Tx
	app   *application.Application
	audio recordings
	now   time.Time
	a, b  string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	w := &world{t: t, tx: tx, audio: recordings{}, now: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)}
	w.app = application.New(repositories.NewPostgres(db.NewContext(tx)).WithFiles(adapters.RecordingFiles{})).WithRecordings(w.audio)
	w.app.SetClock(func() time.Time { return w.now })
	w.a, w.b = w.user("teacher", "Cô An"), w.user("teacher", "Thầy Bình")
	return w
}

func (w *world) id(sql string, args ...any) string {
	w.t.Helper()
	var id string
	if err := w.tx.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.tx.Exec(context.Background(), sql, args...); err != nil {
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

func (w *world) give(list, class string) {
	w.exec(`INSERT INTO app.flashcard_assignments (word_list_id, class_id, assigned_by) SELECT $1, id, teacher_id FROM app.classes WHERE id = $2`, list, class)
}

func (w *world) graded(student, word string, grade, interval int) {
	w.exec(`INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_grade, last_review_id, first_reviewed_at, last_reviewed_at)
		 VALUES ($1, $2, 2.5, $3, 1, 0, $4, $5, gen_random_uuid(), $4, $4)`, student, word, interval, w.now, grade)
}

func by(user string) actor.Actor { return actor.Actor{ID: user, Scope: access.Scope{UserID: user}} }

func admin(user string) actor.Actor {
	return actor.Actor{ID: user, Scope: access.Scope{UserID: user, All: true}}
}

func text(s string) *string { return &s }

func (w *world) list(owner, name string, terms ...string) domain.List {
	w.t.Helper()
	list, err := w.app.Commands.CreateList.Handle(context.Background(), command.CreateList{By: by(owner), Fields: domain.ListFields{Name: &name}})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, term := range terms {
		w.add(owner, list.ID, term)
	}
	return list
}

func (w *world) add(owner, list, term string) domain.Word {
	w.t.Helper()
	word, err := w.app.Commands.AddWord.Handle(context.Background(), command.AddWord{By: by(owner), ListID: list, Fields: domain.WordFields{Term: &term}})
	if err != nil {
		w.t.Fatal(err)
	}
	return word
}

func (w *world) words(who actor.Actor, filter domain.WordFilter) query.WordPage {
	w.t.Helper()
	page, err := w.app.Queries.Words.Handle(context.Background(), query.Words{Scope: who.Scope, Filter: filter})
	if err != nil {
		w.t.Fatal(err)
	}
	return page
}

func (w *world) terms(owner, list string) string {
	w.t.Helper()
	var out []string
	for _, row := range w.words(by(owner), domain.WordFilter{ListID: list, Limit: 100}).Items {
		out = append(out, row.Term)
	}
	return strings.Join(out, " ")
}

func (w *world) wordID(list, term string) string {
	w.t.Helper()
	return w.id(`SELECT id::text FROM app.words WHERE list_id = $1 AND term = $2`, list, term)
}

func (w *world) audits(actor string) []string {
	w.t.Helper()
	rows, err := w.tx.Query(context.Background(), `SELECT action || ' ' || coalesce(diff::text, '') FROM app.audit_log WHERE actor_user_id = $1 ORDER BY id`, actor)
	if err != nil {
		w.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func percent(p *int) string {
	if p == nil {
		return "none"
	}
	return fmt.Sprintf("%d%%", *p)
}
