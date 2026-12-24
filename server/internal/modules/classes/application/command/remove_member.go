package command

import (
	"context"
	"quizzivy/internal/modules/classes/application/internal/support"
	"quizzivy/internal/modules/classes/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
	"quizzivy/internal/shared/opt"
)

// RemoveMember takes a student out of a class, and tells one who was in it.
type RemoveMember struct {
	ClassID string
	UserID  string
	Actor   actor.Actor
}

type RemoveMemberHandler struct {
	*support.Service
}

func (s RemoveMemberHandler) Handle(ctx context.Context, cmd RemoveMember) (cqrs.Nothing, error) {
	if _, err := s.Repo.Get(ctx, access.Scope{UserID: cmd.Actor.ID, All: cmd.Actor.Scope.All}, cmd.ClassID); err != nil {
		return cqrs.Nothing{}, err
	}
	removed, err := s.Repo.RemoveMember(ctx, domain.RemoveMemberInput{
		ClassID: cmd.ClassID, UserID: cmd.UserID, ActorUserID: cmd.Actor.ID, All: cmd.Actor.Scope.All,
		Now: s.Now(), IP: opt.String(cmd.Actor.IP), UserAgent: opt.String(cmd.Actor.UserAgent),
	})
	if err != nil {
		return cqrs.Nothing{}, err
	}
	if removed {
		s.TellRemoved(ctx, cmd.ClassID, cmd.UserID, cmd.Actor.ID)
	}
	return cqrs.Nothing{}, nil
}
