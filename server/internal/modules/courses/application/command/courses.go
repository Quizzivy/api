// Package command holds the courses module's writes.
package command

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// CreateCourse makes an empty draft owned by the actor.
type CreateCourse struct {
	By     actor.Actor
	Fields domain.CourseFields
}

type CreateCourseHandler struct{ *support.Service }

func (h CreateCourseHandler) Handle(ctx context.Context, cmd CreateCourse) (domain.Course, error) {
	if cmd.Fields.Title == nil {
		cmd.Fields.Title = new(string)
	}
	fields, err := cmd.Fields.Clean()
	if err != nil {
		return domain.Course{}, err
	}
	return h.Repo.CreateCourse(ctx, h.Write(cmd.By), fields)
}

// UpdateCourse changes a course's title, level or description.
type UpdateCourse struct {
	By     actor.Actor
	ID     string
	Fields domain.CourseFields
}

type UpdateCourseHandler struct{ *support.Service }

func (h UpdateCourseHandler) Handle(ctx context.Context, cmd UpdateCourse) (domain.Course, error) {
	fields, err := cmd.Fields.Clean()
	if err != nil {
		return domain.Course{}, err
	}
	return h.Repo.UpdateCourse(ctx, h.Write(cmd.By), cmd.ID, fields)
}

// DeleteCourse removes a course no class has.
type DeleteCourse struct {
	By actor.Actor
	ID string
}

type DeleteCourseHandler struct{ *support.Service }

func (h DeleteCourseHandler) Handle(ctx context.Context, cmd DeleteCourse) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.DeleteCourse(ctx, h.Write(cmd.By), cmd.ID)
}

// CopyCourse makes a draft of the actor's out of any course they can read, with
// a copy of every word list and test its lessons use.
type CopyCourse struct {
	By actor.Actor
	ID string
}

type CopyCourseHandler struct{ *support.Service }

func (h CopyCourseHandler) Handle(ctx context.Context, cmd CopyCourse) (domain.Course, error) {
	return h.Repo.CopyCourse(ctx, h.Write(cmd.By), cmd.ID)
}

// PublishCourse publishes a course and, WithDrafts, the draft lessons that are
// whole.
type PublishCourse struct {
	By         actor.Actor
	ID         string
	WithDrafts bool
}

type PublishCourseHandler struct{ *support.Service }

func (h PublishCourseHandler) Handle(ctx context.Context, cmd PublishCourse) (domain.Course, error) {
	return h.Repo.PublishCourse(ctx, h.Write(cmd.By), cmd.ID, cmd.WithDrafts)
}

// SaveOutline puts a course's units and lessons in order.
type SaveOutline struct {
	By      actor.Actor
	ID      string
	Outline []domain.UnitOrder
}

type SaveOutlineHandler struct{ *support.Service }

func (h SaveOutlineHandler) Handle(ctx context.Context, cmd SaveOutline) (domain.Course, error) {
	return h.Repo.SaveOutline(ctx, h.Write(cmd.By), cmd.ID, cmd.Outline)
}
