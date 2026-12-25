package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/content"
)

// Extend gives a student Minutes more on a live attempt and tells them, without
// Reason.
type Extend struct {
	Request   domain.Request
	AttemptID string
	Minutes   int
	Reason    string
}

type ExtendHandler struct {
	*support.Service
}

func (s ExtendHandler) Handle(ctx context.Context, cmd Extend) (domain.Attempt, error) {
	attempt, err := s.Store.Extend(ctx, cmd.Request, cmd.AttemptID, cmd.Minutes, content.NFC(cmd.Reason), s.Now())
	if err != nil {
		return attempt, err
	}
	s.Announcer.TellStudent(ctx, attempt.ID, cmd.Request.ActorID, support.MoreTime(cmd.Minutes))
	return attempt, nil
}
