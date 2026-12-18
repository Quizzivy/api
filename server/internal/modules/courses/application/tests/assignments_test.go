//go:build integration

package application_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

func (w *world) testLesson(owner, unit string) string {
	w.t.Helper()
	lesson := w.lesson(owner, unit, domain.Test, "Kiểm tra")
	if _, err := w.save(by(owner), lesson, domain.LessonFields{TestID: ptr(w.test(owner, true)), Status: ptr(domain.Published)}); err != nil {
		w.t.Fatal(err)
	}
	return lesson
}

func (w *world) delivered(lesson string) string {
	w.t.Helper()
	rows, err := w.q.Query(w.ctx, `SELECT p.full_name || ' ' || CASE WHEN a.closed_at IS NULL THEN 'open' ELSE 'closed' END || ' ' ||
		       coalesce((SELECT string_agg(c.name, '+' ORDER BY c.name) FROM app.assignment_classes ac JOIN app.classes c ON c.id = ac.class_id WHERE ac.assignment_id = a.id), '-')
		  FROM app.assignments a JOIN app.users p ON p.id = a.created_by WHERE a.course_lesson_id = $1 ORDER BY 1`, lesson)
	if err != nil {
		w.t.Fatal(err)
	}
	return strings.Join(must[[]string](w.t)(pgx.CollectRows(rows, pgx.RowTo[string])), ", ")
}

func (w *world) remove(teacher, course, class string) {
	w.t.Helper()
	if _, err := w.app.Commands.RemoveClass.Handle(w.ctx, command.RemoveClass{By: by(teacher), CourseID: course, ClassID: class}); err != nil {
		w.t.Fatal(err)
	}
}

