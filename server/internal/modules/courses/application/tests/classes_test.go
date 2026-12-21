//go:build integration

package application_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
)

func day(month time.Month, n int) *domain.Date { return &domain.Date{Year: 2026, Month: month, Day: n} }

func settings(start *domain.Date, pace domain.Pace) domain.ClassSettings {
	return domain.ClassSettings{StartsOn: start, Pace: &pace}
}

func (w *world) published(owner string, units int) string {
	w.t.Helper()
	course := w.course(owner, "Khoá học")
	for range units {
		unit := w.unit(owner, course, "Chương")
		lesson := w.lesson(owner, unit, domain.Reading, "Bài")
		if _, err := w.save(by(owner), lesson, domain.LessonFields{Body: text("Một hai ba")}); err != nil {
			w.t.Fatal(err)
		}
	}
	if _, err := w.app.Commands.PublishCourse.Handle(w.ctx, command.PublishCourse{By: by(owner), ID: course, WithDrafts: true}); err != nil {
		w.t.Fatal(err)
	}
	return course
}

func (w *world) add(who actor.Actor, course string, with domain.ClassSettings, classes ...string) ([]domain.CourseClass, error) {
	return w.app.Commands.AddClasses.Handle(w.ctx, command.AddClasses{By: who, CourseID: course, ClassIDs: classes, Settings: with})
}

func (w *world) change(who actor.Actor, course, class string, with domain.ClassSettings) (domain.CourseClass, error) {
	return w.app.Commands.UpdateClass.Handle(w.ctx, command.UpdateClass{By: who, CourseID: course, ClassID: class, Settings: with})
}

func (w *world) started(course, class string) (started int) {
	w.t.Helper()
	if err := w.q.QueryRow(w.ctx, `SELECT started_units FROM app.course_classes WHERE course_id = $1 AND class_id = $2`, course, class).Scan(&started); err != nil {
		w.t.Fatal(err)
	}
	return started
}

func classActions(lines []string) (found []string) {
	for _, line := range lines {
		if strings.HasPrefix(line, "course.class_") {
			found = append(found, line)
		}
	}
	return found
}

func TestEachClassTakesACourseWithItsOwnStartAndPace(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 4)
	first, other := w.class(w.a, "B1 tối"), w.class(w.a, "A2 sáng")

	if _, err := w.add(by(w.a), course, settings(day(12, 1), domain.UnitPerWeek), first); err != nil {
		t.Fatal(err)
	}
	both, err := w.add(by(w.a), course, settings(day(12, 20), domain.SelfPaced), first, other)
	if err != nil || len(both) != 2 {
		t.Fatalf("giving it to both: %+v, %v", both, err)
	}
	if both[0].Class.Name != "A2 sáng" || both[0].StartsOn != *day(12, 20) || both[0].Pace != domain.SelfPaced {
		t.Errorf("the new class has %+v", both[0])
	}
	if both[1].StartsOn != *day(12, 1) || both[1].Pace != domain.UnitPerWeek {
		t.Errorf("the class that had it now has %+v", both[1])
	}

	changed, err := w.change(by(w.a), course, other, domain.ClassSettings{Pace: ptr(domain.UnitPerWeek)})
	if err != nil || changed.StartsOn != *day(12, 20) || changed.Pace != domain.UnitPerWeek {
		t.Errorf("changing the pace alone: %+v, %v", changed, err)
	}
	if _, err := w.change(by(w.a), course, other, settings(day(12, 20), domain.UnitPerWeek)); err != nil {
		t.Errorf("changing nothing: %v", err)
	}
	if _, err := w.app.Commands.RemoveClass.Handle(w.ctx, command.RemoveClass{By: by(w.a), CourseID: course, ClassID: other}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.app.Commands.RemoveClass.Handle(w.ctx, command.RemoveClass{By: by(w.a), CourseID: course, ClassID: other}); !errors.Is(err, domain.ErrClassNotFound) {
		t.Errorf("taking it away twice: %v", err)
	}
	if got := w.started(course, first); got != 0 {
		t.Errorf("the first class was written to: %d units started", got)
	}

	lines := classActions(w.audits(w.a))
	if len(lines) != 4 {
		t.Fatalf("audited %q, want two additions, one change and one removal", lines)
	}
	if !strings.HasPrefix(lines[2], "course.class_updated") || strings.Contains(lines[2], "startsOn") || !strings.Contains(lines[2], `"unit_per_week"`) {
		t.Errorf("the change reads %s", lines[2])
	}
}

func TestALaterStartOrASlowerPaceClosesNoUnitAClassHadStarted(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 4)
	class := w.class(w.a, "Lớp")
	if _, err := w.add(by(w.a), course, settings(day(12, 4), domain.UnitPerWeek), class); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		what string
		with domain.ClassSettings
		want int
	}{
		{"the third week, moved later", domain.ClassSettings{StartsOn: day(12, 30)}, 3},
		{"changed again before the new start", domain.ClassSettings{Pace: ptr(domain.SelfPaced)}, 3},
		{"moved back, not yet open at that pace", domain.ClassSettings{StartsOn: day(12, 18)}, 3},
		{"slowed down once everything had opened", domain.ClassSettings{Pace: ptr(domain.UnitPerWeek)}, 4},
	} {
		if _, err := w.change(by(w.a), course, class, step.with); err != nil {
			t.Fatal(err)
		}
		if got := w.started(course, class); got != step.want {
			t.Errorf("%s: %d units started, want %d", step.what, got, step.want)
		}
	}
}

func TestACourseIsGivenOnlyWhenPublishedAndOnlyToOnesOwnLivingClasses(t *testing.T) {
	w := newWorld(t)
	course, draft := w.published(w.a, 1), w.course(w.a, "Nháp")
	mine, archived, theirs := w.class(w.a, "Của tôi"), w.class(w.a, "Cũ"), w.class(w.b, "Của thầy Bình")
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, archived)
	with := settings(day(12, 18), domain.SelfPaced)

	for _, c := range []struct {
		what    string
		who     actor.Actor
		course  string
		classes []string
		want    error
	}{
		{"a draft", by(w.a), draft, []string{mine}, domain.ErrCourseNotPublished},
		{"an archived class beside a living one", by(w.a), course, []string{mine, archived}, domain.ErrClassArchived},
		{"another teacher's class beside one's own", by(w.a), course, []string{mine, theirs}, domain.ErrClassNotFound},
		{"another teacher's class, for an Admin", admin(w.b), course, []string{mine}, domain.ErrClassNotFound},
		{"another teacher's course", by(w.b), course, []string{theirs}, domain.ErrCourseNotFound},
	} {
		if _, err := w.add(c.who, c.course, with, c.classes...); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.what, err, c.want)
		}
	}
	var held int
	if err := w.q.QueryRow(w.ctx, `SELECT count(*) FROM app.course_classes WHERE course_id = ANY($1::uuid[])`, []string{course, draft}).Scan(&held); err != nil || held != 0 {
		t.Errorf("refusals left %d classes, %v", held, err)
	}

	if _, err := w.add(admin(w.b), course, with, theirs); err != nil {
		t.Errorf("an Admin giving it to a class of their own: %v", err)
	}
	if _, err := w.change(by(w.a), course, theirs, with); !errors.Is(err, domain.ErrClassNotFound) {
		t.Errorf("the owner changing another teacher's class: %v", err)
	}
	if _, err := w.app.Commands.RemoveClass.Handle(w.ctx, command.RemoveClass{By: by(w.b), CourseID: course, ClassID: theirs}); err != nil {
		t.Errorf("taking it from one's own class without reading the course: %v", err)
	}
}
