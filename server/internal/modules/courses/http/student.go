package http

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/httpapi"
)

func apiDay(day domain.Date) *openapi.LocalDate {
	if day == (domain.Date{}) {
		return nil
	}
	return &openapi_types.Date{Time: day.Time()}
}

func optionalRef(named *domain.Ref) *openapi.PersonRef {
	if named == nil {
		return nil
	}
	return httpapi.Ptr(ref(*named))
}

func counted(held *domain.Held) *int {
	if held == nil {
		return nil
	}
	return &held.Count
}

// ListStudentCourses implements GET /app/courses.
func (h Courses) ListStudentCourses(ctx context.Context, _ openapi.ListStudentCoursesRequestObject) (openapi.ListStudentCoursesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	courses, err := h.app.Queries.StudentCourses.Handle(ctx, query.StudentCourses{StudentID: actor.ID})
	if err != nil {
		return nil, err
	}
	out := openapi.ListStudentCourses200JSONResponse{Items: make([]openapi.StudentCourseCard, len(courses))}
	for i, course := range courses {
		out.Items[i] = toCard(course)
	}
	return out, nil
}

func toCard(course query.CourseAt) openapi.StudentCourseCard {
	card := openapi.StudentCourseCard{Id: httpapi.ParseUUID(course.ID), Title: course.Title, Class: ref(course.Class), Level: levelOf(course.Level)}
	card.Done, card.Total = course.Counts()
	if place, ok := course.Place(course.Current.ID); ok {
		card.UpNext = &struct {
			LessonId      openapi.Uuid `json:"lessonId"`
			LessonNo      int          `json:"lessonNo"`
			LessonTitle   string       `json:"lessonTitle"`
			LessonsInUnit int          `json:"lessonsInUnit"`
			UnitNo        int          `json:"unitNo"`
			UnitTitle     string       `json:"unitTitle"`
		}{
			LessonId: httpapi.ParseUUID(course.Current.ID), LessonTitle: course.Current.Name, LessonNo: place.LessonNo,
			LessonsInUnit: place.Of, UnitNo: place.UnitNo, UnitTitle: place.UnitTitle,
		}
	}
	return card
}

// GetStudentCourse implements GET /app/courses/{id}.
func (h Courses) GetStudentCourse(ctx context.Context, request openapi.GetStudentCourseRequestObject) (openapi.GetStudentCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	course, err := h.app.Queries.StudentCourse.Handle(ctx, query.StudentCourse{StudentID: actor.ID, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.GetStudentCourse200JSONResponse{
		Id: httpapi.ParseUUID(course.ID), Title: course.Title, Class: ref(course.Class), TeacherName: course.Teacher, Level: levelOf(course.Level),
		Units: []openapi.StudentCourseUnit{},
	}
	out.Done, out.Total = course.Counts()
	for i, no := range domain.UnitNos(course.Units) {
		if no > 0 {
			out.Units = append(out.Units, toStudentUnit(course, i, no))
		}
	}
	return out, nil
}

func toStudentUnit(course query.CourseOpen, i, no int) openapi.StudentCourseUnit {
	unit, released := course.Units[i], course.Released[i]
	out := openapi.StudentCourseUnit{
		Id: httpapi.ParseUUID(unit.ID), No: no, Title: unit.Title, State: openapi.UnitState(released.State), OpensOn: apiDay(released.OpensOn),
		Total: len(unit.Lessons), Lessons: make([]openapi.StudentCourseLesson, len(unit.Lessons)),
	}
	if released.Reason != "" {
		out.LockReason = httpapi.Ptr(openapi.UnitLockReason(released.Reason))
	}
	for j, outlined := range unit.Lessons {
		lesson, state := course.Lessons[outlined.ID], released.Lessons[j]
		if state.State == domain.LessonDone {
			out.Done++
		}
		out.Lessons[j] = openapi.StudentCourseLesson{
			Id: httpapi.ParseUUID(outlined.ID), Kind: openapi.LessonKind(lesson.Kind), Title: outlined.Title, Minutes: positive(lesson.Takes()),
			Words: counted(lesson.WordList), Questions: counted(lesson.Test), State: openapi.LessonState(state.State), IsNew: state.New,
		}
	}
	return out
}

// GetStudentLesson implements GET /app/lessons/{id}.
func (h Courses) GetStudentLesson(ctx context.Context, request openapi.GetStudentLessonRequestObject) (openapi.GetStudentLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	lesson, err := h.app.Queries.StudentLesson.Handle(ctx, query.StudentLesson{StudentID: actor.ID, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.GetStudentLesson200JSONResponse(toStudentLesson(lesson)), nil
}

func toStudentLesson(lesson domain.StudentLesson) openapi.StudentLesson {
	out := openapi.StudentLesson{
		Id: httpapi.ParseUUID(lesson.ID), Course: ref(lesson.Course), LessonNo: lesson.Place.LessonNo, LessonsInUnit: lesson.Place.Of,
		Kind: openapi.LessonKind(lesson.Kind), Title: lesson.Title, Minutes: positive(lesson.Takes()), Body: lesson.Body,
		Done: lesson.Done, Next: optionalRef(lesson.Place.Next),
	}
	out.Unit.No, out.Unit.Title = lesson.Place.UnitNo, lesson.Place.UnitTitle
	if lesson.MediaID != "" {
		kind := openapi.StudentLessonMediaKind(domain.MediaVideo)
		if lesson.Kind == domain.Listening {
			kind = openapi.StudentLessonMediaKind(domain.MediaAudio)
		}
		out.Media = &struct {
			AssetId openapi.Uuid                   `json:"assetId"`
			Kind    openapi.StudentLessonMediaKind `json:"kind"`
		}{AssetId: httpapi.ParseUUID(lesson.MediaID), Kind: kind}
	}
	if lesson.WordList != nil {
		out.WordList = &struct {
			Id    openapi.Uuid `json:"id"`
			Words int          `json:"words"`
		}{Id: httpapi.ParseUUID(lesson.WordList.ID), Words: lesson.WordList.Count}
	}
	if sitting := lesson.Sitting; sitting != nil {
		out.Test = &openapi.StudentLessonTest{AssignmentId: httpapi.ParseUUID(sitting.AssignmentID), Status: openapi.StudentLessonTestStatus(sitting.Status)}
		if score := sitting.Score; score != nil {
			out.Test.Score = &openapi.AttemptScore{Earned: score.Earned, Total: score.Total, PendingManual: score.PendingManual, Band: score.Band}
		}
	}
	return out
}

// CompleteLesson implements POST /app/lessons/{id}/complete.
func (h Courses) CompleteLesson(ctx context.Context, request openapi.CompleteLessonRequestObject) (openapi.CompleteLessonResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	done, err := h.app.Commands.CompleteLesson.Handle(ctx, command.CompleteLesson{StudentID: actor.ID, LessonID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.CompleteLesson200JSONResponse{Done: done.Done, Total: done.Total, Next: optionalRef(done.Next)}, nil
}
