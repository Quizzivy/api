package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"quizzivy/internal/modules/identity/application/command"
	"quizzivy/internal/modules/identity/domain"
)

// budget is an attempts budget that counts what it is asked.
type budget struct {
	left   int
	spends int
	checks int
}

func (b *budget) Spent() (time.Duration, bool) {
	b.checks++
	return 42 * time.Second, b.left <= 0
}

func (b *budget) Spend() {
	b.spends++
	b.left--
}

// networkStore is the login store, which has signed in from the networks in
// known.
type networkStore struct {
	*policyStore
	known   map[string]bool
	err     error
	lookups int
}

func (s *networkStore) SignedInFrom(_ context.Context, email, network string) (bool, error) {
	s.lookups++
	if s.err != nil {
		return false, s.err
	}
	_, exists := s.byEmail[email]
	return exists && s.known[network], nil
}

const (
	centreNetwork = "203.0.113.40"
	otherNetwork  = "192.0.2.9"
)

func attemptsStore() *networkStore {
	return &networkStore{policyStore: loginStore(), known: map[string]bool{centreNetwork: true}}
}

func withAttempts(login command.Login, account, atAddress *budget, network string) command.Login {
	login.Attempts = command.Attempts{Account: account, AtAddress: atAddress, Network: network}
	return login
}

func TestEveryFailedSignInSpendsTheAccountsBudgetAndNothingElseDoes(t *testing.T) {
	app := policyApp(t, attemptsStore(), policyOf(openPolicy()))
	for i, attempt := range loginAttempts {
		account, atAddress := &budget{left: 20}, &budget{left: 20}
		_, err := app.Commands.Login.Handle(context.Background(), withAttempts(attempt.login, account, atAddress, otherNetwork))
		want := 1
		if i == 0 {
			want = 0
		}
		if account.spends != want {
			t.Errorf("%s (%v): the account's budget was spent %d times, want %d", attempt.name, err, account.spends, want)
		}
		if atAddress.spends != 0 || atAddress.checks != 0 {
			t.Errorf("%s: the budget at the address was used while the account's had attempts left", attempt.name)
		}
	}
}

func TestPasswordSignInOffNeitherChecksNorSpendsTheBudget(t *testing.T) {
	store := attemptsStore()
	app := policyApp(t, store, policyOf(policyWith(passwordOff)))
	account := &budget{left: 0}
	_, err := app.Commands.Login.Handle(context.Background(), withAttempts(loginAttempts[1].login, account, &budget{}, otherNetwork))
	if !errors.Is(err, domain.ErrPasswordSignInDisabled) {
		t.Fatalf("error = %v, want ErrPasswordSignInDisabled before the budget", err)
	}
	if account.checks != 0 || account.spends != 0 || store.lookups != 0 {
		t.Errorf("the budget was checked %d and spent %d times, the networks looked up %d times; want none", account.checks, account.spends, store.lookups)
	}
}

func TestASpentAccountIsRefusedFromANewNetworkBeforeThePasswordIsLookedAt(t *testing.T) {
	for _, attempt := range loginAttempts {
		t.Run(attempt.name, func(t *testing.T) {
			store := attemptsStore()
			app := policyApp(t, store, policyOf(openPolicy()))
			account, atAddress := &budget{left: 0}, &budget{left: 20}

			_, err := app.Commands.Login.Handle(context.Background(), withAttempts(attempt.login, account, atAddress, otherNetwork))
			throttled, ok := errors.AsType[*domain.SignInThrottledError](err)
			if !ok {
				t.Fatalf("error = %v, want *SignInThrottledError", err)
			}
			if throttled.RetryAfter != 42*time.Second {
				t.Errorf("RetryAfter = %v, want the budget's own wait", throttled.RetryAfter)
			}
			if store.called("FindUserByEmail") {
				t.Error("the account was looked up, so its password could be checked")
			}
			if store.lookups != 1 {
				t.Errorf("the networks were looked up %d times, want once, for an account and for no account alike", store.lookups)
			}
			if account.spends != 0 || atAddress.spends != 0 || atAddress.checks != 0 {
				t.Error("a refused sign-in spent a budget, or checked the one at a network the account has not signed in from")
			}
		})
	}
}

func TestASpentAccountStillSignsInFromItsOwnNetworkOnItsOwnBudget(t *testing.T) {
	store := attemptsStore()
	app := policyApp(t, store, policyOf(openPolicy()))
	ctx := context.Background()
	account, atAddress := &budget{left: 0}, &budget{left: 2}

	if _, err := app.Commands.Login.Handle(ctx, withAttempts(loginAttempts[1].login, account, atAddress, centreNetwork)); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("a wrong password from the centre: error = %v, want ErrInvalidCredentials", err)
	}
	if atAddress.spends != 1 || account.spends != 0 {
		t.Errorf("spent the centre's budget %d times and the account's %d; want the centre's once", atAddress.spends, account.spends)
	}
	session, err := app.Commands.Login.Handle(ctx, withAttempts(loginAttempts[0].login, account, atAddress, centreNetwork))
	if err != nil || session.AccessToken == "" {
		t.Fatalf("the right password from the centre: %v", err)
	}
	if atAddress.spends != 1 {
		t.Errorf("the right password spent the centre's budget")
	}

	atAddress.left = 0
	if _, err := app.Commands.Login.Handle(ctx, withAttempts(loginAttempts[0].login, account, atAddress, centreNetwork)); !isThrottled(err) {
		t.Errorf("the centre's own budget spent too: error = %v, want *SignInThrottledError", err)
	}
}

func TestNoBudgetLimitsNothing(t *testing.T) {
	app := policyApp(t, attemptsStore(), policyOf(openPolicy()))
	for range 3 {
		if _, err := app.Commands.Login.Handle(context.Background(), loginAttempts[1].login); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("error = %v, want ErrInvalidCredentials", err)
		}
	}
}

func TestANetworkLookupThatFailsFailsTheSignInAsItself(t *testing.T) {
	store := attemptsStore()
	store.err = errors.New("the database went away")
	app := policyApp(t, store, policyOf(openPolicy()))

	_, err := app.Commands.Login.Handle(context.Background(), withAttempts(loginAttempts[0].login, &budget{}, &budget{left: 20}, centreNetwork))
	if !errors.Is(err, store.err) || isThrottled(err) || errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("error = %v, want the lookup's own failure", err)
	}
}

func isThrottled(err error) bool {
	_, ok := errors.AsType[*domain.SignInThrottledError](err)
	return ok
}
