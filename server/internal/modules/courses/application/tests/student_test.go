//go:build integration

package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"quizzivy/internal/core/adapters"
	assignmentsapp "quizzivy/internal/modules/assignments/application"
	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/validation"

	"github.com/jackc/pgx/v5"
)

func (w *world) filled(owner, unit string, kind domain.Kind, title string, fields domain.LessonFields) string {
	w.t.Helper()
	lesson := w.lesson(owner, unit, kind, title)
	fields.Status = ptr(domain.Published)
	must[domain.Lesson](w.t)(w.save(by(owner), lesson, fields))
	return lesson
}

func (w *world) learns(student, lesson string) (domain.StudentLesson, error) {
	return w.app.Queries.StudentLesson.Handle(w.ctx, query.StudentLesson{StudentID: student, ID: lesson})
}

func (w *world) complete(student, lesson string) (command.Completed, error) {
	return w.app.Commands.CompleteLesson.Handle(w.ctx, command.CompleteLesson{StudentID: student, LessonID: lesson})
}

func (w *world) learn(student string) string {
	w.t.Helper()
	var out []string
	for _, course := range must[[]query.CourseAt](w.t)(w.app.Queries.StudentCourses.Handle(w.ctx, query.StudentCourses{StudentID: student})) {
		done, total := course.Counts()
		out = append(out, fmt.Sprintf("%s %d/%d %s@%s", course.Title, done, total, course.Current.Name, course.Class.Name))
	}
	return strings.Join(out, ", ")
}

func TestAStudentLearnsACourseLessonByLesson(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	first := unit.Lessons[0].ID
	w.lesson(w.a, unit.ID, domain.Reading, "Nháp")
	second := w.filled(w.a, unit.ID, domain.Reading, "Bài hai", domain.LessonFields{Body: text("chào")})
	w.unit(w.a, course, "Chương trống")
	later := w.unit(w.a, course, "Chương sau")
	third := w.filled(w.a, later, domain.Flashcards, "Từ", domain.LessonFields{WordListID: ptr(w.wordList(w.a))})
	student, stranger := w.user("student", "Lan"), w.user("student", "Minh")
	class := w.class(w.a, "A1", student)
	must[[]domain.CourseClass](t)(w.add(by(w.a), course, settings(day(12, 18), domain.SelfPaced), class))

	if got := w.learn(student); got != "Khoá học 0/3 Bài@A1" {
		t.Errorf("the student learns %q", got)
	}
	if got := w.learn(stranger); got != "" {
		t.Errorf("someone outside the class learns %q", got)
	}
	open := must[query.CourseOpen](t)(w.app.Queries.StudentCourse.Handle(w.ctx, query.StudentCourse{StudentID: student, ID: course}))
	if len(open.Lessons) != 3 || open.Teacher != "Cô An" || len(open.Released) != len(open.Units) {
		t.Errorf("the course is %+v", open)
	}
	if _, err := w.app.Queries.StudentCourse.Handle(w.ctx, query.StudentCourse{StudentID: stranger, ID: course}); !errors.Is(err, domain.ErrCourseNotFound) {
		t.Errorf("a stranger opens the course: %v", err)
	}

	var locked *domain.LockedError
	if _, err := w.learns(student, second); !errors.As(err, &locked) || locked.CourseID != course || locked.Lesson == nil || locked.Lesson.ID != first {
		t.Errorf("the second lesson opened early: %v", err)
	}
	if _, err := w.complete(student, second); !errors.As(err, &locked) {
		t.Errorf("the second lesson was done early: %v", err)
	}
	for range 2 {
		done := must[command.Completed](t)(w.complete(student, first))
		if done.Done != 1 || done.Total != 3 || done.Next == nil || done.Next.ID != second {
			t.Errorf("after the first lesson: %+v", done)
		}
	}
	lesson := must[domain.StudentLesson](t)(w.learns(student, second))
	if lesson.Done || lesson.Place.LessonNo != 2 || lesson.Place.Of != 2 || lesson.Place.UnitNo != 1 || lesson.Place.Next == nil || lesson.Place.Next.ID != third {
		t.Errorf("the second lesson is %+v", lesson.Place)
	}
	if back := must[domain.StudentLesson](t)(w.learns(student, first)); !back.Done {
		t.Error("the first lesson reads as not done")
	}
	must[command.Completed](t)(w.complete(student, second))
	var refused *validation.Error
	if _, err := w.complete(student, third); !errors.As(err, &refused) {
		t.Errorf("a word list was ticked off: %v", err)
	}

	for name, id := range map[string]string{"someone else's": first, "missing": w.user("student", "x")} {
		if _, err := w.learns(stranger, id); !errors.Is(err, domain.ErrLessonNotFound) {
			t.Errorf("a %s lesson: %v", name, err)
		}
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, class)
	if _, err := w.learns(student, first); !errors.Is(err, domain.ErrLessonNotFound) || w.learn(student) != "" {
		t.Errorf("an archived class still learns: %v, %q", err, w.learn(student))
	}
}

