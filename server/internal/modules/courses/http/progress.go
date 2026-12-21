package http

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/shared/opt"
)

// ListCourseClasses implements GET /teacher/courses/{id}/classes.
func (h Courses) ListCourseClasses(ctx context.Context, request openapi.ListCourseClassesRequestObject) (openapi.ListCourseClassesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	classes, err := h.app.Queries.CourseClasses.Handle(ctx, query.CourseClasses{Scope: actor.Scope, CourseID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.ListCourseClasses200JSONResponse{Items: make([]openapi.CourseClassProgress, len(classes))}
	for i, class := range classes {
		row := openapi.CourseClassProgress{
			Class: ref(class.Class), Archived: class.Archived, StartsOn: openapi_types.Date{Time: class.StartsOn.Time()}, Pace: openapi.CoursePace(class.Pace),
		}
		if readsFigures(ctx) {
			row.Students, row.AverageCompletion, row.NeedAttention = &class.Students, class.Completion, &class.NeedAttention
		}
		out.Items[i] = row
	}
	return out, nil
}

// GetCourseProgress implements GET /teacher/courses/{id}/progress.
func (h Courses) GetCourseProgress(ctx context.Context, request openapi.GetCourseProgressRequestObject) (openapi.GetCourseProgressResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	ask := query.Progress{Scope: actor.Scope, CourseID: request.Id.String()}
	if request.Params.ClassId != nil {
		ask.ClassID = request.Params.ClassId.String()
	}
	progress, err := h.app.Queries.Progress.Handle(ctx, ask)
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.GetCourseProgress200JSONResponse{Students: progress.Students, AverageCompletion: progress.Completion, NeedAttention: progress.NeedAttention}
	out.Lessons = make([]openapi.CourseLessonProgress, len(progress.Lessons))
	for i, lesson := range progress.Lessons {
		out.Lessons[i] = openapi.CourseLessonProgress{Id: httpapi.ParseUUID(lesson.LessonID), Done: lesson.Students}
	}
	if progress.MostAt != nil {
		out.CurrentUnitForMost = &struct {
			No    int    `json:"no"`
			Title string `json:"title"`
		}{progress.MostAt.No, progress.MostAt.Title}
	}
	if !progress.LastDoneAt.IsZero() {
		out.LastActivityAt = &progress.LastDoneAt
	}
	return out, nil
}

// ListCourseStudents implements GET /teacher/courses/{id}/classes/{classId}/students.
func (h Courses) ListCourseStudents(ctx context.Context, request openapi.ListCourseStudentsRequestObject) (openapi.ListCourseStudentsResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := h.app.Queries.CourseStudents.Handle(ctx, query.CourseStudents{
		Scope: actor.Scope, CourseID: request.Id.String(), ClassID: request.ClassId.String(), Attention: request.Params.Attention,
		Query: httpapi.DerefString(request.Params.Q), Page: opt.Int(request.Params.Page), Limit: opt.Int(request.Params.Limit),
	})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.ListCourseStudents200JSONResponse{
		Items: make([]openapi.CourseStudent, len(listed.Items)), Page: listed.Page.Number, PageSize: listed.Page.Size, Total: listed.Page.Total,
	}
	for i, student := range listed.Items {
		out.Items[i] = toFollowed(student)
	}
	return out, nil
}

func toFollowed(student domain.StudentProgress) openapi.CourseStudent {
	out := openapi.CourseStudent{Student: ref(student.Student), Done: student.Done, Total: student.Total, UnitsBehind: positive(student.UnitsBehind)}
	if student.LessonID != "" {
		out.Lesson = httpapi.Ptr(ref(domain.Ref{ID: student.LessonID, Name: student.LessonTitle}))
	}
	if student.Reason != "" {
		out.Reason, out.Days = httpapi.Ptr(openapi.CourseAttention(student.Reason)), &student.Days
	}
	return out
}

// PreviewCourse implements GET /teacher/courses/{id}/preview.
func (h Courses) PreviewCourse(ctx context.Context, request openapi.PreviewCourseRequestObject) (openapi.PreviewCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	course, err := h.app.Queries.Course.Handle(ctx, query.Course{Scope: actor.Scope, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.PreviewCourse200JSONResponse(toPreview(course)), nil
}

func toPreview(course domain.Course) openapi.CoursePreview {
	out := openapi.CoursePreview{Id: httpapi.ParseUUID(course.ID), Title: course.Title, Level: levelOf(course.Level), Units: []openapi.CoursePreviewUnit{}}
	for _, unit := range course.Units {
		var lessons []openapi.CoursePreviewLesson
		for _, lesson := range unit.Lessons {
			if lesson.Status == domain.Published {
				lessons = append(lessons, toPreviewLesson(lesson))
			}
		}
		if len(lessons) > 0 {
			out.Total += len(lessons)
			out.Units = append(out.Units, openapi.CoursePreviewUnit{Id: httpapi.ParseUUID(unit.ID), No: len(out.Units) + 1, Title: unit.Title, Lessons: lessons})
		}
	}
	return out
}

func toPreviewLesson(lesson domain.Lesson) openapi.CoursePreviewLesson {
	out := openapi.CoursePreviewLesson{
		Id: httpapi.ParseUUID(lesson.ID), Kind: openapi.LessonKind(lesson.Kind), Title: lesson.Title, Minutes: positive(lesson.Takes()),
		Words: counted(lesson.WordList), Questions: counted(lesson.Test),
	}
	if lesson.Test != nil {
		out.Test = &struct {
			Id      openapi.Uuid `json:"id"`
			Version int          `json:"version"`
		}{httpapi.ParseUUID(lesson.Test.ID), lesson.Test.Version}
	}
	return out
}
