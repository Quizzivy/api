package adapters

import (
	"context"
	"time"

	coursesquery "quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/notifications/application/ports"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	vocabularyquery "quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/shared/cqrs"
)

// Practice is the vocabulary module's Reminder query and the courses module's
// OpenedToday behind the notifications module's Practice port.
type Practice struct {
	Query   cqrs.QueryHandler[vocabularyquery.Reminder, vocabularyquery.Waiting]
	Courses cqrs.QueryHandler[coursesquery.OpenedToday, coursesquery.Opened]
}

// Waiting is the student's own day at now, once its evening has come, with the
// flashcards and the opened units to remind them of.
func (a Practice) Waiting(ctx context.Context, studentID string, now time.Time) (ports.Evening, error) {
	waiting, err := a.Query.Handle(ctx, vocabularyquery.Reminder{StudentID: studentID, Now: now})
	if err != nil || waiting.Day.IsZero() {
		return ports.Evening{}, err
	}
	evening := ports.Evening{Day: waiting.Day, Due: waiting.Due}
	opened, err := a.Courses.Handle(ctx, coursesquery.OpenedToday{StudentID: studentID, Now: now})
	if err != nil {
		return ports.Evening{}, err
	}
	if opened.Units > 0 {
		evening.Units, evening.CourseID = &notificationsdomain.OpenedUnits{Count: opened.Units, Name: opened.Title}, opened.CourseID
	}
	return evening, nil
}
