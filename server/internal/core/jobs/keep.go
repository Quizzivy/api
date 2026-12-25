package jobs

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"
)

// KeepPause is how long the process waits before it starts a job again that
// panicked.
const KeepPause = time.Minute

// Keep runs job until it returns. A job that panics is logged at ERROR with
// its name and its stack, and starts again after pause, for as long as ctx
// lives: a fault in one job stops neither the process nor the jobs beside it.
// It covers the goroutine it runs on; a job that starts others answers for
// their panics itself.
func Keep(ctx context.Context, logger *slog.Logger, name string, pause time.Duration, job func(context.Context)) {
	for !returned(ctx, logger, name, job) {
		if !sleep(ctx, nil, pause) {
			return
		}
	}
}

func returned(ctx context.Context, logger *slog.Logger, name string, job func(context.Context)) (done bool) {
	defer func() {
		if fault := recover(); fault != nil {
			logger.Error("background job panicked", "code", "JOB_PANICKED", "job", name, "panic", fault, "stack", string(debug.Stack()))
		}
	}()
	job(ctx)
	return true
}
