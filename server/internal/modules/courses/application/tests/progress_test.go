//go:build integration

package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
)

func (w *world) students(teacher, course, class string, ask query.CourseStudents) query.StudentPage {
	w.t.Helper()
	ask.Scope, ask.CourseID, ask.ClassID = by(teacher).Scope, course, class
	return must[query.StudentPage](w.t)(w.app.Queries.CourseStudents.Handle(w.ctx, ask))
}

func standings(page query.StudentPage) string {
	var out []string
	for _, one := range page.Items {
		out = append(out, fmt.Sprintf("%s %d/%d %s", one.Student.Name, one.Done, one.Total, one.Reason))
	}
	return strings.Join(out, ", ")
}

func TestATeacherFollowsTheirOwnClassesThroughACourse(t *testing.T) {
	w := newWorld(t)
	course := w.published(w.a, 2)
	units := w.read(by(w.a), course).Units
	lan, minh, anh := w.user("student", "Lan"), w.user("student", "Minh"), w.user("student", "Anh")
	early, late := w.class(w.a, "Sớm", lan, minh, anh), w.class(w.a, "Muộn", lan)
	gone, theirs := w.class(w.a, "Cũ", minh), w.class(w.b, "Của B", w.user("student", "Học viên của B"))
	w.exec(`UPDATE app.class_members SET joined_at = '2026-11-01'`)
	for _, class := range []string{early, late, gone, theirs} {
		w.give(course, class)
	}
	w.exec(`UPDATE app.course_classes SET assigned_at = '2026-12-01', starts_on = CASE WHEN class_id = $1 THEN '2026-12-30'::date ELSE starts_on END`, late)
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, gone)
	w.finish(units[0].Lessons[0].ID, lan)
	for _, unit := range units {
		w.finish(unit.Lessons[0].ID, anh)
	}

	classes := must[[]domain.ClassProgress](t)(w.app.Queries.CourseClasses.Handle(w.ctx, query.CourseClasses{Scope: by(w.a).Scope, CourseID: course}))
	var lines []string
	for _, class := range classes {
		lines = append(lines, fmt.Sprintf("%s %d %d%% %d %v", class.Class.Name, class.Students, *class.Completion, class.NeedAttention, class.Archived))
	}
	if got := strings.Join(lines, ", "); got != "Muộn 1 50% 0 false, Sớm 3 50% 1 false, Cũ 1 0% 0 true" {
		t.Errorf("the classes are %s", got)
	}

	all := must[domain.CourseProgress](t)(w.app.Queries.Progress.Handle(w.ctx, query.Progress{Scope: by(w.a).Scope, CourseID: course}))
	if all.Students != 3 || *all.Completion != 50 || all.NeedAttention != 1 || !all.LastDoneAt.Equal(w.now) || all.MostAt == nil || all.MostAt.No != 1 {
		t.Errorf("together they are %+v", all)
	}
	one := must[domain.CourseProgress](t)(w.app.Queries.Progress.Handle(w.ctx, query.Progress{Scope: by(w.a).Scope, CourseID: course, ClassID: late}))
	if one.Students != 1 || *one.Completion != 50 || one.NeedAttention != 0 {
		t.Errorf("one class is %+v", one)
	}

	if got := standings(w.students(w.a, course, early, query.CourseStudents{})); got != "Minh 0/2 not_started, Anh 2/2 , Lan 1/2 " {
		t.Errorf("the students are %s", got)
	}
	if page := w.students(w.a, course, early, query.CourseStudents{Attention: ptr(false), Page: 2, Limit: 1}); standings(page) != "Lan 1/2 " || page.Page.Total != 2 {
		t.Errorf("the second of those who are well: %s of %d", standings(page), page.Page.Total)
	}

	if page := w.students(w.a, course, early, query.CourseStudents{Query: "LÁN"}); standings(page) != "Lan 1/2 " || page.Page.Total != 1 {
		t.Errorf("searching a name finds %s of %d", standings(page), page.Page.Total)
	}

	for name, ask := range map[string]query.CourseStudents{
		"another teacher's class":     {Scope: by(w.a).Scope, CourseID: course, ClassID: theirs},
		"a class without the course":  {Scope: by(w.a).Scope, CourseID: course, ClassID: w.class(w.a, "Khác")},
		"a course of somebody else's": {Scope: by(w.b).Scope, CourseID: course, ClassID: early},
	} {
		_, err := w.app.Queries.CourseStudents.Handle(w.ctx, ask)
		if !errors.Is(err, domain.ErrClassNotFound) && !errors.Is(err, domain.ErrCourseNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
