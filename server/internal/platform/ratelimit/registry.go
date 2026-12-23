package ratelimit

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// KeyFunc derives a bucket key from a request. Returning "" skips that bucket.
type KeyFunc func(*http.Request) string

// Route is the limiting policy for one operation: the per-address bucket every
// public route has (§6.5), then its keyed buckets in the order they were
// added. A request is refused by the first bucket that is exhausted. PerIP is
// nil on a route AddKeyed registered, which is limited by its keyed buckets
// alone.
type Route struct {
	PerIP *Limiter
	Keyed []Keyed
}

// Keyed is one keyed bucket. Name identifies it, and is its name in the
// contract's x-rate-limit block where the operation declares one; a Key that
// yields "" skips the bucket for that request. A bucket with Failures set is
// spent only by the handler, for a request that failed a check, and never
// refuses a request by itself: see WithFailureKey.
type Keyed struct {
	Name     string
	Key      KeyFunc
	Limiter  *Limiter
	Failures bool
}

// Registry maps a Go 1.22 mux pattern ("POST /join/preview") to its policy.
type Registry struct {
	routes map[string]*Route
}

func NewRegistry() *Registry {
	return &Registry{routes: make(map[string]*Route)}
}

// Add registers a per-IP policy. `pattern` is "METHOD /path".
func (reg *Registry) Add(pattern string, capacity int, rules ...Rule) *Route {
	route := &Route{PerIP: New(capacity, rules...)}
	reg.routes[normalize(pattern)] = route
	return route
}

// AddKeyed registers a policy with no per-address bucket, for the keyed
// buckets WithKey then adds. `pattern` is "METHOD /path".
func (reg *Registry) AddKeyed(pattern string) *Route {
	route := &Route{}
	reg.routes[normalize(pattern)] = route
	return route
}

// Share registers route, made by Add or AddKeyed, under pattern too, so the
// two operations spend one budget. `pattern` is "METHOD /path".
func (reg *Registry) Share(pattern string, route *Route) *Route {
	reg.routes[normalize(pattern)] = route
	return route
}

// WithKey adds a keyed bucket after those already on the route.
func (r *Route) WithKey(name string, key KeyFunc, capacity int, rules ...Rule) *Route {
	r.Keyed = append(r.Keyed, Keyed{Name: name, Key: key, Limiter: New(capacity, rules...)})
	return r
}

// WithFailureKey adds a keyed bucket that only failed attempts spend, such as a
// sign-in with a wrong password, after those already on the route. The
// middleware neither spends from it nor refuses on its behalf: it hands the
// handler the request's FailureBudget, which the handler checks before the
// attempt and spends from when the attempt fails. So a request that never
// reaches the check, or passes it, costs nothing, and what to do with a spent
// budget is the handler's to decide.
func (r *Route) WithFailureKey(name string, key KeyFunc, capacity int, rules ...Rule) *Route {
	r.Keyed = append(r.Keyed, Keyed{Name: name, Key: key, Limiter: New(capacity, rules...), Failures: true})
	return r
}

// Compose joins several keys into one bucket key, and yields "" when any part
// is "", so a composite bucket is skipped whenever a part is missing.
func Compose(keys ...KeyFunc) KeyFunc {
	return func(r *http.Request) string {
		parts := make([]string, len(keys))
		for i, key := range keys {
			if parts[i] = key(r); parts[i] == "" {
				return ""
			}
		}
		return strings.Join(parts, "\x00")
	}
}

type addressKey struct{}

// WithAddress records on the request the client address the rate limiter
// resolved, for Address to read back inside a composite key.
func WithAddress(r *http.Request, address string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), addressKey{}, address))
}

// Address is the KeyFunc for the client address WithAddress recorded, or ""
// when none was.
func Address(r *http.Request) string {
	address, _ := r.Context().Value(addressKey{}).(string)
	return address
}

func (reg *Registry) Lookup(pattern string) (*Route, bool) {
	route, ok := reg.routes[normalize(pattern)]
	return route, ok
}

// SetClock replaces the time source of every bucket registered. Tests only.
func (reg *Registry) SetClock(now func() time.Time) {
	for _, route := range reg.routes {
		if route.PerIP != nil {
			route.PerIP.SetClock(now)
		}
		for _, bucket := range route.Keyed {
			bucket.Limiter.SetClock(now)
		}
	}
}

// Patterns lists everything registered. Used by the startup assertion.
func (reg *Registry) Patterns() []string {
	out := make([]string, 0, len(reg.routes))
	for k := range reg.routes {
		out = append(out, k)
	}
	return out
}

func normalize(pattern string) string {
	return strings.Join(strings.Fields(pattern), " ")
}

// ClientIP derives the client address from one named header, falling back to
// RemoteAddr. It is the address as the client has it; the rate limiter keys on
// its Network.
func ClientIP(header string) KeyFunc {
	header = strings.TrimSpace(header)
	return func(r *http.Request) string {
		if header != "" {
			if v := strings.TrimSpace(r.Header.Get(header)); v != "" {
				return v
			}
		}
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	}
}

// Network is the key the rate limiter gives a client address: an IPv4 address
// as it is, and an IPv6 address as its /64, the block one subscriber is given,
// so a client cannot reset its budget by moving to another address of its own.
// A value that is not an address is kept as it is.
func Network(address string) string {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address
	}
	ip = ip.Unmap()
	if ip.Is4() {
		return ip.String()
	}
	return netip.PrefixFrom(ip.WithZone(""), 64).Masked().String()
}

// Common windows from §6.5.
var (
	PerMinute = func(n int) Rule { return Rule{Burst: n, Window: time.Minute} }
	PerHour   = func(n int) Rule { return Rule{Burst: n, Window: time.Hour} }
	PerDay    = func(n int) Rule { return Rule{Burst: n, Window: 24 * time.Hour} }
)
