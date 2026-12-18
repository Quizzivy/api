package adapters

import (
	"context"
	"time"

	vocabularyquery "quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/shared/cqrs"
)

// Practice is the vocabulary module's Reminder query behind the notifications
// module's Practice port.
type Practice struct {
	Query cqrs.QueryHandler[vocabularyquery.Reminder, vocabularyquery.Waiting]
}

// Waiting is the student's own day at now and the flashcards to remind them of.
func (a Practice) Waiting(ctx context.Context, studentID string, now time.Time) (time.Time, int, error) {
	waiting, err := a.Query.Handle(ctx, vocabularyquery.Reminder{StudentID: studentID, Now: now})
	return waiting.Day, waiting.Due, err
}