func TestATestLessonIsOneAssignmentForEachTeachersClasses(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0].ID
	lesson := w.testLesson(w.a, unit)
	one, two, theirs := w.class(w.a, "A1"), w.class(w.a, "A2"), w.class(w.b, "B1")
	with := settings(day(12, 18), domain.SelfPaced)
	expect := func(when, want string) {
		t.Helper()
		if got := w.delivered(lesson); got != want {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	give := func(who string, classes ...string) {
		t.Helper()
		if _, err := w.add(admin(who), course, with, classes...); err != nil {
			t.Fatal(err)
		}
	}

	expect("before any class has the course", "")
	give(w.a, one)
	expect("one class", "Cô An open A1")
	give(w.a, two)
	give(w.b, theirs)
	expect("two teachers", "Cô An open A1+A2, Thầy Bình open B1")
	w.remove(w.a, course, one)
	expect("one class taken away", "Cô An open A2, Thầy Bình open B1")
	w.remove(w.a, course, two)
	expect("a teacher's last class taken away", "Cô An closed -, Thầy Bình open B1")
	w.now = w.now.Add(48 * time.Hour)
	give(w.a, two)
	expect("given again", "Cô An open A2, Thầy Bình open B1")

	before := len(w.audits(w.a))
	if _, err := w.app.Commands.PublishCourse.Handle(w.ctx, command.PublishCourse{By: by(w.a), ID: course}); err != nil {
		t.Fatal(err)
	}
	give(w.a, two)
	if after := len(w.audits(w.a)); after != before {
		t.Errorf("a sync with nothing to do wrote %d audit rows", after-before)
	}

	later := w.testLesson(w.a, unit)
	if got, want := w.delivered(later), "Cô An open A2, Thầy Bình open B1"; got != want {
		t.Errorf("a test published later: %q, want %q", got, want)
	}
}

func TestAnAssignmentOfACourseStartsFromItsTeachersDefaults(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	lesson := w.testLesson(w.a, w.read(by(w.a), course).Units[0].ID)
	w.exec(`UPDATE app.users SET preferences = '{"assignmentDefaults":{"mode":"flexible","durationMinutes":20,"shuffleQuestions":true,"showScore":false}}' WHERE id = $1`, w.b)
	for teacher, name := range map[string]string{w.a: "A", w.b: "B"} {
		if _, err := w.add(admin(teacher), course, settings(day(12, 18), domain.SelfPaced), w.class(teacher, name)); err != nil {
			t.Fatal(err)
		}
	}
	for teacher, want := range map[string]string{w.a: "strict 45 false true 365 1", w.b: "flexible 20 true false 365 1"} {
		var mode string
		var minutes, days, version int
		var shuffled, score bool
		if err := w.q.QueryRow(w.ctx, `SELECT a.mode::text, a.duration_minutes, a.shuffle_questions, a.review_show_score, extract(day FROM a.closes_at - a.opens_at)::int, v.version
			  FROM app.assignments a JOIN app.test_versions v ON v.id = a.test_version_id WHERE a.course_lesson_id = $1 AND a.created_by = $2`, lesson, teacher).
			Scan(&mode, &minutes, &shuffled, &score, &days, &version); err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(mode, " ", minutes, " ", shuffled, " ", score, " ", days, " ", version); got != want {
			t.Errorf("the assignment is %q, want %q", got, want)
		}
	}
}

func TestWhatDeliveredADeletedLessonStaysClosedAndOnItsOwn(t *testing.T) {
	for what, drop := range map[string]func(w *world, unit, lesson string) error{
		"the lesson": func(w *world, _, lesson string) error {
			_, err := w.app.Commands.DeleteLesson.Handle(w.ctx, command.DeleteLesson{By: by(w.a), ID: lesson})
			return err
		},
		"its unit": func(w *world, unit, _ string) error {
			_, err := w.app.Commands.DeleteUnit.Handle(w.ctx, command.DeleteUnit{By: by(w.a), ID: unit})
			return err
		},
		"its test": func(w *world, _, lesson string) error {
			_, err := w.save(by(w.a), lesson, domain.LessonFields{TestID: ptr(w.test(w.a, true))})
			return err
		},
	} {
		w := newWorld(t)
		course := w.published(w.a, 1)
		unit := w.read(by(w.a), course).Units[0].ID
		lesson, class := w.testLesson(w.a, unit), w.class(w.a, "A1")
		if _, err := w.add(by(w.a), course, settings(day(12, 18), domain.SelfPaced), class); err != nil {
			t.Fatal(err)
		}
		old := w.id(`SELECT id::text FROM app.assignments WHERE course_lesson_id = $1`, lesson)
		if err := drop(w, unit, lesson); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		var closed, linked, targeted bool
		if err := w.q.QueryRow(w.ctx, `SELECT closed_at IS NOT NULL, course_lesson_id IS NOT NULL, EXISTS (SELECT 1 FROM app.assignment_classes WHERE assignment_id = id)
			  FROM app.assignments WHERE id = $1`, old).Scan(&closed, &linked, &targeted); err != nil {
			t.Fatal(err)
		}
		if !closed || linked || !targeted {
			t.Errorf("%s changed or went: closed %v, still linked %v, keeps its class %v", what, closed, linked, targeted)
		}
		if got := w.delivered(lesson); what == "its test" && got != "Cô An open A1" {
			t.Errorf("the new test is delivered as %q", got)
		}
	}
}

func TestAClassGivenToAnotherTeacherKeepsItsAssignment(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0].ID
	lesson, class := w.testLesson(w.a, unit), w.class(w.a, "A1")
	if _, err := w.add(by(w.a), course, settings(day(12, 18), domain.SelfPaced), class); err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE app.classes SET teacher_id = $2 WHERE id = $1`, class, w.b)
	later := w.testLesson(w.a, unit)
	if got := w.delivered(lesson); got != "Cô An open A1" {
		t.Errorf("the lesson the class already had is delivered as %q", got)
	}
	if got := w.delivered(later); got != "Thầy Bình open A1" {
		t.Errorf("the lesson published afterwards is delivered as %q", got)
	}
	w.remove(w.b, course, class)
	if got := w.delivered(lesson) + ", " + w.delivered(later); got != "Cô An closed -, Thầy Bình closed -" {
		t.Errorf("once the class leaves they are %q", got)
	}
}

func TestATransferLeavesALessonBothTeachersDeliver(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0].ID
	both := w.testLesson(w.a, unit)
	for teacher, name := range map[string]string{w.a: "A1", w.b: "B1"} {
		if _, err := w.add(admin(teacher), course, settings(day(12, 18), domain.SelfPaced), w.class(teacher, name)); err != nil {
			t.Fatal(err)
		}
	}
	moved, err := assignmentsrepo.NewPostgres(db.NewContext(w.q.(pgx.Tx))).TransferOwnership(w.ctx, w.a, w.b)
	if err != nil || moved != 0 {
		t.Fatalf("the transfer moved %d assignments: %v", moved, err)
	}
	if got := w.delivered(both); got != "Cô An open A1, Thầy Bình open B1" {
		t.Errorf("after the transfer the lesson is delivered as %q", got)
	}
	w.exec(`DELETE FROM app.assignments WHERE course_lesson_id = $1 AND created_by = $2`, both, w.b)
	if moved, err = assignmentsrepo.NewPostgres(db.NewContext(w.q.(pgx.Tx))).TransferOwnership(w.ctx, w.a, w.b); err != nil || moved != 1 {
		t.Errorf("with nothing in its way the transfer moved %d assignments: %v", moved, err)
	}
}

func TestADeletedCourseClosesWhatAnArchivedClassStillHad(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	lesson, class := w.testLesson(w.a, w.read(by(w.a), course).Units[0].ID), w.class(w.a, "A1")
	if _, err := w.add(by(w.a), course, settings(day(12, 18), domain.SelfPaced), class); err != nil {
		t.Fatal(err)
	}
	assignment := w.id(`SELECT id::text FROM app.assignments WHERE course_lesson_id = $1`, lesson)
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, class)
	if _, err := w.app.Commands.DeleteCourse.Handle(w.ctx, command.DeleteCourse{By: by(w.a), ID: course}); err != nil {
		t.Fatal(err)
	}
	if left := w.id(`SELECT (closed_at IS NOT NULL)::text || ' ' || coalesce(course_lesson_id::text, 'detached') FROM app.assignments WHERE id = $1`, assignment); left != "true detached" {
		t.Errorf("the assignment is closed and detached: %q", left)
	}
}

// Two teachers give the course to their classes at once, over and over: each
// ends with one assignment for exactly the classes that have the course.
func TestTwoTeachersGiveACourseAtOnce(t *testing.T) {
	pool := connect(t)
	w := worldOn(t, pool, db.NewContext(pool))
	t.Cleanup(func() {
		for _, sql := range []string{
			`DELETE FROM app.assignments WHERE created_by = ANY($1::uuid[])`, `DELETE FROM app.audit_log WHERE actor_user_id = ANY($1::uuid[])`,
			`DELETE FROM app.classes WHERE teacher_id = ANY($1::uuid[])`, `DELETE FROM app.courses WHERE owner_id = ANY($1::uuid[])`,
			`DELETE FROM app.test_versions WHERE published_by = ANY($1::uuid[])`,
			`DELETE FROM app.tests WHERE owner_id = ANY($1::uuid[])`, `DELETE FROM app.users WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := pool.Exec(context.Background(), sql, []string{w.a, w.b}); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})
	course := w.published(w.a, 1)
	lesson := w.testLesson(w.a, w.read(by(w.a), course).Units[0].ID)
	classes := map[string]string{}
	for i := range 4 {
		classes[w.class(w.a, fmt.Sprint("A", i))] = w.a
		classes[w.class(w.b, fmt.Sprint("B", i))] = w.b
	}
	given := make(chan error, len(classes))
	for class, teacher := range classes {
		go func() {
			_, err := w.add(admin(teacher), course, settings(day(12, 18), domain.SelfPaced), class)
			given <- err
		}()
	}
	for range classes {
		if err := <-given; err != nil {
			t.Error(err)
		}
	}
	if got, want := w.delivered(lesson), "Cô An open A0+A1+A2+A3, Thầy Bình open B0+B1+B2+B3"; got != want {
		t.Errorf("delivered as %q, want %q", got, want)
	}
}

