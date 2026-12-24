package router_test

import (
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"quizzivy/internal/core/router"
	identitytoken "quizzivy/internal/modules/identity/application/token"
	"quizzivy/internal/platform/ratelimit"
)

// T-R11.10 (the old T-5.2): every operation in RateLimits() and in
// PrincipalRateLimits() is driven through the whole router past each of its
// windows, on a clock the test moves. The walk is over the registries, which
// other tests hold to api/openapi.yaml, so a limit added later is driven by
// this suite without anyone adding a case; a bucket keyed by something the
// suite cannot send fails it.

// clientIPHeader is the header production names in CLIENT_IP_HEADER. Every
// request here comes from one peer address, as every request there comes from
// the proxy, and only this header tells clients apart.
const (
	clientIPHeader = "CF-Connecting-IP"
	proxyPeer      = "192.0.2.10:40000"
	joinCodeSent   = "K7M3-P9QR"
)

type limitWorld struct {
	t       *testing.T
	handler http.Handler
	issuer  *identitytoken.Issuer
	tokens  map[string]string
	now     time.Time
}

func newLimitWorld(t *testing.T) *limitWorld {
	t.Helper()
	w := &limitWorld{t: t, issuer: testIssuer(t), tokens: map[string]string{}, now: time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)}
	handler, err := router.New(router.Deps{
		Principals:     rolePrincipals(),
		DB:             fakeDB{},
		Tokens:         w.issuer,
		RateLimitClock: func() time.Time { return w.now },
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), []string{"https://app.quizzivy.com"}, clientIPHeader)
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	w.handler = handler
	return w
}

type limitedCall struct {
	method, path, address, user, body string
}

func (w *limitWorld) send(c limitedCall) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
	req.RemoteAddr = proxyPeer
	req.Header.Set(clientIPHeader, c.address)
	if c.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.user != "" {
		if w.tokens[c.user] == "" {
			token, err := w.issuer.Issue(c.user, 0)
			if err != nil {
				w.t.Fatal(err)
			}
			w.tokens[c.user] = token
		}
		req.Header.Set("Authorization", "Bearer "+w.tokens[c.user])
	}
	rec := httptest.NewRecorder()
	w.handler.ServeHTTP(rec, req)
	return rec
}

// driven is one window of one bucket: the calls that spend it, and how fast.
type driven struct {
	name string
	// rule is the window under test. The clock moves by pace before each
	// call, the least that keeps every shorter window of the bucket from
	// refusing first, so the refusal seen is this rule's.
	rule ratelimit.Rule
	pace time.Duration
	call func(i int) limitedCall
}

// windowsOf lists rules as the windows to drive, shortest first.
func windowsOf(name string, rules []ratelimit.Rule, call func(i int) limitedCall) []driven {
	out := make([]driven, 0, len(rules))
	var pace time.Duration
	for _, rule := range sortedRules(rules) {
		out = append(out, driven{name: fmt.Sprintf("%s %d per %s", name, rule.Burst, rule.Window), rule: rule, pace: pace, call: call})
		pace = max(pace, rule.Window/time.Duration(rule.Burst)+time.Millisecond)
	}
	return out
}

// drive spends d's window and checks the refusal and what follows it. It
// first moves the clock past the longest window there is, so every bucket is
// full again whatever an earlier drive spent. A token bucket refills while it
// is spent, so past pace zero the refusal comes after more calls than the
// burst: spent/(1-refill) of them.
func drive(t *testing.T, w *limitWorld, d driven) {
	t.Helper()
	w.now = w.now.Add(25 * time.Hour)
	refill := float64(d.pace) * float64(d.rule.Burst) / float64(d.rule.Window)
	last := int(float64(d.rule.Burst)/(1-refill)) + 2
	for i := 1; i <= last; i++ {
		w.now = w.now.Add(d.pace)
		rec := w.send(d.call(i))
		if rec.Code != http.StatusTooManyRequests {
			continue
		}
		if i <= d.rule.Burst {
			t.Fatalf("call %d was refused, want the first %d admitted", i, d.rule.Burst)
		}
		assertWaitIsEnough(t, w, d, d.call(i+1), rec)
		return
	}
	t.Fatalf("%d calls were all admitted, want one refused past %d in %s", last, d.rule.Burst, d.rule.Window)
}

