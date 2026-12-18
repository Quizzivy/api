package command

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// AddUnit puts a unit at the end of a course.
type AddUnit struct {
	By       actor.Actor
	CourseID string
	Fields   domain.UnitFields
}

type AddUnitHandler struct{ *support.Service }

func (h AddUnitHandler) Handle(ctx context.Context, cmd AddUnit) (domain.Unit, error) {
	if cmd.Fields.Title == nil {
		cmd.Fields.Title = new(string)
	}
	unit, err := cmd.Fields.Apply(domain.Unit{})
	if err != nil {
		return domain.Unit{}, err
	}
	return h.Repo.AddUnit(ctx, h.Write(cmd.By), cmd.CourseID, unit)
}

// UpdateUnit changes a unit's title or when it opens.
type UpdateUnit struct {
	By     actor.Actor
	ID     string
	Fields domain.UnitFields
}

type UpdateUnitHandler struct{ *support.Service }

func (h UpdateUnitHandler) Handle(ctx context.Context, cmd UpdateUnit) (domain.Unit, error) {
	return h.Repo.UpdateUnit(ctx, h.Write(cmd.By), cmd.ID, cmd.Fields)
}

// DeleteUnit removes a unit with its lessons.
type DeleteUnit struct {
	By actor.Actor
	ID string
}

type DeleteUnitHandler struct{ *support.Service }

func (h DeleteUnitHandler) Handle(ctx context.Context, cmd DeleteUnit) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.DeleteUnit(ctx, h.Write(cmd.By), cmd.ID)
}
