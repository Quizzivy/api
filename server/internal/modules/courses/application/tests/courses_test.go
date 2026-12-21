//go:build integration

package application_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
)

func TestACourseIsBuiltInOrderAndEveryStepIsAudited(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "  Tiếng Anh B1 ")
	one, two := w.unit(w.a, course, "Một"), w.unit(w.a, course, "Hai")
	first := w.lesson(w.a, one, domain.Reading, "a")
	second := w.lesson(w.a, one, domain.Video, "b")
	third := w.lesson(w.a, two, domain.Test, "c")

	got := w.read(by(w.a), course)
	if got.Title != "Tiếng Anh B1" || got.Status != domain.Draft || got.OwnerName != "Cô An" || got.Access != domain.AccessOwner || shape(got) != "Một(a b) Hai(c)" {
		t.Errorf("the course is %+v, %s", got, shape(got))
	}

	ordered, err := w.app.Commands.SaveOutline.Handle(w.ctx, command.SaveOutline{By: by(w.a), ID: course, Outline: []domain.UnitOrder{
		{ID: two, LessonIDs: []string{second, third}}, {ID: one, LessonIDs: []string{first}},
	}})
	if err != nil || shape(ordered) != "Hai(b c) Một(a)" {
		t.Errorf("reordered: %s, %v", shape(ordered), err)
	}
	if _, err := w.app.Commands.SaveOutline.Handle(w.ctx, command.SaveOutline{By: by(w.a), ID: course, Outline: ordered.Outline()}); err != nil {
		t.Errorf("saving the order it has: %v", err)
	}
	if _, err := w.app.Commands.SaveOutline.Handle(w.ctx, command.SaveOutline{By: by(w.a), ID: course, Outline: ordered.Outline()[:1]}); !errors.Is(err, domain.ErrOutlineMismatch) {
		t.Errorf("an outline without a unit: %v", err)
	}

	if _, err := w.app.Commands.DeleteLesson.Handle(w.ctx, command.DeleteLesson{By: by(w.a), ID: second}); err != nil {
		t.Fatal(err)
	}
	w.lesson(w.a, two, domain.Reading, "d")
	if got := shape(w.read(by(w.a), course)); got != "Hai(c d) Một(a)" {
		t.Errorf("after a deletion and an addition: %s", got)
	}
	if _, err := w.app.Commands.DeleteUnit.Handle(w.ctx, command.DeleteUnit{By: by(w.a), ID: one}); err != nil {
		t.Fatal(err)
	}
	if got := shape(w.read(by(w.a), course)); got != "Hai(c d)" {
		t.Errorf("after a unit is deleted: %s", got)
	}

	var actions []string
	for _, line := range w.audits(w.a) {
		actions = append(actions, strings.Fields(line)[0])
	}
	want := []string{"course.created", "course_unit.created", "course_unit.created", "course_lesson.created", "course_lesson.created", "course_lesson.created",
		"course.reordered", "course_lesson.deleted", "course_lesson.created", "course_unit.deleted"}
	if !slices.Equal(actions, want) {
		t.Errorf("audited %v, want %v", actions, want)
	}
}

func TestOnlyWhatChangedIsWrittenAndAudited(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	unit := w.unit(w.a, course, "Một")
	before := len(w.audits(w.a))
	stamp := func() string { return w.id(`SELECT updated_at::text FROM app.courses WHERE id = $1`, course) }
	was := stamp()

	update := func(fields domain.CourseFields) domain.Course {
		t.Helper()
		return must[domain.Course](t)(w.app.Commands.UpdateCourse.Handle(w.ctx, command.UpdateCourse{By: by(w.a), ID: course, Fields: fields}))
	}
	update(domain.CourseFields{Title: ptr("Khoá"), Level: ptr("")})
	must[domain.Unit](t)(w.app.Commands.UpdateUnit.Handle(w.ctx, command.UpdateUnit{By: by(w.a), ID: unit, Fields: domain.UnitFields{Title: ptr("Một")}}))
	if len(w.audits(w.a)) != before || stamp() != was {
		t.Error("a save that changes nothing was written")
	}

	if got := update(domain.CourseFields{Level: ptr("b1"), Description: ptr("Cho lớp tối")}); got.Level != "b1" || got.Description != "Cho lớp tối" || shape(got) != "Một()" {
		t.Errorf("updated: %+v", got)
	}
	if got := update(domain.CourseFields{Description: ptr("")}); got.Description != "" || got.Level != "b1" {
		t.Errorf("without its description: %+v", got)
	}
	day := domain.Date{Year: 2027, Month: 1, Day: 4}
	dated := must[domain.Unit](t)(w.app.Commands.UpdateUnit.Handle(w.ctx, command.UpdateUnit{By: by(w.a), ID: unit,
		Fields: domain.UnitFields{Rule: ptr(domain.ReleaseOnDate), ReleaseOn: &day}}))
	if dated.ReleaseOn != day || w.read(by(w.a), course).Units[0].ReleaseOn != day {
		t.Errorf("the unit opens on %+v, want %+v", dated.ReleaseOn, day)
	}
	lines := w.audits(w.a)[before:]
	if len(lines) != 3 || !strings.Contains(lines[0], `"level": {"new": "b1", "old": null}`) || strings.Contains(lines[0], "title") ||
		!strings.Contains(lines[2], `"releaseOn": {"new": "2027-01-04", "old": null}`) {
		t.Errorf("audited %q", lines)
	}
}