func TestATestLessonShowsTheStudentsOwnSitting(t *testing.T) {
	w := newWorld(t)
	store := assignmentsrepo.NewPostgres(db.NewContext(w.q.(pgx.Tx)))
	w.app.WithSittings(adapters.Sittings{Query: assignmentsapp.New(store).Queries.StudentDetail})
	yesterday := w.onTheClock()
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	lesson, student, other := w.testLesson(w.a, unit.ID), w.user("student", "Lan"), w.user("student", "Minh")
	must[[]domain.CourseClass](t)(w.add(by(w.a), course, settings(yesterday, domain.SelfPaced), w.class(w.a, "A1", student, other)))
	for _, who := range []string{student, other} {
		w.finish(unit.Lessons[0].ID, who)
	}
	status := func(who string) domain.SittingStatus {
		t.Helper()
		read := must[domain.StudentLesson](t)(w.learns(who, lesson))
		if read.Sitting == nil || read.Sitting.AssignmentID == "" {
			t.Fatalf("no sitting on the lesson: %+v", read)
		}
		return read.Sitting.Status
	}
	if got := status(student); got != domain.SittingNotStarted {
		t.Errorf("before starting: %s", got)
	}
	attempt := must[string](t)(w.start(lesson, student))
	if got := status(student); got != domain.SittingInProgress {
		t.Errorf("while writing: %s", got)
	}
	w.exec(`UPDATE app.attempts SET status = 'submitted', submitted_at = $2, deadline_at = greatest(deadline_at, $2) WHERE id = $1`, attempt, w.now)
	if got := status(student); got != domain.SittingSubmitted && got != domain.SittingGraded {
		t.Errorf("once handed in: %s", got)
	}
	page := must[query.CoursePage](t)(w.app.Queries.Courses.Handle(w.ctx, query.Courses{Filter: domain.CourseFilter{UserID: w.a, Figures: true}}))
	if len(page.Items) != 1 || page.Items[0].Completion == nil || *page.Items[0].Completion != 75 {
		t.Errorf("the course's card counts %+v, want three lessons of four done", page.Items)
	}
	if got := status(other); got != domain.SittingNotStarted {
		t.Errorf("the other student reads %s", got)
	}
	var refused *validation.Error
	if _, err := w.complete(other, lesson); !errors.As(err, &refused) {
		t.Errorf("a test was ticked off: %v", err)
	}
}

func TestAStudentReachesOnlyTheFilesAndListsOfOpenLessons(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 1)
	unit := w.read(by(w.a), course).Units[0]
	image, audio, spoken, loose := w.file(w.a, "image", "image/png"), w.file(w.a, "audio", "audio/mpeg"), w.file(w.a, "audio", "audio/mpeg"), w.file(w.a, "image", "image/png")
	must[domain.Lesson](t)(w.save(by(w.a), unit.Lessons[0].ID, domain.LessonFields{Body: showing(image)}))
	listening := w.filled(w.a, unit.ID, domain.Listening, "Nghe", domain.LessonFields{MediaID: ptr(audio)})
	list := w.wordList(w.a)
	w.exec(`UPDATE app.words SET audio_asset_id = $2, audio_asset_kind = 'audio' WHERE list_id = $1 AND ordinal = 0`, list, spoken)
	cards := w.filled(w.a, unit.ID, domain.Flashcards, "Từ", domain.LessonFields{WordListID: &list})
	student, stranger := w.user("student", "Lan"), w.user("student", "Minh")
	must[[]domain.CourseClass](t)(w.add(by(w.a), course, settings(day(12, 18), domain.SelfPaced), w.class(w.a, "A1", student)))

	reached := func(who string) (out []bool) {
		for _, asset := range []string{image, audio, spoken, loose} {
			out = append(out, must[bool](t)(w.app.Queries.AssetReach.Handle(w.ctx, query.AssetReach{StudentID: who, AssetID: asset})))
		}
		return out
	}
	listOf := func(lesson string) error {
		_, err := w.app.Queries.LessonList.Handle(w.ctx, query.LessonList{StudentID: student, LessonID: lesson})
		return err
	}
	if got := fmt.Sprint(reached(student)); got != "[true false false false]" {
		t.Errorf("at the first lesson the student reaches %s", got)
	}
	var locked *domain.LockedError
	if err := listOf(cards); !errors.As(err, &locked) {
		t.Errorf("the list of a locked lesson: %v", err)
	}
	must[command.Completed](t)(w.complete(student, unit.Lessons[0].ID))
	must[command.Completed](t)(w.complete(student, listening))
	if got := fmt.Sprint(reached(student)); got != "[true true true false]" {
		t.Errorf("at the last lesson the student reaches %s", got)
	}
	if got := fmt.Sprint(reached(stranger)); got != "[false false false false]" {
		t.Errorf("a stranger reaches %s", got)
	}
	if got := must[string](t)(w.app.Queries.LessonList.Handle(w.ctx, query.LessonList{StudentID: student, LessonID: cards})); got != list {
		t.Errorf("the lesson practises %q, want %q", got, list)
	}
	if err := listOf(listening); !errors.Is(err, domain.ErrLessonNotFound) {
		t.Errorf("the list of a recording: %v", err)
	}
}
