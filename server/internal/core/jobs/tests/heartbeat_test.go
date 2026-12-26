package jobs_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"quizzivy/internal/core/jobs"
)

var beats = jobs.HeartbeatSchedule{Every: time.Minute, Stuck: 30 * time.Minute}

// beatFor beats for d of fake time and answers what each beat logged: "alive"
// or the code it was withheld with.
func beatFor(t *testing.T, d time.Duration, ping func(context.Context) error, pulse *jobs.Pulse) []string {
	t.Helper()
	return beatWith(t, d, ping, pulse, func() string { return "" })
}

func beatWith(t *testing.T, d time.Duration, ping func(context.Context) error, pulse *jobs.Pulse, failing func() string) []string {
	t.Helper()
	var logs bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	jobs.Beat(ctx, slog.New(slog.NewTextHandler(&logs, nil)), ping, pulse, failing, beats)
	var out []string
	for line := range strings.Lines(logs.String()) {
		switch {
		case strings.Contains(line, `msg="worker alive"`):
			out = append(out, "alive")
		case strings.Contains(line, `msg="worker heartbeat withheld"`):
			_, code, _ := strings.Cut(line, "code=")
			out = append(out, strings.Fields(code)[0])
		}
	}
	return out
}

func answering(context.Context) error { return nil }

// Fails when a worker beats as it starts, so one that crashes in a loop looks alive.
func TestTheFirstBeatComesAMinuteAfterTheStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		if got := beatFor(t, 59*time.Second, answering, &jobs.Pulse{ImportRunner: &fakeRunner{}}); len(got) != 0 {
			t.Errorf("within the first minute it logged %v, want nothing", got)
		}
		if got := beatFor(t, 150*time.Second, answering, &jobs.Pulse{ImportRunner: &fakeRunner{}}); !slices.Equal(got, []string{"alive", "alive"}) {
			t.Errorf("in two and a half minutes it logged %v, want two beats", got)
		}
	})
}

// Fails when a worker that cannot reach the database, and so does no work, says it is alive.
func TestNoBeatWhileTheDatabaseIsAway(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		ping := func(context.Context) error {
			if calls++; calls == 2 {
				return errors.New("connection refused")
			}
			return nil
		}
		want := []string{"alive", "WORKER_DATABASE_UNREACHABLE", "alive"}
		if got := beatFor(t, 190*time.Second, ping, &jobs.Pulse{ImportRunner: &fakeRunner{}}); !slices.Equal(got, want) {
			t.Errorf("logged %v, want %v", got, want)
		}
	})
}

// Fails when a long job stops the beat before its limit, or a job that never ends does not stop it.
func TestNoBeatOnceAJobIsStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		pulse := &jobs.Pulse{ImportRunner: &fakeRunner{run: func(int) (bool, error) {
			<-release
			return true, nil
		}}}
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = pulse.RunOne(context.Background())
		}()
		synctest.Wait()
		got := beatFor(t, 32*time.Minute+time.Second, answering, pulse)
		if len(got) != 32 || slices.Contains(got[:30], "WORKER_JOB_STUCK") || got[30] != "WORKER_JOB_STUCK" || got[31] != "WORKER_JOB_STUCK" {
			t.Errorf("logged %v, want 30 beats and then two withheld", got)
		}
		close(release)
		<-done
		if got := beatFor(t, 61*time.Second, answering, pulse); !slices.Equal(got, []string{"alive"}) {
			t.Errorf("after the job ended it logged %v, want one beat", got)
		}
	})
}

// Fails when a worker looks alive while one of its loops, the mail's for one,
// only ever panics, or falls silent over a single panic while it works.
func TestNoBeatWhileAnyJobOfTheWorkerOnlyPanics(t *testing.T) {
	for name, tc := range map[string]struct {
		mail func(ctx context.Context, start int)
		want []string
	}{
		"every start": {mail: func(context.Context, int) { explode() }, want: []string{"WORKER_JOB_PANICKED"}},
		"the first": {mail: func(ctx context.Context, start int) {
			if start == 1 {
				explode()
			}
			<-ctx.Done()
		}, want: []string{"alive"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				keeper := jobs.NewKeeper((&housekeepingLog{}).logger())
				start, done := 0, make(chan struct{})
				go func() {
					defer close(done)
					keeper.Keep(ctx, "mail", func(ctx context.Context) { start++; tc.mail(ctx, start) })
				}()
				time.Sleep(30 * time.Second)
				got := beatWith(t, 20*time.Minute, answering, &jobs.Pulse{ImportRunner: &fakeRunner{}}, keeper.Failing)
				if len(got) < 19 || !slices.Equal(slices.Compact(got), tc.want) {
					t.Errorf("in twenty minutes it logged %v, want only %v", got, tc.want)
				}
				cancel()
				<-done
			})
		})
	}
}