func TestACourseHoldsAtMostItsLimits(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	unit := w.unit(w.a, course, "Một")
	w.exec(`INSERT INTO app.course_units (course_id, ordinal, title, release_rule) SELECT $1, n, 'Chương', 'open' FROM generate_series(1, $2::int) n`, course, domain.MaxUnits-1)
	w.exec(`INSERT INTO app.course_lessons (unit_id, ordinal, kind, title) SELECT $1, n, 'reading', 'Bài' FROM generate_series(0, $2::int) n`, unit, domain.MaxLessons-1)

	var full *domain.FullError
	_, err := w.app.Commands.AddUnit.Handle(w.ctx, command.AddUnit{By: by(w.a), CourseID: course, Fields: domain.UnitFields{Title: ptr("Nữa"), Rule: ptr(domain.ReleaseOpen)}})
	if !errors.As(err, &full) || full.Limit != domain.LimitUnits {
		t.Errorf("one unit too many: %v", err)
	}
	_, err = w.app.Commands.AddLesson.Handle(w.ctx, command.AddLesson{By: by(w.a), UnitID: unit, Kind: domain.Reading, Title: "Nữa"})
	if !errors.As(err, &full) || full.Limit != domain.LimitLessons {
		t.Errorf("one lesson too many: %v", err)
	}
}

func TestPublishingACourse(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	unit := w.unit(w.a, course, "Một")
	publish := func(withDrafts bool) (domain.Course, error) {
		return w.app.Commands.PublishCourse.Handle(w.ctx, command.PublishCourse{By: by(w.a), ID: course, WithDrafts: withDrafts})
	}
	if _, err := publish(true); !errors.Is(err, domain.ErrNoLesson) {
		t.Errorf("an empty course: %v", err)
	}
	whole, empty := w.lesson(w.a, unit, domain.Reading, "đủ"), w.lesson(w.a, unit, domain.Reading, "thiếu")
	must[domain.Lesson](t)(w.save(by(w.a), whole, domain.LessonFields{Body: text("xin chào")}))
	if _, err := publish(false); !errors.Is(err, domain.ErrNoLesson) {
		t.Errorf("a course of drafts, without them: %v", err)
	}
	if w.read(by(w.a), course).Status != domain.Draft {
		t.Fatal("a refused publication published the course")
	}

	got, err := publish(true)
	if err != nil || got.Status != domain.Published || got.Units[0].Lessons[0].Status != domain.Published || got.Units[0].Lessons[1].Status != domain.Draft {
		t.Fatalf("published with its drafts: %+v, %v", got, err)
	}
	if at := w.id(`SELECT (published_at = $2)::text FROM app.course_lessons WHERE id = $1`, whole, w.now); at != "true" {
		t.Error("the lesson is not dated when it was published")
	}
	count := len(w.audits(w.a))
	if again, err := publish(true); err != nil || again.Status != domain.Published || len(w.audits(w.a)) != count {
		t.Errorf("publishing it again: %v, %d audit rows more", err, len(w.audits(w.a))-count)
	}
	must[domain.Lesson](t)(w.save(by(w.a), empty, domain.LessonFields{Body: text("giờ đã đủ")}))
	if later, err := publish(true); err != nil || later.Units[0].Lessons[1].Status != domain.Published {
		t.Errorf("a draft finished later: %v", err)
	}
	last := w.audits(w.a)
	if !strings.HasPrefix(last[len(last)-1], "course_lesson.published") {
		t.Errorf("the last audit row is %s, want the lesson's alone", last[len(last)-1])
	}
}