// assertWaitIsEnough checks the 429's shape, that Retry-After is between a
// second and the window, and that a client which waits that long is admitted:
// one that asks again too early first, a part of a second on, so what it is
// told then is not a whole number of seconds to begin with.
func assertWaitIsEnough(t *testing.T, w *limitWorld, d driven, next limitedCall, refused *httptest.ResponseRecorder) {
	t.Helper()
	told := retryAfter(t, d, refused)
	w.now = w.now.Add(300 * time.Millisecond)
	early := w.send(next)
	if early.Code != http.StatusTooManyRequests {
		if told > time.Second {
			t.Fatalf("a client told to wait %s was admitted after 300ms", told)
		}
		return
	}
	told = retryAfter(t, d, early)
	w.now = w.now.Add(told)
	if rec := w.send(next); rec.Code == http.StatusTooManyRequests {
		t.Fatalf("a client that waited the %s it was told to is refused again, with Retry-After %q", told, rec.Header().Get("Retry-After"))
	}
}

func retryAfter(t *testing.T, d driven, refused *httptest.ResponseRecorder) time.Duration {
	t.Helper()
	header := refused.Header().Get("Retry-After")
	seconds, err := strconv.Atoi(header)
	wait := time.Duration(seconds) * time.Second
	if err != nil || wait < time.Second || wait > d.rule.Window {
		t.Fatalf("Retry-After = %q, want whole seconds from 1 to the window's %s", header, d.rule.Window)
	}
	if code := errorCode(t, refused); code != "RATE_LIMITED" {
		t.Fatalf("error code %q, want RATE_LIMITED", code)
	}
	return wait
}

var pathParameters = regexp.MustCompile(`\{[^}]+\}`)

// target is the pattern's path with its parameters filled in.
func target(t *testing.T, spec *openapi3.T, pattern string) (method, path string) {
	t.Helper()
	method, template, _ := strings.Cut(pattern, " ")
	item := spec.Paths.Value(template)
	if item == nil || item.GetOperation(method) == nil {
		t.Fatalf("%s is limited and is not an operation of the contract", pattern)
	}
	return method, pathParameters.ReplaceAllString(template, "01935000-0000-7000-8000-00000000f00d") + requiredQuery(item.GetOperation(method))
}

// signedInAs is who may call pattern: nobody for an open operation, else the
// first of the built-in roles its permission admits.
func signedInAs(t *testing.T, w *limitWorld, spec *openapi3.T, pattern string) string {
	t.Helper()
	if _, open := openPatterns(spec)[pattern]; open {
		return ""
	}
	method, path := target(t, spec, pattern)
	for _, user := range []string{studentUser, teacherUser, adminUser} {
		rec := w.send(limitedCall{method: method, path: path, address: centreAddress, user: user})
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
			return user
		}
	}
	t.Fatalf("%s admits no built-in role", pattern)
	return ""
}

func manyAddresses(i int) string {
	return fmt.Sprintf("10.%d.%d.%d", i>>16&255, i>>8&255, i&255)
}

// distinctBody names a different account, token and class code on every call,
// so no keyed bucket is what refuses.
func distinctBody(i int) string {
	return fmt.Sprintf(`{"email":"a%d@example.test","token":"t%d","joinCode":"%s"}`, i, i, distinctJoinCode(i))
}

// distinctJoinCode is a well-formed class code, another for every i.
func distinctJoinCode(i int) string {
	const alphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	code := []byte("AAAAAAAA")
	for at := len(code) - 1; at >= 0 && i > 0; at-- {
		code[at] = alphabet[i%len(alphabet)]
		i /= len(alphabet)
	}
	return string(code[:4]) + "-" + string(code[4:])
}

func TestEveryAddressWindowRefusesAndLetsInAgain(t *testing.T) {
	spec := freshSpec(t)
	w := newLimitWorld(t)
	limits := router.RateLimits()
	for _, pattern := range slices.Sorted(slices.Values(limits.Patterns())) {
		route, _ := limits.Lookup(pattern)
		method, path := target(t, spec, pattern)
		user := signedInAs(t, w, spec, pattern)
		body := func(i int) string {
			if method == http.MethodGet {
				return ""
			}
			return distinctBody(i)
		}
		for _, d := range windowsOf(pattern, route.PerIP.Rules(), func(i int) limitedCall {
			return limitedCall{method: method, path: path, address: schoolAddress, user: user, body: body(i)}
		}) {
			t.Run(d.name, func(t *testing.T) {
				drive(t, w, d)
			})
		}
	}
}

