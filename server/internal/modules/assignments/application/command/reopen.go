package command

import (
	"context"
	"quizzivy/internal/modules/assignments/application/internal/support"
	"quizzivy/internal/modules/assignments/domain"
	"time"
)

// Reopen opens a closed assignment again until ClosesAt, and tells its students
// who have not handed in. They are not told Reason.
type Reopen struct {
	Request  domain.Request
	ClosesAt time.Time
	Reason   string
	Now      time.Time
}

type ReopenHandler struct {
	*support.Service
}

func (s ReopenHandler) Handle(ctx context.Context, cmd Reopen) (domain.Assignment, error) {
	reopened, err := s.Repo.Reopen(ctx, cmd.Request, cmd.ClosesAt, cmd.Reason, cmd.Now)
	if err != nil {
		return reopened, err
	}
	s.Nudge()
	s.TellReopened(ctx, reopened.ID, cmd.Request.ActorID, cmd.Now)
	return reopened, nil
}