// A teacher may close a lesson's assignment, and its classes may have handed
// papers in. Neither stops the course from being given and taken away.
func TestAnAssignmentClosedByHandStaysClosedAsClassesComeAndGo(t *testing.T) {
	w := newWorld(t)
	yesterday := w.onTheClock()
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	lesson, student := w.testLesson(w.a, unit.ID), w.user("student", "Lan")
	one, two := w.class(w.a, "A1", student), w.class(w.a, "A2")
	give := func(class string) {
		t.Helper()
		if _, err := w.add(by(w.a), course, settings(yesterday, domain.SelfPaced), class); err != nil {
			t.Fatal(err)
		}
	}
	give(one)
	for _, before := range unit.Lessons {
		w.finish(before.ID, student)
	}
	attempt := must[string](t)(w.start(lesson, student))
	w.exec(`UPDATE app.attempts SET status = 'submitted', submitted_at = $2 WHERE id = $1`, attempt, w.now)
	w.exec(`UPDATE app.assignments SET closed_at = $2 WHERE course_lesson_id = $1`, lesson, w.now)
	for _, step := range []struct {
		do   func()
		want string
	}{
		{func() { give(two) }, "Cô An closed A1+A2"},
		{func() { w.remove(w.a, course, two) }, "Cô An closed A1"},
	} {
		step.do()
		if got := w.delivered(lesson); got != step.want {
			t.Errorf("delivered as %q, want %q", got, step.want)
		}
	}
}
