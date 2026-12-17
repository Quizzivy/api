package ratelimit

import (
	"context"
	"net/http"
	"time"
)

// FailureBudget is one request's share of a bucket that only failed attempts
// spend (Route.WithFailureKey): the bucket, the key the request falls under, and
// the client address, for the budget the key has at that address alone.
type FailureBudget struct {
	limiter *Limiter
	key     string
	address string
}

// Spent reports whether the budget has no attempt left, and how long until it
// has one.
func (b FailureBudget) Spent() (time.Duration, bool) {
	allowed, retry := b.limiter.Peek(b.key)
	return retry, !allowed
}

// Spend records one failed attempt.
func (b FailureBudget) Spend() { b.limiter.Spend(b.key) }

// AtAddress is the budget of the same key at the request's client address
// alone: as large as the key's own, and kept apart from it in the same bucket.
// It is the zero FailureBudget when the request has no address; Valid tells.
func (b FailureBudget) AtAddress() FailureBudget {
	if b.address == "" {
		return FailureBudget{}
	}
	return FailureBudget{limiter: b.limiter, key: b.key + "\x00" + b.address, address: b.address}
}

// Key is the key the budget is kept under.
func (b FailureBudget) Key() string { return b.key }

// Valid reports whether the budget names a bucket.
func (b FailureBudget) Valid() bool { return b.limiter != nil && b.key != "" }

type failureKey struct{ name string }

// WithFailureBudget records on the request the budget of the failure bucket
// name, for the handler to read with FailureBudgetFrom.
func WithFailureBudget(r *http.Request, name string, limiter *Limiter, key string) *http.Request {
	budget := FailureBudget{limiter: limiter, key: key, address: Address(r)}
	return r.WithContext(context.WithValue(r.Context(), failureKey{name}, budget))
}

// FailureBudgetFrom returns the budget of the failure bucket name that the rate
// limiter recorded for this request, and false when it recorded none: the
// route has no such bucket, or the request yielded no key for it.
func FailureBudgetFrom(ctx context.Context, name string) (FailureBudget, bool) {
	budget, ok := ctx.Value(failureKey{name}).(FailureBudget)
	return budget, ok && budget.Valid()
}
