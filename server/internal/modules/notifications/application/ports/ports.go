// Package ports is what the notifications context needs from outside it: the
// messaging context's count of a student's unread messages, which the shell's
// summary carries beside the unread notifications, and the email channel
// Notify hands each notice to, and whether a student should be reminded to
// practise.
package ports

import (
	"context"
	"time"

	messagingquery "quizzivy/internal/modules/messaging/application/query"
	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/cqrs"
)

// Mailer enqueues the email a notice Notify wrote at now calls for, if any
// (application/email.Mailer over R5's outbox).
type Mailer interface {
	Mail(ctx context.Context, n domain.Notice, now time.Time) error
}

// UnreadMessages is the messaging module's own count of a student's unread messages, MySummary.unreadMessages.
type UnreadMessages = cqrs.QueryHandler[messagingquery.StudentUnread, int]

// Practice answers the flashcards to remind studentID of at now, 0 for no
// reminder, and the student's own day that reminder is for, a date.
type Practice interface {
	Waiting(ctx context.Context, studentID string, now time.Time) (day time.Time, due int, err error)
}
