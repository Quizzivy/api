package command

import (
	"context"
	"quizzivy/internal/modules/classes/application/internal/support"
	"quizzivy/internal/modules/classes/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/opt"
)

// AddMember puts a student in a class, and tells one who was not in it yet.
type AddMember struct {
	ClassID string
	UserID  string
	Actor   actor.Actor
}

type AddMemberHandler struct {
	*support.Service
}

func (s AddMemberHandler) Handle(ctx context.Context, cmd AddMember) (domain.Member, error) {
	added, err := s.Repo.AddMember(ctx, domain.AddMemberInput{
		ClassID: cmd.ClassID, UserID: cmd.UserID, ActorUserID: cmd.Actor.ID, All: cmd.Actor.Scope.All,
		Now: s.Now(), IP: opt.String(cmd.Actor.IP), UserAgent: opt.String(cmd.Actor.UserAgent),
	})
	if err != nil {
		return domain.Member{}, err
	}
	if added.New {
		s.TellAdded(ctx, cmd.ClassID, cmd.UserID, cmd.Actor.ID)
	}
	members := []domain.Member{added.Member}
	if err := s.AttachStats(ctx, access.Scope{UserID: cmd.Actor.ID, All: cmd.Actor.Scope.All}, members); err != nil {
		return domain.Member{}, err
	}
	return members[0], nil
}
