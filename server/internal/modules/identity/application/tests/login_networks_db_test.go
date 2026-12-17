//go:build integration

package application_test

import (
	"context"
	"strings"
	"testing"

	"quizzivy/internal/modules/identity/application/command"
	"quizzivy/internal/modules/identity/repositories"
	"quizzivy/internal/platform/db"
)

// SignedInFrom is what lets an account's owner sign in from where they have
// before while its budget of failed sign-ins is spent elsewhere: these ask it
// of sessions stored by a real sign-in.
func TestSignedInFromKnowsTheNetworksOfTheAccountsSessions(t *testing.T) {
	pool := newPool(t)
	svc := newService(t, pool)
	users := repositories.NewUsers(db.NewContext(pool))
	ctx := context.Background()
	_, email := makeUser(t, pool, admin)
	_, other := makeUser(t, pool, admin)

	for _, ip := range []string{"203.0.113.40", "2001:db8:5:6::10"} {
		if _, err := svc.Commands.Login.Handle(ctx, command.Login{Email: email, Password: testPassword, IP: ip, UserAgent: "test"}); err != nil {
			t.Fatalf("sign in from %s: %v", ip, err)
		}
	}

	for _, tc := range []struct {
		email, network string
		want           bool
	}{
		{email, "203.0.113.40", true},
		{strings.ToUpper(email), "203.0.113.40", true},
		{email, "203.0.113.41", false},
		{email, "203.0.113.0/24", true},
		{email, "2001:db8:5:6::/64", true},
		{email, "2001:db8:5:6:ffff::1", false},
		{email, "2001:db8:5:7::/64", false},
		{other, "203.0.113.40", false},
		{"nobody-" + email, "203.0.113.40", false},
		{email, "not a network", false},
		{email, "", false},
	} {
		got, err := users.SignedInFrom(ctx, tc.email, tc.network)
		if err != nil {
			t.Fatalf("SignedInFrom(%q, %q): %v", tc.email, tc.network, err)
		}
		if got != tc.want {
			t.Errorf("SignedInFrom(%q, %q) = %v, want %v", tc.email, tc.network, got, tc.want)
		}
	}
}
