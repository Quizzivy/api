package query

import (
	"context"
	"time"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
)

// Reminder asks whether to remind a student at Now to practise (T-R10.6).
type Reminder struct {
	StudentID string
	Now       time.Time
}

// Waiting is the student's own day, a date, and the words to remind them of on
// it, 0 for none. Before the day's evening it is the zero Waiting.
type Waiting struct {
	Day time.Time
	Due int
}

type ReminderHandler struct{ *support.Service }

func (h ReminderHandler) Handle(ctx context.Context, q Reminder) (Waiting, error) {
	today, err := h.Repo.Today(ctx, q.StudentID, q.Now)
	if err != nil || q.Now.Before(today.Evening()) {
		return Waiting{}, err
	}
	home, err := h.Repo.Home(ctx, q.StudentID, q.Now)
	if err != nil {
		return Waiting{}, err
	}
	return Waiting{Day: today.Date, Due: home.ToRemind(today)}, nil
}
