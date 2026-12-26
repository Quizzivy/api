package jobs_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"quizzivy/internal/core/jobs"
)

func explode() { panic("nil map in the third batch") }

// Fails when a panic ends the process or the job for good, when the job starts
// again without its pause, or when the line does not name the job before the
// panic's own words, where the watch on the server reads it.
func TestAJobThatPanicsIsLoggedAndStartsAgainAfterItsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &housekeepingLog{}
		began := time.Now()
		var starts []time.Duration
		jobs.NewKeeper(log.logger()).Keep(context.Background(), "weekly digest", func(context.Context) {
			starts = append(starts, time.Since(began))
			if len(starts) < 3 {
				explode()
			}
		})
		if want := []time.Duration{0, time.Minute, 2 * time.Minute}; !slices.Equal(starts, want) {
			t.Errorf("the job started at %v, want %v", starts, want)
		}
		logged := log.text()
		if n := strings.Count(logged, `"code":"JOB_PANICKED"`); n != 2 {
			t.Errorf("%d panics logged, want 2:\n%s", n, logged)
		}
		for _, want := range []string{`"level":"ERROR"`, `"code":"JOB_PANICKED","job":"weekly digest","panic":`, "nil map in the third batch", "tests_test.explode"} {
			if !strings.Contains(logged, want) {
				t.Errorf("the log does not hold %s:\n%s", want, logged)
			}
		}
	})
}

// Fails when a process that is shutting down waits for the pause, or starts the job once more.
func TestAJobIsNotStartedAgainOnceTheProcessStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		began, starts := time.Now(), 0
		jobs.NewKeeper((&housekeepingLog{}).logger()).Keep(ctx, "mail", func(context.Context) {
			starts++
			explode()
		})
		if took := time.Since(began); starts != 1 || took != 10*time.Second {
			t.Errorf("the job started %d times and Keep returned after %s, want once and with the process", starts, took)
		}
	})
}

// failingAt asks every half minute, for d, which job the keeper calls failing,
// and answers when that began and ended.
func failingAt(keeper *jobs.Keeper, d time.Duration) (from, to time.Duration, name string) {
	began := time.Now()
	time.Sleep(15 * time.Second)
	for ; time.Since(began) < d; time.Sleep(30 * time.Second) {
		job := keeper.Failing()
		if job != "" && name == "" {
			from, name = time.Since(began), job
		}
		if job == "" && name != "" && to == 0 {
			to = time.Since(began)
		}
	}
	return from, to, name
}

// Fails when one panic is held against a job that runs well after it, or a job
// that only ever panics is called sound.
func TestAJobIsFailingFromItsSecondPanicInARowUntilItHasRunAWhile(t *testing.T) {
	for name, tc := range map[string]struct {
		lives    []time.Duration // how long each start runs before it panics; the last runs on
		from, to time.Duration
		failing  string
	}{
		"one panic":          {lives: []time.Duration{0}},
		"two, an hour apart": {lives: []time.Duration{0, time.Hour}},
		"three in a row":     {lives: []time.Duration{0, 0, 0}, from: 75 * time.Second, to: 5*time.Minute + 15*time.Second, failing: "mail"},
		"each after a minute's work": {lives: []time.Duration{90 * time.Second, 90 * time.Second, 90 * time.Second, 90 * time.Second},
			from: 4*time.Minute + 15*time.Second, to: 12*time.Minute + 15*time.Second, failing: "mail"},
		"again after a long life": {lives: []time.Duration{0, 0, time.Hour}, from: 75 * time.Second, to: 4*time.Minute + 15*time.Second, failing: "mail"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				keeper := jobs.NewKeeper((&housekeepingLog{}).logger())
				starts := 0
				done := make(chan struct{})
				go func() {
					defer close(done)
					keeper.Keep(ctx, "mail", func(ctx context.Context) {
						if starts++; starts <= len(tc.lives) {
							time.Sleep(tc.lives[starts-1])
							explode()
						}
						<-ctx.Done()
					})
				}()
				if from, to, failing := failingAt(keeper, 3*time.Hour); from != tc.from || to != tc.to || failing != tc.failing {
					t.Errorf("%q was failing from %s to %s, want %q from %s to %s", failing, from, to, tc.failing, tc.from, tc.to)
				}
				cancel()
				<-done
			})
		})
	}
}
