package command

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// AddLesson puts a draft at the end of a unit.
type AddLesson struct {
	By     actor.Actor
	UnitID string
	Kind   domain.Kind
	Title  string
}

type AddLessonHandler struct{ *support.Service }

func (h AddLessonHandler) Handle(ctx context.Context, cmd AddLesson) (domain.Lesson, error) {
	lesson, err := domain.NewLesson(cmd.Kind, cmd.Title)
	if err != nil {
		return domain.Lesson{}, err
	}
	return h.Repo.AddLesson(ctx, h.Write(cmd.By), cmd.UnitID, lesson)
}

// UpdateLesson saves, publishes, withdraws and moves a lesson, all or nothing.
type UpdateLesson struct {
	By     actor.Actor
	ID     string
	Fields domain.LessonFields
}

type UpdateLessonHandler struct{ *support.Service }

func (h UpdateLessonHandler) Handle(ctx context.Context, cmd UpdateLesson) (domain.Lesson, error) {
	change, err := cmd.Fields.Clean()
	if err != nil {
		return domain.Lesson{}, err
	}
	if err := h.CheckFiles(ctx, cmd.By, change); err != nil {
		return domain.Lesson{}, err
	}
	return h.Repo.UpdateLesson(ctx, h.Write(cmd.By), cmd.ID, change)
}

// DeleteLesson removes a lesson.
type DeleteLesson struct {
	By actor.Actor
	ID string
}

type DeleteLessonHandler struct{ *support.Service }

func (h DeleteLessonHandler) Handle(ctx context.Context, cmd DeleteLesson) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.DeleteLesson(ctx, h.Write(cmd.By), cmd.ID)
}
