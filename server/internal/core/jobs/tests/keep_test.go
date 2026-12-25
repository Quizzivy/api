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

// Fails when a panic ends the process or the job for good, or when the job
// starts again without its pause.
func TestAJobThatPanicsIsLoggedAndStartsAgainAfterItsPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := &housekeepingLog{}
		began := time.Now()
		var starts []time.Duration
		jobs.Keep(context.Background(), log.logger(), "weekly digest", time.Minute, func(context.Context) {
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
		for _, want := range []string{`"level":"ERROR"`, `"job":"weekly digest"`, "nil map in the third batch", "tests_test.explode"} {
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
		jobs.Keep(ctx, (&housekeepingLog{}).logger(), "mail", time.Minute, func(context.Context) {
			starts++
			explode()
		})
		if took := time.Since(began); starts != 1 || took != 10*time.Second {
			t.Errorf("the job started %d times and Keep returned after %s, want once and with the process", starts, took)
		}
	})
}
