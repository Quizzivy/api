//go:build integration

package application_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/core/adapters"
	attemptsapp "quizzivy/internal/modules/attempts/application"
	attemptscommand "quizzivy/internal/modules/attempts/application/command"
	attemptsdomain "quizzivy/internal/modules/attempts/domain"
	attemptsrepo "quizzivy/internal/modules/attempts/repositories"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

// onTheClock moves the world to the present, which the attempts module reads for
// itself, and answers yesterday.
func (w *world) onTheClock() *domain.Date {
	w.now = time.Now().UTC().Truncate(time.Second)
	return ptr(domain.DateOf(w.now.AddDate(0, 0, -1)))
}

func (w *world) start(lesson, student string) (string, error) {
	w.t.Helper()
	store := attemptsrepo.NewPostgres(db.NewContext(w.q.(pgx.Tx)), adapters.AttemptStartGuard{})
	attempts := attemptsapp.New(nil, nil, store).WithLessons(w.app.Queries.LessonOpenFor)
	session, err := attempts.Commands.StartOrResume.Handle(w.ctx, attemptscommand.StartOrResume{
		AssignmentID: w.id(`SELECT id::text FROM app.assignments WHERE course_lesson_id = $1`, lesson), StudentID: student,
	})
	return session.Attempt.ID, err
}

func (w *world) finish(lesson, student string) {
	w.exec(`INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at) VALUES ($1, $2, $3)`, lesson, student, w.now)
}

func (w *world) open(lesson, student string) bool {
	w.t.Helper()
	return must[bool](w.t)(w.app.Queries.LessonOpenFor.Handle(w.ctx, query.LessonOpenFor{StudentID: student, LessonID: lesson}))
}

