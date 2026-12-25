package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
)

// SendLate hands over the answers a tab could not save before its paper's time
// ran out. The teachers of the paper are told that some were kept, and that the
// paper was handed in when this is what closed it.
type SendLate struct {
	Input domain.LateInput
}

type SendLateHandler struct {
	*support.Service
}

func (s SendLateHandler) Handle(ctx context.Context, cmd SendLate) (domain.LateResult, error) {
	answers := make([]domain.LateSubmission, len(cmd.Input.Answers))
	for i, given := range cmd.Input.Answers {
		given.Answer = given.Composed()
		answers[i] = given
	}
	cmd.Input.Answers = answers
	taken, reached, err := s.Store.TakeLate(ctx, cmd.Input, s.Now())
	if err != nil {
		return domain.LateResult{}, err
	}
	s.Announcer.Announce(ctx, reached)
	return taken, nil
}
