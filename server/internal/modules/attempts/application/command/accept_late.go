package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/access"
)

// AcceptLate lets the late answers to QuestionIDs count on a paper Scope
// reaches, as Actor. The student is told when that changes a mark nothing was
// waiting for, before or after, and the review policy shows it.
type AcceptLate struct {
	AttemptID   string
	Actor       domain.Request
	QuestionIDs []string
	Scope       access.Scope
}

type AcceptLateHandler struct {
	*support.Review
}

func (r AcceptLateHandler) Handle(ctx context.Context, cmd AcceptLate) (domain.Score, error) {
	marked, err := r.Repo.AcceptLate(ctx, cmd.Scope, cmd.AttemptID, cmd.Actor, cmd.QuestionIDs)
	if err != nil {
		return domain.Score{}, err
	}
	if marked.Before != nil && *marked.Before != marked.Earned {
		r.Announcer.TellStudent(ctx, cmd.AttemptID, cmd.Actor.ActorID, support.MarkChanged(*marked.Before, marked.Score))
	}
	return marked.Score, nil
}
