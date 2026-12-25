package command

import (
	"context"
	"time"

	"quizzivy/internal/modules/notifications/application/internal/support"
	"quizzivy/internal/modules/notifications/domain"
)

// Scheduled is what one scheduled run did: Busy when another run held the
// scheduler's lock and this one did nothing, else how many emails and in-app
// items it wrote.
type Scheduled struct {
	Busy    bool
	Emails  int
	InApp   int
	Skipped int
}

// SendDue writes, under the scheduler's lock, what the passing of time has
// earned everyone at once: a student's test that opened, their reminders a day
// and an hour before their close, the morning after a test they did not hand
// in, and the result an after-close release showed, and a teacher's warning an hour before an assignment's close, whose moment
// lies in (Now - domain.ScheduleLookback, Now]. Each is an in-app item
// (domain.ScheduledRun.DueItems), written whether or not its reader opens the
// app, and an email (DueEmails). An item goes while its reader's in-app switch
// is on, an email while their email switch is and NOTIFY_EMAIL_EVENTS leaves it
// on, and each under a dedupe key that names it, so a second run, here or on
// another machine, writes nothing. MaterialiseDue writes the same items under
// the same keys for a reader who opens the app after a longer pause than the
// lookback, up to domain.DueLookback.
type SendDue struct {
	Now time.Time
}

type SendDueHandler struct {
	*support.Service
}

func (s SendDueHandler) Handle(ctx context.Context, cmd SendDue) (Scheduled, error) {
	if s.Schedule == nil {
		return Scheduled{}, domain.ErrNoSchedule
	}
	var done Scheduled
	locked, err := s.Schedule.Locked(ctx, func(run domain.ScheduledRun) error {
		return s.within(ctx, run, cmd.Now, &done)
	})
	if err != nil {
		return Scheduled{}, err
	}
	done.Busy = !locked
	return done, nil
}

// within is SendDue's work inside run, a transaction that already
// holds the scheduler's lock, added to done.
func (s SendDueHandler) within(ctx context.Context, run domain.ScheduledRun, now time.Time, done *Scheduled) error {
	items, err := run.DueItems(ctx, now)
	if err != nil {
		return err
	}
	writable, refused := splitValid(items)
	done.Skipped += len(refused)
	written, err := run.WriteItems(ctx, writable)
	if err != nil {
		return err
	}
	done.InApp += written
	emails, err := run.DueEmails(ctx, now)
	if err != nil {
		return err
	}
	for _, e := range emails {
		if !s.EmailOn(e.Template) {
			done.Skipped++
			continue
		}
		wrote, err := run.Enqueue(ctx, e)
		if err != nil {
			return err
		}
		if wrote {
			done.Emails++
		}
	}
	return nil
}
