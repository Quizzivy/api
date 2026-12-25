package jobs

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
)

// Pulse is an ImportRunner that remembers since when its current RunOne runs,
// and whether the last one ended in a panic, both of which Beat reads.
type Pulse struct {
	ImportRunner
	started  atomic.Pointer[time.Time]
	panicked atomic.Bool
}

// RunOne runs one job of the runner p wraps.
func (p *Pulse) RunOne(ctx context.Context) (bool, error) {
	now := time.Now()
	p.started.Store(&now)
	returned := false
	defer func() {
		p.panicked.Store(!returned)
		p.started.Store(nil)
	}()
	worked, err := p.ImportRunner.RunOne(ctx)
	returned = true
	return worked, err
}

func (p *Pulse) running() time.Duration {
	started := p.started.Load()
	if started == nil {
		return 0
	}
	return time.Since(*started)
}

// HeartbeatSchedule says how often a worker beats, and how long one job may
// run before it counts as stuck: longer than the longest limit any job has.
type HeartbeatSchedule struct {
	Every, Stuck time.Duration
}

// Beat logs "worker alive" once per Every until ctx ends, for the watch on the
// server (Quizzivy/infra, vps/scripts/watch), which tells the operator when the
// newest line is ten minutes old. A beat is a promise that work is done, so it
// is withheld, with a warning in its place, while ping fails, when one job has
// run for longer than Stuck, or when the last one panicked: Keep starts the
// worker again, and one that only ever panics must not look alive. The first comes one Every after the start: a worker
// that crashes in a loop never beats.
func Beat(ctx context.Context, logger *slog.Logger, ping func(context.Context) error, pulse *Pulse, s HeartbeatSchedule) {
	ticker := time.NewTicker(s.Every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		running := pulse.running()
		if running > s.Stuck {
			logger.Warn("worker heartbeat withheld", "code", "WORKER_JOB_STUCK", "runningMs", running.Milliseconds())
			continue
		}
		if pulse.panicked.Load() {
			logger.Warn("worker heartbeat withheld", "code", "WORKER_JOB_PANICKED")
			continue
		}
		if err := ping(ctx); err != nil {
			if ctx.Err() == nil {
				logger.Warn("worker heartbeat withheld", "code", "WORKER_DATABASE_UNREACHABLE")
			}
			continue
		}
		logger.Info("worker alive", "runningMs", running.Milliseconds())
	}
}
