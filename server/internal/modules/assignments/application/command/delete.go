package command

import (
	"context"
	"quizzivy/internal/modules/assignments/application/internal/support"
	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/cqrs"
	"time"
)

// Delete removes a draft or closed assignment nobody sat, and tells the students
// of one that had opened.
type Delete struct {
	Request domain.Request
	Now     time.Time
}
type DeleteHandler struct{ *support.Service }

func (s DeleteHandler) Handle(ctx context.Context, cmd Delete) (cqrs.Nothing, error) {
	tell, err := s.Repo.Delete(ctx, cmd.Request, cmd.Now)
	if err != nil {
		return cqrs.Nothing{}, err
	}
	s.TellDeleted(ctx, cmd.Request.ID, tell)
	return cqrs.Nothing{}, nil
}