func TestACourseIsDeletedOnceNoLivingClassHasIt(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	mine, theirs := w.class(w.a, "Lớp A"), w.class(w.b, "Lớp B")
	old := w.class(w.a, "Lớp cũ")
	w.give(course, mine)
	w.give(course, theirs)
	w.give(course, old)
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, old)
	remove := func(who actor.Actor) error {
		_, err := w.app.Commands.DeleteCourse.Handle(w.ctx, command.DeleteCourse{By: who, ID: course})
		return err
	}

	var taken *domain.AssignedError
	if err := remove(by(w.a)); !errors.As(err, &taken) || len(taken.Classes) != 1 || taken.Classes[0].Name != "Lớp A" || taken.Others != 1 {
		t.Errorf("while two classes have it: %+v", taken)
	}
	if err := remove(admin(w.b)); !errors.As(err, &taken) || len(taken.Classes) != 2 || taken.Others != 0 {
		t.Errorf("an Admin reads both: %+v", taken)
	}
	w.exec(`DELETE FROM app.course_classes WHERE class_id IN ($1, $2)`, mine, theirs)
	if err := remove(by(w.a)); err != nil {
		t.Fatalf("with only an archived class: %v", err)
	}
	if n := w.id(`SELECT count(*)::text FROM app.course_classes WHERE course_id = $1`, course); n != "0" {
		t.Errorf("%s classes still have a deleted course", n)
	}
	if _, err := w.app.Queries.Course.Handle(w.ctx, query.Course{Scope: by(w.a).Scope, ID: course}); !errors.Is(err, domain.ErrCourseNotFound) {
		t.Errorf("reading it: %v", err)
	}
	if err := remove(by(w.a)); !errors.Is(err, domain.ErrCourseNotFound) {
		t.Errorf("deleting it twice: %v", err)
	}
}

func TestAnotherTeachersCourseAnswersAsAMissingOne(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	unit := w.unit(w.a, course, "Một")
	lesson := w.lesson(w.a, unit, domain.Reading, "a")
	for _, id := range [][3]string{{course, unit, lesson}, {uuid.NewString(), uuid.NewString(), uuid.NewString()}} {
		for name, c := range map[string]struct {
			err  error
			want error
		}{
			"getCourse":     {second(w.app.Queries.Course.Handle(w.ctx, query.Course{Scope: by(w.b).Scope, ID: id[0]})), domain.ErrCourseNotFound},
			"updateCourse":  {second(w.app.Commands.UpdateCourse.Handle(w.ctx, command.UpdateCourse{By: by(w.b), ID: id[0]})), domain.ErrCourseNotFound},
			"deleteCourse":  {second(w.app.Commands.DeleteCourse.Handle(w.ctx, command.DeleteCourse{By: by(w.b), ID: id[0]})), domain.ErrCourseNotFound},
			"publishCourse": {second(w.app.Commands.PublishCourse.Handle(w.ctx, command.PublishCourse{By: by(w.b), ID: id[0]})), domain.ErrCourseNotFound},
			"saveOutline":   {second(w.app.Commands.SaveOutline.Handle(w.ctx, command.SaveOutline{By: by(w.b), ID: id[0]})), domain.ErrCourseNotFound},
			"updateUnit":    {second(w.app.Commands.UpdateUnit.Handle(w.ctx, command.UpdateUnit{By: by(w.b), ID: id[1]})), domain.ErrUnitNotFound},
			"deleteUnit":    {second(w.app.Commands.DeleteUnit.Handle(w.ctx, command.DeleteUnit{By: by(w.b), ID: id[1]})), domain.ErrUnitNotFound},
			"addLesson":     {second(w.app.Commands.AddLesson.Handle(w.ctx, command.AddLesson{By: by(w.b), UnitID: id[1], Kind: domain.Reading, Title: "x"})), domain.ErrUnitNotFound},
			"getLesson":     {second(w.app.Queries.Lesson.Handle(w.ctx, query.Lesson{Scope: by(w.b).Scope, ID: id[2]})), domain.ErrLessonNotFound},
			"updateLesson":  {second(w.save(by(w.b), id[2], domain.LessonFields{})), domain.ErrLessonNotFound},
			"deleteLesson":  {second(w.app.Commands.DeleteLesson.Handle(w.ctx, command.DeleteLesson{By: by(w.b), ID: id[2]})), domain.ErrLessonNotFound},
		} {
			if !errors.Is(c.err, c.want) {
				t.Errorf("%s: %v, want %v", name, c.err, c.want)
			}
		}
	}
	if got := w.read(admin(w.b), course); got.Access != domain.AccessOwner || shape(got) != "Một(a)" {
		t.Errorf("an Admin reads %+v", got)
	}
}