func TestALockedTestLessonStartsNoAttemptAndStopsNone(t *testing.T) {
	w := newWorld(t)
	yesterday := w.onTheClock()
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	lesson, student := w.testLesson(w.a, unit.ID), w.user("student", "Lan")
	if _, err := w.add(by(w.a), course, settings(yesterday, domain.SelfPaced), w.class(w.a, "A1", student)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.start(lesson, student); !errors.Is(err, attemptsdomain.ErrLessonLocked) {
		t.Fatalf("starting before the lesson ahead is done: %v", err)
	}
	for _, before := range unit.Lessons {
		w.finish(before.ID, student)
	}
	attempt, err := w.start(lesson, student)
	if err != nil {
		t.Fatalf("starting an open lesson: %v", err)
	}

	w.exec(`UPDATE app.course_classes SET starts_on = current_date + 10 WHERE course_id = $1`, course)
	if w.open(lesson, student) {
		t.Fatal("the lesson is still open")
	}
	if again, err := w.start(lesson, student); err != nil || again != attempt {
		t.Errorf("resuming in a locked lesson: %q, %v, want attempt %q", again, err, attempt)
	}
}

func TestALessonOpensWithTheStudentsClassThatStartsFirst(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	lesson := w.read(by(w.a), course).Units[0].Lessons[0].ID
	student, stranger := w.user("student", "Lan"), w.user("student", "Minh")
	late, early := w.class(w.a, "Muộn", student), w.class(w.a, "Sớm", student)
	for class, start := range map[string]*domain.Date{late: day(12, 30), early: day(12, 18)} {
		if _, err := w.add(by(w.a), course, settings(start, domain.SelfPaced), class); err != nil {
			t.Fatal(err)
		}
	}
	if !w.open(lesson, student) || w.open(lesson, stranger) {
		t.Errorf("open to the student %v, to someone in neither class %v", w.open(lesson, student), w.open(lesson, stranger))
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, early)
	if w.open(lesson, student) {
		t.Error("an archived class opens the lesson")
	}
	w.exec(`UPDATE app.users SET time_zone = 'Pacific/Auckland' WHERE id = $1`, student)
	w.now = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	if !w.open(lesson, student) {
		t.Error("the class's first day has come where the student is, and the lesson is locked")
	}
}

func TestANewTestKeepsTheLessonDoneForWhoHandedTheOldOneIn(t *testing.T) {
	w := newWorld(t)
	yesterday := w.onTheClock()
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	lesson := w.testLesson(w.a, unit.ID)
	after := w.lesson(w.a, unit.ID, domain.Reading, "Sau bài kiểm tra")
	if _, err := w.save(by(w.a), after, domain.LessonFields{Body: text("chào"), Status: ptr(domain.Published)}); err != nil {
		t.Fatal(err)
	}
	done, waiting := w.user("student", "Lan"), w.user("student", "Minh")
	if _, err := w.add(by(w.a), course, settings(yesterday, domain.SelfPaced), w.class(w.a, "A1", done, waiting)); err != nil {
		t.Fatal(err)
	}
	for _, student := range []string{done, waiting} {
		for _, before := range unit.Lessons {
			w.finish(before.ID, student)
		}
	}
	attempt := must[string](t)(w.start(lesson, done))
	w.exec(`UPDATE app.attempts SET status = 'submitted', submitted_at = $2, deadline_at = greatest(deadline_at, $2) WHERE id = $1`, attempt, w.now)
	if !w.open(after, done) || w.open(after, waiting) {
		t.Fatalf("after the old test the next lesson is open %v, %v", w.open(after, done), w.open(after, waiting))
	}

	if _, err := w.save(by(w.a), lesson, domain.LessonFields{TestID: ptr(w.test(w.a, true))}); err != nil {
		t.Fatal(err)
	}
	if !w.open(after, done) || w.open(after, waiting) {
		t.Errorf("after the test changed the next lesson is open %v, %v", w.open(after, done), w.open(after, waiting))
	}
}

func TestWindowsAreExtendedWhileAClassHasTheCourse(t *testing.T) {
	w := newWorld(t)
	closing := map[string]time.Duration{"29 days": 29 * 24 * time.Hour, "31 days": 31 * 24 * time.Hour, "taken away": 29 * 24 * time.Hour, "closed by hand": 29 * 24 * time.Hour}
	ids := map[string]string{}
	for name, left := range closing {
		course, class := w.published(w.a, 1), w.class(w.a, name)
		lesson := w.testLesson(w.a, w.read(by(w.a), course).Units[0].ID)
		if _, err := w.add(by(w.a), course, settings(day(12, 1), domain.SelfPaced), class); err != nil {
			t.Fatal(err)
		}
		ids[name] = w.id(`UPDATE app.assignments SET opens_at = $2::timestamptz - interval '330 days', closes_at = $3 WHERE course_lesson_id = $1 RETURNING id::text`, lesson, w.now, w.now.Add(left))
		switch name {
		case "taken away":
			w.exec(`DELETE FROM app.course_classes WHERE course_id = $1`, course)
		case "closed by hand":
			w.exec(`UPDATE app.assignments SET closed_at = $2 WHERE id = $1`, ids[name], w.now)
		}
	}
	extend := func() command.Extended {
		t.Helper()
		return must[command.Extended](t)(w.app.Commands.ExtendCourseWindows.Handle(w.ctx, command.ExtendCourseWindows{Now: w.now}))
	}
	if next := must[*time.Time](t)(w.app.Queries.NextExtension.Handle(w.ctx, query.NextExtension{Now: w.now})); next == nil || next.After(w.now) {
		t.Errorf("with a window ending, the next run is due %v", next)
	}
	if first, second := extend(), extend(); first.Assignments != 1 || second.Assignments != 0 {
		t.Errorf("two runs extended %d and %d windows, want 1 and 0", first.Assignments, second.Assignments)
	}
	for name, left := range closing {
		want := left
		if name == "29 days" {
			want += 365 * 24 * time.Hour
		}
		var closes time.Time
		if err := w.q.QueryRow(w.ctx, `SELECT closes_at FROM app.assignments WHERE id = $1`, ids[name]).Scan(&closes); err != nil {
			t.Fatal(err)
		}
		if !closes.Equal(w.now.Add(want)) {
			t.Errorf("%s: closes %s, want %s", name, closes, w.now.Add(want))
		}
	}
	if by := w.id(`SELECT coalesce(actor_user_id::text, 'System') || ' ' || count(*) OVER () FROM app.audit_log WHERE action = 'assignment.extended' AND entity_id = $1`, ids["29 days"]); by != "System 1" {
		t.Errorf("the extension is recorded as %s", by)
	}
	next := must[*time.Time](t)(w.app.Queries.NextExtension.Handle(w.ctx, query.NextExtension{Now: w.now}))
	if next == nil || !next.Equal(w.now.Add(24*time.Hour+time.Second)) {
		t.Errorf("the next run is due %v, want a day from now", next)
	}
	w.now = next.Add(0)
	if third := extend(); third.Assignments != 1 {
		t.Errorf("at its due time the run extended %d windows, want 1", third.Assignments)
	}
}
