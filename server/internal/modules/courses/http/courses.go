// Package http serves the courses module's operations.
package http

import (
	"context"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/courses/application"
	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	mediadomain "quizzivy/internal/modules/media/domain"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
)

// Media is the media library as a lesson's files are rendered through it.
type Media interface {
	Get(ctx context.Context, id string) (mediadomain.Asset, error)
	SignedURL(ctx context.Context, asset mediadomain.Asset) (string, error)
}

// Courses implements the teacher-courses operations.
type Courses struct {
	app   *application.Application
	media Media
}

// NewCourses serves app. A nil one answers every operation 501; with a nil media
// a lesson shows none of its files.
func NewCourses(app *application.Application, media Media) Courses {
	return Courses{app: app, media: media}
}

func (h Courses) actor(ctx context.Context) (httpapi.Actor, error) {
	actor, ok := httpapi.ActorFromContext(ctx)
	if h.app == nil || !ok {
		return httpapi.Actor{}, httpx.ErrNotImplemented
	}
	return actor, nil
}

func readsFigures(ctx context.Context) bool {
	principal, _ := httpx.PrincipalFromContext(ctx)
	return principal.Access.Permissions.Has(access.PeopleStudentsRead)
}

func levelOf(level string) *openapi.QuestionLevel {
	if level == "" {
		return nil
	}
	return httpapi.Ptr(openapi.QuestionLevel(level))
}

func toCourse(course domain.Course) openapi.Course {
	out := openapi.Course{
		Id: httpapi.ParseUUID(course.ID), Title: course.Title, Level: levelOf(course.Level), Description: opt.String(course.Description),
		Status: openapi.LearnStatus(course.Status), Access: openapi.ContentAccess(course.Access), SharedWith: course.SharedWith,
		Owner:     openapi.PersonRef{Id: httpapi.ParseUUID(course.OwnerID), Name: course.OwnerName},
		CreatedAt: course.CreatedAt, UpdatedAt: course.UpdatedAt, Units: make([]openapi.CourseUnit, len(course.Units)),
	}
	for i, unit := range course.Units {
		out.Units[i] = toUnit(unit)
	}
	return out
}

// ListCourses implements GET /teacher/courses: the caller's own courses.
func (h Courses) ListCourses(ctx context.Context, request openapi.ListCoursesRequestObject) (openapi.ListCoursesResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	filter := domain.CourseFilter{
		UserID: actor.ID, Query: httpapi.DerefString(request.Params.Q), Page: opt.Int(request.Params.Page), Limit: opt.Int(request.Params.Limit),
		Figures: readsFigures(ctx),
	}
	if request.Params.Status != nil {
		filter.Status = domain.Status(*request.Params.Status)
	}
	listed, err := h.app.Queries.Courses.Handle(ctx, query.Courses{Filter: filter})
	if err != nil {
		return nil, err
	}
	out := openapi.ListCourses200JSONResponse{
		Items: make([]openapi.CourseSummary, len(listed.Items)), Page: listed.Page.Number, PageSize: listed.Page.Size, Total: listed.Page.Total,
		Counts: openapi.CourseCounts{All: listed.Counts.All, Published: listed.Counts.Published, Draft: listed.Counts.Draft},
	}
	for i, card := range listed.Items {
		course := toCourse(card.Course)
		out.Items[i] = openapi.CourseSummary{
			Id: course.Id, Title: course.Title, Level: course.Level, Status: course.Status, UnitCount: card.UnitCount, LessonCount: card.LessonCount,
			Classes: refs(card.Classes), AverageCompletion: card.Completion, Access: course.Access, Owner: course.Owner, SharedWith: course.SharedWith, UpdatedAt: course.UpdatedAt,
		}
	}
	return out, nil
}

// CreateCourse implements POST /teacher/courses.
func (h Courses) CreateCourse(ctx context.Context, request openapi.CreateCourseRequestObject) (openapi.CreateCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	course, err := h.app.Commands.CreateCourse.Handle(ctx, command.CreateCourse{By: actor, Fields: domain.CourseFields{
		Title: &request.Body.Title, Level: (*string)(request.Body.Level), Description: request.Body.Description,
	}})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.CreateCourse201JSONResponse(toCourse(course)), nil
}

// GetCourse implements GET /teacher/courses/{id}.
func (h Courses) GetCourse(ctx context.Context, request openapi.GetCourseRequestObject) (openapi.GetCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	course, err := h.app.Queries.Course.Handle(ctx, query.Course{Scope: actor.Scope, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.GetCourse200JSONResponse(toCourse(course)), nil
}

// UpdateCourse implements PATCH /teacher/courses/{id}.
func (h Courses) UpdateCourse(ctx context.Context, request openapi.UpdateCourseRequestObject) (openapi.UpdateCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	fields := domain.CourseFields{Title: request.Body.Title}
	if fields.Level, err = clearable("level", request.Body.Level); err != nil {
		return refuse(ctx, err)
	}
	if fields.Description, err = clearable("description", request.Body.Description); err != nil {
		return refuse(ctx, err)
	}
	course, err := h.app.Commands.UpdateCourse.Handle(ctx, command.UpdateCourse{By: actor, ID: request.Id.String(), Fields: fields})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.UpdateCourse200JSONResponse(toCourse(course)), nil
}

// DeleteCourse implements DELETE /teacher/courses/{id}.
func (h Courses) DeleteCourse(ctx context.Context, request openapi.DeleteCourseRequestObject) (openapi.DeleteCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := h.app.Commands.DeleteCourse.Handle(ctx, command.DeleteCourse{By: actor, ID: request.Id.String()}); err != nil {
		return refuse(ctx, err)
	}
	return openapi.DeleteCourse204Response{}, nil
}

// CopyCourse implements POST /teacher/courses/{id}/copy.
func (h Courses) CopyCourse(ctx context.Context, request openapi.CopyCourseRequestObject) (openapi.CopyCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil {
		return nil, err
	}
	course, err := h.app.Commands.CopyCourse.Handle(ctx, command.CopyCourse{By: actor, ID: request.Id.String()})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.CopyCourse201JSONResponse(toCourse(course)), nil
}

// PublishCourse implements POST /teacher/courses/{id}/publish.
func (h Courses) PublishCourse(ctx context.Context, request openapi.PublishCourseRequestObject) (openapi.PublishCourseResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	course, err := h.app.Commands.PublishCourse.Handle(ctx, command.PublishCourse{
		By: actor, ID: request.Id.String(), WithDrafts: request.Body.WithFinishedDrafts,
	})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.PublishCourse200JSONResponse(toCourse(course)), nil
}

// SaveCourseOutline implements PUT /teacher/courses/{id}/outline.
func (h Courses) SaveCourseOutline(ctx context.Context, request openapi.SaveCourseOutlineRequestObject) (openapi.SaveCourseOutlineResponseObject, error) {
	actor, err := h.actor(ctx)
	if err != nil || request.Body == nil {
		return nil, httpx.ErrNotImplemented
	}
	outline := make([]domain.UnitOrder, len(request.Body.Units))
	for i, unit := range request.Body.Units {
		outline[i].ID = unit.Id.String()
		for _, lesson := range unit.LessonIds {
			outline[i].LessonIDs = append(outline[i].LessonIDs, lesson.String())
		}
	}
	course, err := h.app.Commands.SaveOutline.Handle(ctx, command.SaveOutline{By: actor, ID: request.Id.String(), Outline: outline})
	if err != nil {
		return refuse(ctx, err)
	}
	return openapi.SaveCourseOutline200JSONResponse(toCourse(course)), nil
}
