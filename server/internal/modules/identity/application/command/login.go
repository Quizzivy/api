package command

import (
	"context"
	"errors"
	"fmt"
	"quizzivy/internal/modules/identity/application/internal/support"
	"quizzivy/internal/modules/identity/application/model"
	"quizzivy/internal/modules/identity/domain"
	"quizzivy/internal/shared/access"
	"time"
)

// Login verifies a password and mints a session.
type Login struct {
	Email     string
	Password  string
	Audience  access.Audience
	UserAgent string
	IP        string
	GeoLabel  string
	Attempts  Attempts
}

// Attempts is a sign-in's budget of failed attempts, as the rate limiter hands
// it over (ratelimit.FailureBudget is an AttemptBudget). The zero value limits
// nothing.
type Attempts struct {
	// Account is the account's budget, which every failed sign-in to it spends.
	Account AttemptBudget
	// AtAddress is the account's budget at the client's network alone. Once
	// Account is spent, it is the one a sign-in from a network the account has
	// signed in from before checks and spends, so the account's owner can
	// still sign in from where they usually do while someone elsewhere keeps
	// failing.
	AtAddress AttemptBudget
	// Network is the client's network, a ratelimit.Network.
	Network string
}

// AttemptBudget is a budget of failed attempts.
type AttemptBudget interface {
	// Spent reports whether no attempt is left, and how long until one is.
	Spent() (time.Duration, bool)
	// Spend records one failed attempt.
	Spend()
}

type LoginHandler struct {
	*support.Service
}

// Handle fails with domain.ErrPasswordSignInDisabled, before looking at the email or the password, while the centre has turned password sign-in off, with *domain.SignInThrottledError, before looking at the password, when the attempts budget it would spend is spent, and with domain.ErrWrongHost, once the password has been verified, for an account that does not belong at cmd.Audience. Every domain.ErrInvalidCredentials spends one attempt.
func (s LoginHandler) Handle(ctx context.Context, cmd Login) (model.Session, error) {
	policy, err := s.SignInPolicy(ctx)
	if err != nil {
		return model.Session{}, fmt.Errorf("read the sign-in policy: %w", err)
	}
	if !policy.Password {
		return model.Session{}, domain.ErrPasswordSignInDisabled
	}
	budget, err := s.attemptBudget(ctx, cmd)
	if err != nil {
		return model.Session{}, err
	}
	session, err := s.signIn(ctx, cmd)
	if budget != nil && errors.Is(err, domain.ErrInvalidCredentials) {
		budget.Spend()
	}
	return session, err
}

// attemptBudget picks the budget a failed sign-in spends: the account's, or,
// once that is spent, the account's own at a network it has signed in from
// before. It fails with *domain.SignInThrottledError when the one it would
// pick has no attempt left. An email no account has is refused as an account
// that has never signed in from the network is, after the same lookup.
func (s LoginHandler) attemptBudget(ctx context.Context, cmd Login) (AttemptBudget, error) {
	account := cmd.Attempts.Account
	if account == nil {
		return nil, nil
	}
	retry, spent := account.Spent()
	if !spent {
		return account, nil
	}
	atAddress := cmd.Attempts.AtAddress
	if atAddress == nil {
		return nil, &domain.SignInThrottledError{RetryAfter: retry}
	}
	known, err := s.Users.SignedInFrom(ctx, cmd.Email, cmd.Attempts.Network)
	if err != nil {
		return nil, fmt.Errorf("look up where the account has signed in from: %w", err)
	}
	if !known {
		return nil, &domain.SignInThrottledError{RetryAfter: retry}
	}
	if retry, spent := atAddress.Spent(); spent {
		return nil, &domain.SignInThrottledError{RetryAfter: retry}
	}
	return atAddress, nil
}

func (s LoginHandler) signIn(ctx context.Context, cmd Login) (model.Session, error) {
	user, err := s.Users.FindUserByEmail(ctx, cmd.Email)
	switch {
	case errors.Is(err, domain.ErrUserNotFound):
		domain.Passwords.BurnTime(ctx, cmd.Password)
		return model.Session{}, domain.ErrInvalidCredentials
	case err != nil:
		return model.Session{}, fmt.Errorf("look up user: %w", err)
	}

	if !user.HasPassword() {
		domain.Passwords.BurnTime(ctx, cmd.Password)
		return model.Session{}, domain.ErrInvalidCredentials
	}

	ok, err := domain.Passwords.Verify(ctx, cmd.Password, *user.PasswordHash)
	if err != nil {
		return model.Session{}, fmt.Errorf("verify password for %s: %w", user.ID, err)
	}
	if !ok {
		return model.Session{}, domain.ErrInvalidCredentials
	}

	if user.Disabled() {
		return model.Session{}, domain.ErrInvalidCredentials
	}

	session, err := s.IssueSession(ctx, user, support.Origin{Audience: cmd.Audience, UserAgent: cmd.UserAgent, IP: cmd.IP, GeoLabel: cmd.GeoLabel}, domain.SignInPassword)
	if errors.Is(err, domain.ErrAccountChanged) {
		return model.Session{}, domain.ErrInvalidCredentials
	}
	return session, err
}
