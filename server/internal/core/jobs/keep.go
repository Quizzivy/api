package jobs

import (
	"context"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// KeepPause is how long the process waits before it starts a job again that
// panicked. A job that has run for soundAfter since it started is sound, and
// what it did before then no longer counts against it.
const (
	KeepPause  = time.Minute
	soundAfter = 2 * KeepPause
)

// Keeper runs a process's background jobs so that a fault in one stops neither
// the process nor the jobs beside it.
type Keeper struct {
	logger *slog.Logger
	mu     sync.Mutex
	runs   map[string]run
}

// run is a job's latest start, whether that start has ended in a panic, and how
// many in a row have before the job was sound.
type run struct {
	started time.Time
	down    bool
	panics  int
}

func NewKeeper(logger *slog.Logger) *Keeper {
	return &Keeper{logger: logger, runs: map[string]run{}}
}

// Keep runs job until it returns. A job that panics is logged at ERROR with
// its name and its stack, and starts again after KeepPause, for as long as ctx
// lives. It covers the goroutine it runs on: a job that starts others brings
// their panics back to it, as crash.Relay does.
func (k *Keeper) Keep(ctx context.Context, name string, job func(context.Context)) {
	for !k.returned(ctx, name, job) {
		if !sleep(ctx, nil, KeepPause) {
			return
		}
	}
}

func (k *Keeper) returned(ctx context.Context, name string, job func(context.Context)) (done bool) {
	k.starts(name)
	defer func() {
		if fault := recover(); fault != nil {
			k.panicked(name)
			k.logger.Error("background job panicked", "code", "JOB_PANICKED", "job", name, "panic", fault, "stack", string(debug.Stack()))
		}
	}()
	job(ctx)
	return true
}

func (k *Keeper) starts(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.runs[name] = run{started: time.Now(), panics: k.runs[name].panics}
}

func (k *Keeper) panicked(name string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	r := k.runs[name]
	if time.Since(r.started) >= soundAfter {
		r.panics = 0
	}
	r.panics++
	r.down = true
	k.runs[name] = r
}

// Failing names a job that only ever panics: its last two starts both ended so
// before it was sound, and it is not sound now, which it cannot be while it
// waits to start again. It is empty when there is none. One panic is not
// enough, or the job that starts well after it would be blamed. A job that
// works for longer than soundAfter between its panics is not named: the watch
// on the server tells of each panic.
func (k *Keeper) Failing() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	for name, r := range k.runs {
		if r.panics > 1 && (r.down || time.Since(r.started) < soundAfter) {
			return name
		}
	}
	return ""
}
