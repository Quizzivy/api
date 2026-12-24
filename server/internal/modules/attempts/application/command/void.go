package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/content"
)

// Void leaves an attempt out of every count and tells the student, without Reason.
type Void struct {
	Request   domain.Request
	AttemptID string
	Reason    string
}

type VoidHandler struct {
	*support.Service
}

func (s VoidHandler) Handle(ctx context.Context, cmd Void) (domain.Attempt, error) {
	attempt, err := s.Store.Void(ctx, cmd.Request, cmd.AttemptID, content.NFC(cmd.Reason), s.Now())
	if err != nil {
		return attempt, err
	}
	s.Announcer.TellStudent(ctx, attempt.ID, cmd.Request.ActorID, support.Voided)
	return attempt, nil
}
