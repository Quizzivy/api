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

func toUnit(unit domain.Unit) openapi.CourseUnit {
	out := openapi.CourseUnit{
		Id: httpapi.ParseUUID(unit.ID), Title: unit.Title, ReleaseRule: openapi.UnitReleaseRule(unit.Rule),
		Lessons: make([]openapi.CourseLessonRow, len(unit.Lessons)),
	}
	if unit.ReleaseOn != (domain.Date{}) {
		out.ReleaseOn = &openapi_types.Date{Time: unit.ReleaseOn.Time()}
	}
	for i, lesson := range unit.Lessons {
		out.Lessons[i] = toRow(lesson)
	}
	return out
}

func dayOf(day *openapi.LocalDate) *domain.Date {
	if day == nil {
		return nil
	}
	return httpapi.Ptr(domain.DateOf(day.Time))
}

// AddCourseUnit implements POST /teacher/courses/{id}/units.
func (h Courses) AddCourseUnit(ctx context.Context, request openapi.AddCourseUnitRequestObject) (openapi.AddCourseUnitResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	unit, err := h.app.Commands.AddUnit.Handle(ctx, command.AddUnit{By: actor, CourseID: request.Id.String(), Fields: domain.UnitFields{
		Title: &request.Body.Title, Rule: httpapi.Ptr(domain.ReleaseRule(request.Body.ReleaseRule)), ReleaseOn: dayOf(request.Body.ReleaseOn),
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.AddCourseUnit201JSONResponse(toUnit(unit)), nil
}

// UpdateCourseUnit implements PATCH /teacher/units/{id}.
func (h Courses) UpdateCourseUnit(ctx context.Context, request openapi.UpdateCourseUnitRequestObject) (openapi.UpdateCourseUnitResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	unit, err := h.app.Commands.UpdateUnit.Handle(ctx, command.UpdateUnit{By: actor, ID: request.Id.String(), Fields: domain.UnitFields{
		Title: request.Body.Title, Rule: (*domain.ReleaseRule)(request.Body.ReleaseRule), ReleaseOn: dayOf(request.Body.ReleaseOn),
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.UpdateCourseUnit200JSONResponse(toUnit(unit)), nil
}

// DeleteCourseUnit implements DELETE /teacher/units/{id}.
func (h Courses) DeleteCourseUnit(ctx context.Context, request openapi.DeleteCourseUnitRequestObject) (openapi.DeleteCourseUnitResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.DeleteUnit.Handle(ctx, command.DeleteUnit{By: actor, ID: request.Id.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.DeleteCourseUnit204Response{}, nil
}
