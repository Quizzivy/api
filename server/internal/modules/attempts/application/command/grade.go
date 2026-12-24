package command

import (
	"context"
	"quizzivy/internal/modules/attempts/application/internal/support"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/content"
)

// Grade marks a paper on an assignment Scope reaches, as GraderID, from IP
// and UserAgent for the audit entry. The student of a paper graded already is
// told when that changes its score and the review policy shows it.
type Grade struct {
	AttemptID string
	GraderID  string
	IP        string
	UserAgent string
	Items     []domain.GradeItem
	Scope     access.Scope
}

type GradeHandler struct {
	*support.Review
}

func (r GradeHandler) Handle(ctx context.Context, cmd Grade) (domain.Score, error) {
	items := cmd.Items
	if items != nil {
		items = make([]domain.GradeItem, len(cmd.Items))
		for i, item := range cmd.Items {
			item.Comment = content.NFCPtr(item.Comment)
			items[i] = item
		}
	}
	marked, err := r.Repo.Grade(ctx, cmd.Scope, cmd.AttemptID, domain.Request{ActorID: cmd.GraderID, IP: cmd.IP, UserAgent: cmd.UserAgent}, items)
	if err != nil {
		return domain.Score{}, err
	}
	if marked.Before != nil && *marked.Before != marked.Earned {
		r.Announcer.TellStudent(ctx, cmd.AttemptID, cmd.GraderID, support.MarkChanged(*marked.Before, marked.Score))
	}
	return marked.Score, nil
}
