package command

import (
	"context"
	"quizzivy/internal/modules/assignments/application/internal/support"
	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/content"
)

// Update rewrites an assignment. The students of a published one whose window it
// moves are told, unless it closes the assignment.
type Update struct {
	Request domain.Request
	Input   domain.WriteInput
}

type UpdateHandler struct {
	*support.Service
}

func (s UpdateHandler) Handle(ctx context.Context, cmd Update) (domain.Assignment, error) {
	cmd.Input.StudentNote = content.NFCPtr(cmd.Input.StudentNote)
	updated, err := s.Repo.Update(ctx, cmd.Request, cmd.Input)
	if err != nil {
		return domain.Assignment{}, err
	}
	s.Nudge()
	if updated.MovedFrom != nil {
		s.TellRescheduled(ctx, updated.ID, cmd.Request.ActorID, *updated.MovedFrom, cmd.Input.Now)
	}
	return updated.Assignment, nil
}
