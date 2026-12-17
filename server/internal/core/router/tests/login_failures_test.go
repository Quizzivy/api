package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"quizzivy/internal/core/router"
	"quizzivy/internal/modules/identity/application"
	"quizzivy/internal/modules/identity/domain"
	identityhttp "quizzivy/internal/modules/identity/http"
	"quizzivy/internal/shared/access"
)

// The login's perEmail budget counts failed sign-ins (router.RateLimits), and
// these tests run the whole chain that spends it: the rate limiter hands the
// budget to the handler, the sign-in checks the password against a store of
// one account, and spends the budget when the check fails.

const (
	ownerEmail    = "co.an@example.com"
	ownerPassword = "mật-khẩu-của-cô-An-1"
	hourlyBudget  = 20
)

var ownerHash = sync.OnceValue(func() string {
	hash, err := domain.Passwords.Hash(context.Background(), ownerPassword)
	if err != nil {
		panic(err)
	}
	return hash
})

// oneAccount is a store holding one account with a password, which has signed
// in before from the networks in signedInFrom.
type oneAccount struct {
	domain.Users
	user         domain.User
	signedInFrom map[string]bool

	mu     sync.Mutex
	lookup []string
}

func accountOf(email string, networks ...string) *oneAccount {
	hash := ownerHash()
	known := map[string]bool{}
	for _, network := range networks {
		known[network] = true
	}
	return &oneAccount{
		user:         domain.User{ID: "01935000-0000-7000-8000-0000000000c1", Email: email, FullName: "Nguyễn Thị An", PasswordHash: &hash},
		signedInFrom: known,
	}
}

func (s *oneAccount) FindUserByEmail(_ context.Context, email string) (domain.User, error) {
	if strings.EqualFold(email, s.user.Email) {
		return s.user, nil
	}
	return domain.User{}, domain.ErrUserNotFound
}

func (s *oneAccount) SignedInFrom(_ context.Context, email, network string) (bool, error) {
	s.mu.Lock()
	s.lookup = append(s.lookup, network)
	s.mu.Unlock()
	return strings.EqualFold(email, s.user.Email) && s.signedInFrom[network], nil
}

func (s *oneAccount) CreateRefreshToken(context.Context, domain.RefreshTokenRecord, domain.SessionBasis) error {
	return nil
}

func (s *oneAccount) StampSignIn(context.Context, string, domain.SignInMethod, time.Time) error {
	return nil
}

type everyoneIsSomeone struct{}

func (everyoneIsSomeone) Forget(string) {}

func (everyoneIsSomeone) Resolve(_ context.Context, userID string) (access.Principal, error) {
	return access.Principal{UserID: userID}, nil
}

func signInRouter(t *testing.T, store domain.Users) http.Handler {
	t.Helper()
	app := application.New(store, testIssuer(t), time.Hour, nil, nil)
	app.SetPrincipals(everyoneIsSomeone{})
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := router.New(router.Deps{
		Principals: newFakePrincipals(),
		DB:         fakeDB{},
		Tokens:     testIssuer(t),
		Modules:    router.Modules{Identity: identityhttp.NewIdentity(app, time.Hour, true, nil)},
	}, logger, []string{allowedOrigin}, "")
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	return h
}