func TestEveryPerUserWindowRefusesAndLetsInAgain(t *testing.T) {
	spec := freshSpec(t)
	w := newLimitWorld(t)
	limits := router.PrincipalRateLimits()
	for _, pattern := range slices.Sorted(slices.Values(limits.Patterns())) {
		route, _ := limits.Lookup(pattern)
		method, path := target(t, spec, pattern)
		user := signedInAs(t, w, spec, pattern)
		for _, d := range windowsOf(pattern, route.Keyed[0].Limiter.Rules(), func(i int) limitedCall {
			return limitedCall{method: method, path: path, address: manyAddresses(i), user: user}
		}) {
			t.Run(d.name, func(t *testing.T) {
				drive(t, w, d)
			})
		}
	}
}

// keyedBodies is what a client sends to fall under each keyed bucket. A bucket
// that counts an address together with the key is spent from one address, and
// every other from an address of its own per call.
var keyedBodies = map[string]struct {
	body       string
	oneAddress bool
}{
	"perCode":            {body: `{"joinCode":"` + joinCodeSent + `"}`},
	"perToken":           {body: `{"token":"the-one-link"}`},
	"perAddressAndEmail": {body: `{"email":"an@example.test","password":"guess"}`, oneAddress: true},
}

func TestEveryKeyedWindowRefusesAcrossAddressesAndLetsInAgain(t *testing.T) {
	spec := freshSpec(t)
	w := newLimitWorld(t)
	limits := router.RateLimits()
	seen := map[string]bool{}
	for _, pattern := range slices.Sorted(slices.Values(limits.Patterns())) {
		route, _ := limits.Lookup(pattern)
		method, path := target(t, spec, pattern)
		for _, bucket := range route.Keyed {
			if bucket.Failures {
				continue // spent by the handler: login_failures_test.go
			}
			sent, known := keyedBodies[bucket.Name]
			if !known {
				t.Errorf("%s has a bucket %s and keyedBodies does not say what spends it", pattern, bucket.Name)
				continue
			}
			seen[bucket.Name] = true
			user := signedInAs(t, w, spec, pattern)
			for _, d := range windowsOf(pattern+" "+bucket.Name, bucket.Limiter.Rules(), func(i int) limitedCall {
				address := manyAddresses(i)
				if sent.oneAddress {
					address = schoolAddress
				}
				return limitedCall{method: method, path: path, address: address, user: user, body: sent.body}
			}) {
				t.Run(d.name, func(t *testing.T) {
					drive(t, w, d)
				})
			}
		}
	}
	for name := range maps.Keys(keyedBodies) {
		if !seen[name] {
			t.Errorf("no operation has a bucket %s any more: drop it from keyedBodies", name)
		}
	}
}

// R2's budget for a school behind one address: thirty students open the code
// their teacher gave them, sign in with Google and join within one minute, and
// none is refused; one device there that then tries other codes is refused
// once the address has spent its minute.
func TestAClassJoinsBehindOneAddressAndAProberThereIsRefused(t *testing.T) {
	w := newLimitWorld(t)
	class := `{"joinCode":"` + joinCodeSent + `"}`
	for i := 1; i <= 30; i++ {
		w.now = w.now.Add(time.Second)
		for path, user := range map[string]string{"/join/preview": "", "/auth/google": "", "/app/classes/join": studentUser} {
			if rec := w.send(limitedCall{method: http.MethodPost, path: path, address: schoolAddress, user: user, body: class}); rec.Code == http.StatusTooManyRequests {
				t.Fatalf("student %d of 30: %s was refused", i, path)
			}
		}
	}
	refusedAt := 0
	for i := 1; i <= 200 && refusedAt == 0; i++ {
		probe := `{"joinCode":"` + distinctJoinCode(i) + `"}`
		if rec := w.send(limitedCall{method: http.MethodPost, path: "/join/preview", address: schoolAddress, body: probe}); rec.Code == http.StatusTooManyRequests {
			refusedAt = i
		}
	}
	if refusedAt == 0 || refusedAt > 121 {
		t.Errorf("a prober at the class's address was first refused at code %d, want within the 120 a minute the address has", refusedAt)
	}
}
