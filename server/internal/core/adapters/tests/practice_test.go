//go:build integration

package adapters_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/core/adapters"
	coursesapp "quizzivy/internal/modules/courses/application"
	coursesrepo "quizzivy/internal/modules/courses/repositories"
	notificationsapp "quizzivy/internal/modules/notifications/application"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsrepo "quizzivy/internal/modules/notifications/repositories"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

// TestAStudentFindsOnePracticeReminderADayUnlessTheySwitchedItOff runs over the
// evening of the 16th, on which a unit of their course opens, and the next.
func TestAStudentFindsOnePracticeReminderADayUnlessTheySwitchedItOff(t *testing.T) {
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
	one := func(sql string, args ...any) (out string) {
		t.Helper()
		if err := tx.QueryRow(ctx, sql, args...).Scan(&out); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return out
	}
	person := func(role string) string {
		return one(`INSERT INTO app.users (email, full_name, role_id) VALUES ($1, 'Ai đó', (SELECT id FROM app.roles WHERE builtin_key = $2)) RETURNING id::text`, uuid.NewString()+"@example.com", role)
	}
	teacher, reminded, silenced := person("teacher"), person("student"), person("student")
	class := one(`INSERT INTO app.classes (name, teacher_id) VALUES ('Lớp', $1) RETURNING id::text`, teacher)
	list := one(`INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Từ', $1) RETURNING id::text`, teacher)
	one(`INSERT INTO app.words (list_id, ordinal, term) VALUES ($1, 0, 'ant') RETURNING id::text`, list)
	one(`INSERT INTO app.flashcard_assignments (word_list_id, class_id, assigned_by) VALUES ($1, $2, $3) RETURNING id::text`, list, class, teacher)
	for _, student := range []string{reminded, silenced} {
		one(`INSERT INTO app.class_members (class_id, user_id, joined_via) VALUES ($1, $2, 'admin') RETURNING user_id::text`, class, student)
	}
	course := one(`INSERT INTO app.courses (owner_id, created_by, title, status) VALUES ($1, $1, 'Khoá', 'published') RETURNING id::text`, teacher)
	unit := one(`INSERT INTO app.course_units (course_id, ordinal, title, release_rule, release_on) VALUES ($1, 0, 'Chương 1', 'on_date', '2026-12-16') RETURNING id::text`, course)
	one(`INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, body, status, published_at) VALUES ($1, 0, 'reading', 'Bài', '{"format":"semantic_v1","blocks":[{"type":"paragraph","content":[{"type":"text","text":"Một","marks":[]}]}]}', 'published', '2026-12-01') RETURNING id::text`, unit)
	one(`INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by, assigned_at) VALUES ($1, $2, '2026-12-01', 'self_paced', $3, '2026-12-01') RETURNING class_id::text`, course, class, teacher)
	one(`INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES ($1, 'practice.reminder', false, false) RETURNING event`, silenced)

	scope := db.NewContext(tx)
	app := notificationsapp.New(notificationsrepo.NewPostgres(scope)).
		WithPractice(adapters.Practice{
			Query:   vocabularyapp.New(vocabularyrepo.NewPostgres(scope)).Queries.Reminder,
			Courses: coursesapp.New(coursesrepo.NewPostgres(scope, adapters.LessonFiles{}, adapters.NewLessonAssignments()), nil).Queries.OpenedToday,
		})
	evening := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{evening.Add(-2 * time.Hour), evening, evening.Add(10 * time.Minute), evening.Add(4 * time.Hour), evening.AddDate(0, 0, 1)} {
		for _, user := range []string{reminded, silenced, teacher} {
			if _, err := app.Commands.MaterialiseDue.Handle(ctx, notificationscommand.MaterialiseDue{UserID: user, Now: at}); err != nil {
				t.Fatal(err)
			}
		}
	}
	held := func(user string) string {
		return one(`SELECT coalesce(string_agg(dedupe_key || ' ' || params || ' ' || target, '; ' ORDER BY dedupe_key), '') FROM app.notifications WHERE user_id = $1`, user)
	}
	key := "practice:" + reminded
	if got, want := held(reminded), key+`:2026-12-16 {"count": 1, "unitName": "Chương 1", "unitCount": 1} {"route": "flashcards"}; `+key+`:2026-12-17 {"count": 1} {"route": "flashcards"}`; got != want {
		t.Errorf("the student holds %s, want %s", got, want)
	}
	if got := held(silenced) + held(teacher); got != "" {
		t.Errorf("the student who switched it off and the teacher hold %s", got)
	}
}
