package ratelimit_test

import (
	"fmt"
	"testing"
	"time"

	"quizzivy/internal/platform/ratelimit"
)

func TestEleventhRequestInAMinuteIsRejected(t *testing.T) {
	// §6.5's per-IP limit on the join endpoints: 10/min.
	l := ratelimit.New(100, ratelimit.PerMinute(10))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	for i := 1; i <= 10; i++ {
		if ok, _ := l.Allow("1.2.3.4"); !ok {
			t.Fatalf("request %d was rejected; the first 10 must pass", i)
		}
	}

	ok, retry := l.Allow("1.2.3.4")
	if ok {
		t.Fatal("the 11th request in a minute must be rejected")
	}
	if retry <= 0 {
		t.Error("a rejection must carry a positive Retry-After")
	}
	if retry > time.Minute {
		t.Errorf("Retry-After = %v, longer than the window itself", retry)
	}
}

func TestBucketRefillsOverTheWindow(t *testing.T) {
	l := ratelimit.New(100, ratelimit.PerMinute(10))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	for i := 0; i < 10; i++ {
		l.Allow("ip")
	}
	if ok, _ := l.Allow("ip"); ok {
		t.Fatal("expected exhaustion")
	}

	// Six seconds is a tenth of the window, so one token comes back.
	now = now.Add(6 * time.Second)
	if ok, _ := l.Allow("ip"); !ok {
		t.Error("one token should have refilled after a tenth of the window")
	}
	if ok, _ := l.Allow("ip"); ok {
		t.Error("only one token should have refilled")
	}
}

func TestKeysAreIndependent(t *testing.T) {
	l := ratelimit.New(100, ratelimit.PerMinute(2))
	l.Allow("a")
	l.Allow("a")
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("key a should be exhausted")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("key b must not be affected by key a")
	}
}

func TestBothWindowsApply(t *testing.T) {
	l := ratelimit.New(100, ratelimit.PerMinute(10), ratelimit.PerHour(60))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	allowed := 0
	for minute := 0; minute < 12; minute++ {
		for i := 0; i < 10; i++ {
			if ok, _ := l.Allow("ip"); ok {
				allowed++
			}
		}
		now = now.Add(time.Minute)
	}

	if allowed > 75 {
		t.Errorf("allowed %d requests in 12 minutes; the hourly cap of 60 is not binding", allowed)
	}
	if allowed < 60 {
		t.Errorf("allowed only %d; the hourly cap should permit at least 60", allowed)
	}
}

func TestRejectionDoesNotDrainTheOtherBucket(t *testing.T) {
	l := ratelimit.New(100, ratelimit.PerMinute(2), ratelimit.PerHour(100))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	l.Allow("ip")
	l.Allow("ip")
	for i := 0; i < 50; i++ {
		l.Allow("ip") // all rejected by the minute rule
	}

	now = now.Add(time.Minute)
	allowed := 0
	for i := 0; i < 2; i++ {
		if ok, _ := l.Allow("ip"); ok {
			allowed++
		}
	}
	if allowed != 2 {
		t.Errorf("after the minute window reset, allowed %d/2 -- rejected requests drained the hourly bucket", allowed)
	}
}

func TestMemoryIsBounded(t *testing.T) {
	l := ratelimit.New(50, ratelimit.PerMinute(10))
	for i := 0; i < 500; i++ {
		l.Allow(string(rune('a'+i%26)) + string(rune('0'+i/26)))
	}
	if l.Len() > 50 {
		t.Errorf("tracking %d keys, capacity is 50", l.Len())
	}
}

// Fifty thousand addresses, five for every key the registry's limiters may
// track, at a thousand requests a second: the store fills, and never holds
// more than its capacity while they arrive.
func TestFiftyThousandAddressesLeaveTheStoreAtItsCapacity(t *testing.T) {
	const capacity = 10_000
	l := ratelimit.New(capacity, ratelimit.PerMinute(120), ratelimit.PerHour(600))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	most := 0
	for i := range 50_000 {
		if ok, _ := l.Allow(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255)); !ok {
			t.Fatalf("address %d was refused its first request", i)
		}
		now = now.Add(time.Millisecond)
		most = max(most, l.Len())
	}
	if most != capacity {
		t.Errorf("tracked %d addresses at most, want the store filled to its capacity of %d and no further", most, capacity)
	}
}

// A flood of new keys must not forget a key that has spent its budget: that
// would hand whoever sends the flood a fresh budget for someone else's account.
func TestAFloodOfNewKeysCannotResetASpentOne(t *testing.T) {
	l := ratelimit.New(50, ratelimit.PerHour(20))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	for range 20 {
		l.Spend("victim")
	}
	for i := range 5000 {
		l.Allow(fmt.Sprintf("junk-%d", i))
		now = now.Add(time.Millisecond)
	}
	if ok, _ := l.Peek("victim"); ok {
		t.Fatal("5000 new keys made room by forgetting the spent key, which now has its whole budget back")
	}
	if l.Len() > 50 {
		t.Errorf("tracking %d keys, capacity is 50", l.Len())
	}
}

// A key every rule of which has refilled answers as a key never seen, so those
// are the ones that make room, all at once.
func TestRefilledKeysMakeRoomFirst(t *testing.T) {
	l := ratelimit.New(3, ratelimit.PerMinute(10))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	l.Allow("a")
	l.Allow("b")
	now = now.Add(time.Minute)
	for range 10 {
		l.Spend("spent")
	}
	l.Allow("c")

	if l.Len() != 2 {
		t.Errorf("tracking %d keys, want 2: a and b had refilled and went together; spent and c stay", l.Len())
	}
	if ok, _ := l.Peek("spent"); ok {
		t.Error("the spent key was forgotten while two refilled ones could make room")
	}
}

func TestPeekConsumesNothingAndTracksNoNewKey(t *testing.T) {
	l := ratelimit.New(10, ratelimit.PerMinute(2))
	for range 5 {
		if ok, _ := l.Peek("ip"); !ok {
			t.Fatal("a key never seen must peek as allowed")
		}
	}
	if l.Len() != 0 {
		t.Errorf("peeking tracked %d keys, want none", l.Len())
	}
	l.Allow("ip")
	l.Allow("ip")
	ok, retry := l.Peek("ip")
	if ok || retry <= 0 {
		t.Errorf("Peek after the budget is spent = %v, %v; want refused with a wait", ok, retry)
	}
}

func TestSpendRecordsEvenPastTheBudgetAndNeverBelowNothing(t *testing.T) {
	l := ratelimit.New(10, ratelimit.PerMinute(2))
	now := time.Now()
	l.SetClock(func() time.Time { return now })

	for range 50 {
		l.Spend("account")
	}
	if ok, _ := l.Peek("account"); ok {
		t.Fatal("fifty failures left the budget open")
	}
	// Half the window refills one of two tokens: a budget spent fifty times
	// over is back as soon as one spent twice, not twenty-five windows later.
	now = now.Add(30 * time.Second)
	if ok, _ := l.Peek("account"); !ok {
		t.Error("half a window after the budget was spent, one attempt should be back")
	}
}
