package httpx_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"quizzivy/internal/platform/httpx"
	"quizzivy/internal/platform/ratelimit"
)

func limitedLogin(reg *ratelimit.Registry, bodies *[]string) http.Handler {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		*bodies = append(*bodies, string(body))
		w.WriteHeader(http.StatusNoContent)
	})
	return httpx.RateLimit(reg, ratelimit.ClientIP(""))(next)
}

func login(h http.Handler, ip, email string) int {
	r := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":"`+email+`","password":"x"}`))
	r.Pattern = "POST /auth/login"
	r.RemoteAddr = ip + ":1234"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec.Code
}

func TestEveryKeyedBucketIsConsultedAndTheHandlerKeepsTheBody(t *testing.T) {
	reg := ratelimit.NewRegistry()
	email := ratelimit.JSONFieldKey("email", 4096, 254)
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(100)).
		WithKey("perAddressAndEmail", ratelimit.Compose(ratelimit.Address, email), 100, ratelimit.PerMinute(2)).
		WithKey("perEmail", email, 100, ratelimit.PerMinute(3))
	var bodies []string
	h := limitedLogin(reg, &bodies)

	for i, ip := range []string{"198.51.100.1", "198.51.100.1"} {
		if got := login(h, ip, "an@example.com"); got != http.StatusNoContent {
			t.Fatalf("login %d: %d", i+1, got)
		}
	}
	if got := login(h, "198.51.100.1", "an@example.com"); got != http.StatusTooManyRequests {
		t.Errorf("the third login for one email from one address: %d, want the address-and-email bucket's 429", got)
	}
	if got := login(h, "198.51.100.2", "an@example.com"); got != http.StatusNoContent {
		t.Errorf("the same email from another address: %d, want it through", got)
	}
	if got := login(h, "198.51.100.3", "an@example.com"); got != http.StatusTooManyRequests {
		t.Errorf("the fourth login for one email across addresses: %d, want the per-email bucket's 429", got)
	}
	if got := login(h, "198.51.100.1", "binh@example.com"); got != http.StatusNoContent {
		t.Errorf("another email from the first address: %d, want it through", got)
	}
	for _, body := range bodies {
		if !strings.Contains(body, `"password":"x"`) {
			t.Errorf("the handler read %q: a body key consumed the body", body)
		}
	}
}