func TestACourseTellsItsOwnerAloneHowManyTeachersHaveIt(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	w.exec(`INSERT INTO app.content_shares (kind, course_id, granted_by, grantee_id, access) VALUES ('course', $1, $2, $3, 'edit')`, course, w.a, w.b)
	if owner, grantee, other := w.read(by(w.a), course), w.read(by(w.b), course), w.read(admin(w.b), course); owner.SharedWith != 1 || grantee.SharedWith != 0 || other.SharedWith != 1 {
		t.Errorf("the owner reads %d, a grantee %d, an Admin %d, want 1, 0 and 1", owner.SharedWith, grantee.SharedWith, other.SharedWith)
	}
	page := must[query.CoursePage](t)(w.app.Queries.Courses.Handle(w.ctx, query.Courses{Filter: domain.CourseFilter{UserID: w.a}}))
	if len(page.Items) != 1 || page.Items[0].SharedWith != 1 {
		t.Errorf("the cards are %+v", page.Items)
	}
}

func second[T any](_ T, err error) error { return err }

func TestTheListShowsOnesOwnCoursesWithWhatTheirClassesFinished(t *testing.T) {
	w := newWorld(t)
	lan, minh, left := w.user("student", "Lan"), w.user("student", "Minh"), w.user("student", "Đã nghỉ")
	w.exec(`UPDATE app.users SET disabled_at = now() WHERE id = $1`, left)
	course := w.course(w.a, "Phát âm")
	unit := w.unit(w.a, course, "Một")
	one, two := w.lesson(w.a, unit, domain.Reading, "a"), w.lesson(w.a, unit, domain.Reading, "b")
	for _, lesson := range []string{one, two} {
		must[domain.Lesson](t)(w.save(by(w.a), lesson, domain.LessonFields{Body: text("chữ"), Status: ptr(domain.Published)}))
	}
	w.lesson(w.a, unit, domain.Reading, "nháp")
	must[domain.Course](t)(w.app.Commands.PublishCourse.Handle(w.ctx, command.PublishCourse{By: by(w.a), ID: course}))
	w.give(course, w.class(w.a, "Lớp 2", lan, minh))
	w.give(course, w.class(w.a, "Lớp 1", lan, left))
	w.give(course, w.class(w.b, "Lớp của thầy Bình", w.user("student", "Học viên của B")))
	for _, done := range [][2]string{{one, lan}, {two, lan}, {one, minh}, {one, left}} {
		w.exec(`INSERT INTO app.lesson_progress (lesson_id, student_id) VALUES ($1, $2)`, done[0], done[1])
	}
	w.course(w.a, "Ngữ pháp")
	w.course(w.b, "Của người khác")

	list := func(filter domain.CourseFilter) query.CoursePage {
		t.Helper()
		filter.UserID = w.a
		return must[query.CoursePage](t)(w.app.Queries.Courses.Handle(w.ctx, query.Courses{Filter: filter}))
	}
	page := list(domain.CourseFilter{Figures: true})
	if page.Counts != (domain.Counts{All: 2, Published: 1, Draft: 1}) || page.Page.Total != 2 || page.Page.Size != 24 || len(page.Items) != 2 {
		t.Fatalf("the list is %+v", page)
	}
	at := slices.IndexFunc(page.Items, func(c domain.CourseCard) bool { return c.ID == course })
	card := page.Items[at]
	if card.UnitCount != 1 || card.LessonCount != 3 || len(card.Classes) != 2 || card.Classes[0].Name != "Lớp 1" {
		t.Errorf("the card is %+v", card)
	}
	if card.Completion == nil || *card.Completion != 75 {
		t.Errorf("finished %v, want 3 of the 4 lessons of two students", card.Completion)
	}
	if other := page.Items[1-at]; other.Completion != nil || len(other.Classes) != 0 {
		t.Errorf("a course no class has: %+v", other)
	}
	if blind := list(domain.CourseFilter{Status: domain.Published}); blind.Page.Total != 1 || blind.Items[0].Completion != nil || blind.Counts.All != 2 {
		t.Errorf("without the students' figures, published only: %+v", blind)
	}
	if found := list(domain.CourseFilter{Query: "PHAT am"}); len(found.Items) != 1 || found.Counts != (domain.Counts{All: 1, Published: 1}) {
		t.Errorf("searching without accents: %+v", found)
	}
	if none := list(domain.CourseFilter{Query: "%"}); len(none.Items) != 0 {
		t.Errorf("a percent sign matches %d courses", len(none.Items))
	}
}
