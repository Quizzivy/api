package httpx

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"strconv"
	"time"

	"quizzivy/internal/platform/ratelimit"
)

// RateLimit applies the policy registered for the matched route: the
// per-address bucket, then each keyed bucket in order. It records the client
// address on the request, as its ratelimit.Network, so a composite key can
// read it through ratelimit.Address, and passes that same request on, since a
// body key restores the body on it. A failure bucket refuses nothing here: its
// budget is recorded on the request for the handler (ratelimit.FailureBudgetFrom).
// Each onRefuse runs on a refused request before the 429 is written, so a
// caller can add headers to that answer. The request log line carries the
// client address, and on a refusal the bucket and a digest of its key.
func RateLimit(reg *ratelimit.Registry, clientIP ratelimit.KeyFunc, onRefuse ...func(http.ResponseWriter, *http.Request)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			address := clientIP(r)
			AddLogFields(r.Context(), "client_ip", address)
			r = ratelimit.WithAddress(r, ratelimit.Network(address))
			r, refusal := exceeded(reg, r)
			if refusal.limited {
				for _, refuse := range onRefuse {
					refuse(w, r)
				}
				WriteRateLimited(w, r, refusal.bucket, refusal.key, refusal.retry)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// PrincipalRateLimit applies the policy registered for the matched route to
// the user RequirePermission resolved, so it belongs directly after that
// middleware. It records the resolved principal's user id on the request,
// where a bucket keyed by ratelimit.PrincipalKey reads it, and refuses as
// RateLimit does: the same 429, Retry-After and RATE_LIMITED. A request with
// no resolved principal passes untouched and spends no budget.
func PrincipalRateLimit(reg *ratelimit.Registry) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			caller, ok := PrincipalFromContext(r.Context())
			if !ok || caller.Access.UserID == "" {
				next.ServeHTTP(w, r)
				return
			}
			r = ratelimit.WithPrincipal(r, caller.Access.UserID)
			r, refusal := exceeded(reg, r)
			if refusal.limited {
				WriteRateLimited(w, r, refusal.bucket, refusal.key, refusal.retry)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type refusal struct {
	limited bool
	bucket  string
	key     string
	retry   time.Duration
}

func exceeded(reg *ratelimit.Registry, r *http.Request) (*http.Request, refusal) {
	route, ok := reg.Lookup(r.Pattern)
	if !ok {
		return r, refusal{}
	}
	if route.PerIP != nil {
		address := ratelimit.Address(r)
		if allowed, retry := route.PerIP.Allow(address); !allowed {
			return r, refusal{limited: true, bucket: "perIp", key: address, retry: retry}
		}
	}
	for _, bucket := range route.Keyed {
		key := bucket.Key(r)
		if key == "" {
			continue
		}
		if bucket.Failures {
			r = ratelimit.WithFailureBudget(r, bucket.Name, bucket.Limiter, key)
			continue
		}
		if allowed, retry := bucket.Limiter.Allow(key); !allowed {
			return r, refusal{limited: true, bucket: bucket.Name, key: key, retry: retry}
		}
	}
	return r, refusal{}
}

// WriteRateLimited answers 429 RATE_LIMITED with Retry-After, and records on
// the request log line which bucket refused and a digest of the key it was
// spent under: enough to tell one sender or account from another, without
// writing an email address or a link token to the log. The wait is rounded up:
// rounded down, a client that waited exactly as long as it was told to would
// be refused once more.
func WriteRateLimited(w http.ResponseWriter, r *http.Request, bucket, key string, retry time.Duration) {
	AddLogFields(r.Context(), "limited_by", bucket, "limit_key", KeyDigest(key))
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retry.Seconds())))))
	WriteError(w, r, http.StatusTooManyRequests, CodeRateLimited,
		TextFor(r, "Bạn thao tác quá nhanh. Vui lòng thử lại sau.", "You are going too fast. Please try again later."))
}

// KeyDigest is the first twelve hex digits of the key's SHA-256: the same key
// always reads the same, and the log never holds the key itself.
func KeyDigest(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:6])
}