func signInFrom(t *testing.T, h http.Handler, address, email, password string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"email": email, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	if strings.Contains(address, ":") {
		req.RemoteAddr = "[" + address + "]:40000"
	} else {
		req.RemoteAddr = address + ":40000"
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// spendTheAccountsBudget fails the account's hourly budget of sign-ins, each
// from an address of its own, so no per-address bucket is what refuses.
func spendTheAccountsBudget(t *testing.T, h http.Handler, email string) {
	t.Helper()
	for i := range hourlyBudget {
		address := fmt.Sprintf("198.51.100.%d", i+1)
		if rec := signInFrom(t, h, address, email, "not-the-password-1"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d, from %s: %d, want 401 within the budget of %d", i+1, address, rec.Code, hourlyBudget)
		}
	}
}

func assertThrottled(t *testing.T, rec *httptest.ResponseRecorder, what string) envelope {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("%s: %d, want 429", what, rec.Code)
	}
	if seconds, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || seconds < 1 {
		t.Errorf("%s: Retry-After = %q, want whole seconds of at least 1", what, rec.Header().Get("Retry-After"))
	}
	body := errorEnvelope(t, rec)
	if body.Code != "RATE_LIMITED" {
		t.Errorf("%s: code %q, want RATE_LIMITED", what, body.Code)
	}
	return body
}

func TestRequestsThatNeverReachThePasswordSpendNothing(t *testing.T) {
	h := signInRouter(t, accountOf(ownerEmail))
	for i := range 3 * hourlyBudget {
		address := fmt.Sprintf("198.51.100.%d", i+1)
		if rec := signInFrom(t, h, address, ownerEmail, "short"); rec.Code != http.StatusBadRequest {
			t.Fatalf("a password under eight characters, %d: %d, want 400", i+1, rec.Code)
		}
	}
	if rec := signInFrom(t, h, "203.0.113.7", ownerEmail, ownerPassword); rec.Code != http.StatusOK {
		t.Fatalf("the owner's sign-in after %d refused bodies: %d, want 200: a body that is never checked spent the account's budget", 3*hourlyBudget, rec.Code)
	}
}

func TestASignInThatSucceedsSpendsNothing(t *testing.T) {
	h := signInRouter(t, accountOf(ownerEmail))
	for i := range hourlyBudget + 5 {
		address := fmt.Sprintf("198.51.100.%d", i+1)
		if rec := signInFrom(t, h, address, ownerEmail, ownerPassword); rec.Code != http.StatusOK {
			t.Fatalf("sign-in %d with the right password: %d, want 200", i+1, rec.Code)
		}
	}
}

func TestASpentAccountRefusesAnAddressItHasNotSignedInFromEvenWithThePassword(t *testing.T) {
	store := accountOf(ownerEmail)
	h := signInRouter(t, store)
	spendTheAccountsBudget(t, h, ownerEmail)

	assertThrottled(t, signInFrom(t, h, "192.0.2.50", ownerEmail, ownerPassword), "the right password from a new address after the budget is spent")
	assertThrottled(t, signInFrom(t, h, "192.0.2.51", ownerEmail, "not-the-password-1"), "a wrong password from a new address after the budget is spent")
	if got := len(store.lookup); got != 2 {
		t.Errorf("the networks were looked up %d times, want once for each refused sign-in", got)
	}
}

func TestTheOwnerStillSignsInFromWhereTheyHaveBefore(t *testing.T) {
	const centre = "203.0.113.40"
	h := signInRouter(t, accountOf(ownerEmail, centre))
	spendTheAccountsBudget(t, h, ownerEmail)

	if rec := signInFrom(t, h, centre, ownerEmail, "still-not-it-1"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("a wrong password from the centre after the budget is spent elsewhere: %d, want 401: the centre keeps a budget of its own", rec.Code)
	}
	if rec := signInFrom(t, h, centre, ownerEmail, ownerPassword); rec.Code != http.StatusOK {
		t.Fatalf("the owner at the centre after the budget is spent elsewhere: %d, want 200", rec.Code)
	}
	assertThrottled(t, signInFrom(t, h, "192.0.2.60", ownerEmail, ownerPassword), "the right password from a new address meanwhile")
}

func TestAnIPv6ClientIsKnownByItsSlash64(t *testing.T) {
	h := signInRouter(t, accountOf(ownerEmail, "2001:db8:5:6::/64"))
	spendTheAccountsBudget(t, h, ownerEmail)

	if rec := signInFrom(t, h, "2001:db8:5:6:aaaa::9", ownerEmail, ownerPassword); rec.Code != http.StatusOK {
		t.Fatalf("the owner at another address of a /64 they have signed in from: %d, want 200", rec.Code)
	}
	assertThrottled(t, signInFrom(t, h, "2001:db8:5:7::9", ownerEmail, ownerPassword), "the right password from the next /64")
}

func TestAnEmailNoAccountHasIsRefusedAsAnAccountIs(t *testing.T) {
	const stranger = "khong.co@example.com"
	store := accountOf(ownerEmail)
	h := signInRouter(t, store)
	spendTheAccountsBudget(t, h, ownerEmail)
	spendTheAccountsBudget(t, h, stranger)

	account := assertThrottled(t, signInFrom(t, h, "192.0.2.70", ownerEmail, "not-the-password-1"), "the account, spent")
	missing := assertThrottled(t, signInFrom(t, h, "192.0.2.71", stranger, "not-the-password-1"), "an email no account has, spent")
	if a, b := account.Message, missing.Message; a != b {
		t.Errorf("message %q for the account, %q for no account: the refusal tells them apart", a, b)
	}
	if got := len(store.lookup); got != 2 {
		t.Errorf("the networks were looked up %d times, want once for each, the missing account too", got)
	}
}

func TestAnotherAccountKeepsItsOwnBudget(t *testing.T) {
	h := signInRouter(t, accountOf(ownerEmail))
	spendTheAccountsBudget(t, h, "binh@example.com")

	if rec := signInFrom(t, h, "192.0.2.80", ownerEmail, ownerPassword); rec.Code != http.StatusOK {
		t.Fatalf("the owner after another account's budget is spent: %d, want 200", rec.Code)
	}
}
