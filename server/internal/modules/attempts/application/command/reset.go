package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/content"
)

// Reset voids an attempt so the student may take another, and tells them, without
// Reason.
type Reset struct {
	Request   domain.Request
	AttemptID string
	Reason    string
}

type ResetHandler struct {
	*support.Service
}

func (s ResetHandler) Handle(ctx context.Context, cmd Reset) (domain.Attempt, error) {
	attempt, err := s.Store.Reset(ctx, cmd.Request, cmd.AttemptID, content.NFC(cmd.Reason), s.Now())
	if err != nil {
		return attempt, err
	}
	s.Announcer.TellStudent(ctx, attempt.ID, cmd.Request.ActorID, support.Reset)
	return attempt, nil
}
