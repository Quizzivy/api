package http

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
)

func toClass(class domain.CourseClass) openapi.CourseClass {
	return openapi.CourseClass{
		Class: ref(class.Class), StartsOn: openapi_types.Date{Time: class.StartsOn.Time()}, Pace: openapi.CoursePace(class.Pace),
	}
}

// AddCourseClasses implements POST /teacher/courses/{id}/classes.
func (h Courses) AddCourseClasses(ctx context.Context, request openapi.AddCourseClassesRequestObject) (openapi.AddCourseClassesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	ids := make([]string, len(request.Body.ClassIds))
	for i, id := range request.Body.ClassIds {
		ids[i] = id.String()
	}
	classes, err := h.app.Commands.AddClasses.Handle(ctx, command.AddClasses{
		By: actor, CourseID: request.Id.String(), ClassIDs: ids,
		Settings: domain.ClassSettings{StartsOn: dayOf(&request.Body.StartsOn), Pace: httpapi.Ptr(domain.Pace(request.Body.Pace))},
	})
	if err != nil {
		return refuse(ctx, err)
	}
	out := openapi.AddCourseClasses200JSONResponse{Items: make([]openapi.CourseClass, len(classes))}
	for i, class := range classes {
		out.Items[i] = toClass(class)
	}
	return out, nil
}

// UpdateCourseClass implements PATCH /teacher/courses/{id}/classes/{classId}.
func (h Courses) UpdateCourseClass(ctx context.Context, request openapi.UpdateCourseClassRequestObject) (openapi.UpdateCourseClassResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	class, err := h.app.Commands.UpdateClass.Handle(ctx, command.UpdateClass{
		By: actor, CourseID: request.Id.String(), ClassID: request.ClassId.String(),
		Settings: domain.ClassSettings{StartsOn: dayOf(request.Body.StartsOn), Pace: (*domain.Pace)(request.Body.Pace)},
	})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.UpdateCourseClass200JSONResponse(toClass(class)), nil
}

// RemoveCourseClass implements DELETE /teacher/courses/{id}/classes/{classId}.
func (h Courses) RemoveCourseClass(ctx context.Context, request openapi.RemoveCourseClassRequestObject) (openapi.RemoveCourseClassResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.RemoveClass.Handle(ctx, command.RemoveClass{By: actor, CourseID: request.Id.String(), ClassID: request.ClassId.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.RemoveCourseClass204Response{}, nil
}
