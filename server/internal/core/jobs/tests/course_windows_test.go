package jobs_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"quizzivy/internal/core/jobs"
	coursescommand "quizzivy/internal/modules/courses/application/command"
	coursesquery "quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/shared/cqrs"
)

func TestCourseWindowsAreExtendedWithinTheSchedulersOwnRuns(t *testing.T) {
	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	broken := errors.New("broken")
	for name, c := range map[string]struct {
		scheduler *scriptedScheduler
		answer    coursescommand.Extended
		fails     error
		extended  int
		busy      bool
		err       error
	}{
		"after the scheduler's own work":  {scheduler: &scriptedScheduler{}, extended: 1},
		"not while another run goes on":   {scheduler: &scriptedScheduler{busy: []bool{true}}, busy: true},
		"not after a run that failed":     {scheduler: &scriptedScheduler{errs: []error{broken}}, err: broken},
		"busy when the lock went between": {scheduler: &scriptedScheduler{}, answer: coursescommand.Extended{Busy: true}, extended: 1, busy: true},
		"a failure is the run's":          {scheduler: &scriptedScheduler{}, fails: broken, extended: 1, err: broken},
	} {
		c.scheduler.ran = make(chan struct{}, 1)
		extended := 0
		s := jobs.WithCourseWindows(c.scheduler, cqrs.HandlerFunc[coursescommand.ExtendCourseWindows, coursescommand.Extended](
			func(_ context.Context, cmd coursescommand.ExtendCourseWindows) (coursescommand.Extended, error) {
				extended++
				if !cmd.Now.Equal(now) {
					t.Errorf("%s: extended as of %s", name, cmd.Now)
				}
				return c.answer, c.fails
			}), nil, slog.New(slog.DiscardHandler))
		if busy, err := s.Run(context.Background(), now); busy != c.busy || !errors.Is(err, c.err) || extended != c.extended {
			t.Errorf("%s: busy %v, %v after %d extensions", name, busy, err, extended)
		}
	}
}

func TestTheNextExtensionJoinsTheSchedulersMoments(t *testing.T) {
	now := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	sooner, later := now.Add(time.Hour), now.Add(48*time.Hour)
	for name, c := range map[string]struct {
		email     *time.Time
		extension *time.Time
		want      *time.Time
	}{
		"neither":             {},
		"an email alone":      {email: &later, want: &later},
		"an extension alone":  {extension: &later, want: &later},
		"the email first":     {email: &sooner, extension: &later, want: &sooner},
		"the extension first": {email: &later, extension: &sooner, want: &sooner},
	} {
		s := jobs.WithCourseWindows(newScriptedScheduler(func(time.Time) (time.Time, bool) {
			if c.email == nil {
				return time.Time{}, false
			}
			return *c.email, true
		}), nil, cqrs.HandlerFunc[coursesquery.NextExtension, *time.Time](
			func(context.Context, coursesquery.NextExtension) (*time.Time, error) { return c.extension, nil }), slog.New(slog.DiscardHandler))
		due, any, err := s.NextDue(context.Background(), now)
		if err != nil || any != (c.want != nil) || (any && !due.Equal(*c.want)) {
			t.Errorf("%s: due %s, %v, %v", name, due, any, err)
		}
	}
}
