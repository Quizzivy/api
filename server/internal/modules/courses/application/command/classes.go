package command

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// AddClasses gives a course to classes the actor teaches, starting on the same
// day at the same pace, and tells the students it reaches.
type AddClasses struct {
	By       actor.Actor
	CourseID string
	ClassIDs []string
	Settings domain.ClassSettings
}

type AddClassesHandler struct{ *support.Service }

func (h AddClassesHandler) Handle(ctx context.Context, cmd AddClasses) ([]domain.CourseClass, error) {
	w := h.Write(cmd.By)
	classes, err := h.Repo.AddClasses(ctx, w, cmd.CourseID, cmd.ClassIDs, cmd.Settings)
	if err != nil {
		return nil, err
	}
	h.TellGiven(ctx, w, cmd.CourseID, cmd.ClassIDs)
	return classes, nil
}

// UpdateClass changes when one class starts a course, or its pace.
type UpdateClass struct {
	By       actor.Actor
	CourseID string
	ClassID  string
	Settings domain.ClassSettings
}

type UpdateClassHandler struct{ *support.Service }

func (h UpdateClassHandler) Handle(ctx context.Context, cmd UpdateClass) (domain.CourseClass, error) {
	return h.Repo.UpdateClass(ctx, h.Write(cmd.By), cmd.CourseID, cmd.ClassID, cmd.Settings)
}

// RemoveClass takes a course away from one class.
type RemoveClass struct {
	By       actor.Actor
	CourseID string
	ClassID  string
}

type RemoveClassHandler struct{ *support.Service }

func (h RemoveClassHandler) Handle(ctx context.Context, cmd RemoveClass) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.RemoveClass(ctx, h.Write(cmd.By), cmd.CourseID, cmd.ClassID)
}
