package ratelimit

import (
	"math"
	"slices"
	"sync"
	"time"
)

// Rule is a token bucket: Burst tokens, refilled to full over Window.
type Rule struct {
	Burst  int
	Window time.Duration
}

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// Limiter is a fixed-capacity keyed token-bucket store.
type Limiter struct {
	mu       sync.Mutex
	rules    []Rule
	buckets  map[string][]bucket
	capacity int
	now      func() time.Time
}

func New(capacity int, rules ...Rule) *Limiter {
	if capacity <= 0 {
		capacity = 10_000
	}
	return &Limiter{
		rules:    rules,
		buckets:  make(map[string][]bucket, capacity),
		capacity: capacity,
		now:      time.Now,
	}
}

// SetClock replaces the time source. Tests only.
func (l *Limiter) SetClock(now func() time.Time) { l.now = now }

// Allow consumes one token from every rule for key. It returns false with the
// time to wait if any rule is exhausted -- and consumes nothing in that case,
// so a rejected request does not also drain the other buckets.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	state := l.stateLocked(key, now)
	if retry, blocked := l.blockedLocked(state); blocked {
		return false, retry
	}
	for i := range state {
		state[i].tokens--
	}
	return true, 0
}

// Peek reports what Allow would answer for key without consuming anything, and
// without tracking a key it has not seen.
func (l *Limiter) Peek(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, ok := l.buckets[key]
	if !ok {
		return true, 0
	}
	l.refillLocked(state, l.now())
	retry, blocked := l.blockedLocked(state)
	return !blocked, retry
}

// Spend consumes one token from every rule for key, down to none, whether or
// not one was left: it records something that has already happened, such as
// a failed sign-in, where Allow decides whether it may happen.
func (l *Limiter) Spend(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state := l.stateLocked(key, l.now())
	for i := range state {
		state[i].tokens = math.Max(0, state[i].tokens-1)
	}
}

// stateLocked returns key's buckets refilled to now, tracking key first if it
// is new.
func (l *Limiter) stateLocked(key string, now time.Time) []bucket {
	state, ok := l.buckets[key]
	if ok {
		l.refillLocked(state, now)
		return state
	}
	if len(l.buckets) >= l.capacity {
		l.makeRoomLocked(now)
	}
	state = make([]bucket, len(l.rules))
	for i, rule := range l.rules {
		state[i] = bucket{tokens: float64(rule.Burst), lastSeen: now}
	}
	l.buckets[key] = state
	return state
}

func (l *Limiter) refillLocked(state []bucket, now time.Time) {
	for i, rule := range l.rules {
		elapsed := now.Sub(state[i].lastSeen)
		state[i].tokens = math.Min(float64(rule.Burst), state[i].tokens+elapsed.Seconds()*perSecond(rule))
		state[i].lastSeen = now
	}
}

func (l *Limiter) blockedLocked(state []bucket) (time.Duration, bool) {
	var retry time.Duration
	blocked := false
	for i, rule := range l.rules {
		if state[i].tokens >= 1 {
			continue
		}
		blocked = true
		if need := time.Duration((1 - state[i].tokens) / perSecond(rule) * float64(time.Second)); need > retry {
			retry = need
		}
	}
	if blocked && retry < time.Second {
		retry = time.Second
	}
	return retry, blocked
}

func perSecond(rule Rule) float64 { return float64(rule.Burst) / rule.Window.Seconds() }

// makeRoomLocked frees room for a new key. A key whose every rule has refilled
// answers exactly as an untracked one does, so all of those go first. Only when
// none has does one more go: the one closest to full, the cheapest to forget.
// A key that has spent its budget is thus the last to be forgotten, and a
// sender cannot reset someone else's budget by sending under many new keys:
// each would have to be spent further than that one.
func (l *Limiter) makeRoomLocked(now time.Time) {
	fullest, fullestKey := -1.0, ""
	freed := false
	for k, state := range l.buckets {
		fill := l.fillLocked(state, now)
		if fill >= 1 {
			delete(l.buckets, k)
			freed = true
			continue
		}
		if fill > fullest {
			fullest, fullestKey = fill, k
		}
	}
	if !freed && fullestKey != "" {
		delete(l.buckets, fullestKey)
	}
}

// fillLocked is how full key's emptiest rule would be at now, from 0 (spent)
// to 1 (full), without changing the state.
func (l *Limiter) fillLocked(state []bucket, now time.Time) float64 {
	fill := 1.0
	for i, rule := range l.rules {
		if i >= len(state) {
			break
		}
		tokens := math.Min(float64(rule.Burst), state[i].tokens+now.Sub(state[i].lastSeen).Seconds()*perSecond(rule))
		fill = math.Min(fill, tokens/float64(rule.Burst))
	}
	return fill
}

// Rules returns a copy of the limiter's rules, for checks against the
// contract.
func (l *Limiter) Rules() []Rule { return slices.Clone(l.rules) }

// Len reports how many keys are tracked. Tests and metrics.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