func TestAnEmptyKeySkipsItsBucket(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(100)).
		WithKey("perEmail", ratelimit.JSONFieldKey("email", 4096, 254), 100, ratelimit.PerMinute(1))
	var bodies []string
	h := limitedLogin(reg, &bodies)
	for i := range 3 {
		r := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"password":"x"}`))
		r.Pattern = "POST /auth/login"
		r.RemoteAddr = "198.51.100.9:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("a body with no email, request %d: %d, want the per-email bucket skipped", i+1, rec.Code)
		}
	}
}

func TestARefusalHookRunsOnlyOnARefusedRequestAndBeforeTheAnswer(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(1))
	hook := func(w http.ResponseWriter, _ *http.Request) { w.Header().Add("X-Refused", "yes") }
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := httpx.RateLimit(reg, ratelimit.ClientIP(""), hook)(next)
	attempt := func() *http.Response {
		r := httptest.NewRequest(http.MethodPost, "/auth/login", nil)
		r.Pattern = "POST /auth/login"
		r.RemoteAddr = "198.51.100.20:1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec.Result()
	}

	through := attempt()
	if through.StatusCode != http.StatusNoContent {
		t.Fatalf("the first request: %d, want it through", through.StatusCode)
	}
	if got := through.Header.Values("X-Refused"); len(got) != 0 {
		t.Errorf("X-Refused %v on a request that was let through, want the hook not to run", got)
	}

	refused := attempt()
	if refused.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("the second request: %d, want 429", refused.StatusCode)
	}
	if got := refused.Header.Get("X-Refused"); got != "yes" {
		t.Errorf("X-Refused = %q on the 429, want yes: the hook runs before the answer is written", got)
	}
	if refused.Header.Get("Retry-After") == "" {
		t.Error("the 429 carries no Retry-After")
	}
}

func TestAFailureBucketRefusesNothingAndHandsTheHandlerItsBudget(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(100)).
		WithFailureKey("perEmail", ratelimit.JSONFieldKey("email", 4096, 254), 100, ratelimit.PerMinute(2))
	var spent []bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		budget, ok := ratelimit.FailureBudgetFrom(r.Context(), "perEmail")
		if !ok {
			t.Fatal("the handler was handed no budget for perEmail")
		}
		_, out := budget.Spent()
		spent = append(spent, out)
		budget.Spend()
		w.WriteHeader(http.StatusUnauthorized)
	})
	h := httpx.RateLimit(reg, ratelimit.ClientIP(""))(next)

	for i := range 4 {
		if got := login(h, "198.51.100.1", "an@example.com"); got != http.StatusUnauthorized {
			t.Fatalf("failure %d: %d, want it handed to the handler: a failure bucket refuses nothing itself", i+1, got)
		}
	}
	if want := []bool{false, false, true, true}; !slices.Equal(spent, want) {
		t.Errorf("the handler saw the budget spent %v, want %v", spent, want)
	}
}

func TestAFailureBudgetAtAnAddressIsKeptApart(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(100)).
		WithFailureKey("perEmail", ratelimit.JSONFieldKey("email", 4096, 254), 100, ratelimit.PerMinute(1))
	var account, atAddress []bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		budget, _ := ratelimit.FailureBudgetFrom(r.Context(), "perEmail")
		_, a := budget.Spent()
		_, b := budget.AtAddress().Spent()
		account, atAddress = append(account, a), append(atAddress, b)
		budget.Spend()
		w.WriteHeader(http.StatusUnauthorized)
	})
	h := httpx.RateLimit(reg, ratelimit.ClientIP(""))(next)

	login(h, "198.51.100.1", "an@example.com")
	login(h, "198.51.100.1", "an@example.com")
	if !account[1] || atAddress[1] {
		t.Errorf("after one failure: account spent %v, at the address spent %v; want the account's spent and the address's untouched", account[1], atAddress[1])
	}
}

func TestOneSlash64SharesOneAddressBudget(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(2))
	var bodies []string
	h := limitedLogin(reg, &bodies)
	for _, ip := range []string{"[2001:db8:7:8::1]", "[2001:db8:7:8:ffff::2]"} {
		if got := login(h, ip, "an@example.com"); got != http.StatusNoContent {
			t.Fatalf("%s: %d, want it through", ip, got)
		}
	}
	if got := login(h, "[2001:db8:7:8::3]", "an@example.com"); got != http.StatusTooManyRequests {
		t.Errorf("a third address of the same /64: %d, want 429 from the one budget the /64 has", got)
	}
	if got := login(h, "[2001:db8:7:9::1]", "an@example.com"); got != http.StatusNoContent {
		t.Errorf("the next /64: %d, want a budget of its own", got)
	}
}

func TestARefusalIsLoggedWithItsBucketAndADigestOfItsKey(t *testing.T) {
	reg := ratelimit.NewRegistry()
	reg.Add("POST /auth/login", 100, ratelimit.PerMinute(100)).
		WithKey("perEmail", ratelimit.JSONFieldKey("email", 4096, 254), 100, ratelimit.PerMinute(1))
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	var bodies []string
	h := httpx.Logging(logger)(limitedLogin(reg, &bodies))

	login(h, "198.51.100.30", "an@example.com")
	logs.Reset()
	if got := login(h, "198.51.100.30", "an@example.com"); got != http.StatusTooManyRequests {
		t.Fatalf("the second login: %d, want 429", got)
	}

	var line map[string]any
	if err := json.Unmarshal(logs.Bytes(), &line); err != nil {
		t.Fatalf("the refusal's log line %q is not one JSON object: %v", logs.String(), err)
	}
	for field, want := range map[string]any{
		"level":      "WARN",
		"status":     float64(http.StatusTooManyRequests),
		"limited_by": "perEmail",
		"limit_key":  httpx.KeyDigest("an@example.com"),
		"client_ip":  "198.51.100.30",
	} {
		if line[field] != want {
			t.Errorf("log field %s = %v, want %v", field, line[field], want)
		}
	}
	if strings.Contains(logs.String(), "an@example.com") {
		t.Errorf("the log names the email: %s", logs.String())
	}
}
