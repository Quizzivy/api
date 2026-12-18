package ports

import (
	"context"

	"quizzivy/internal/modules/courses/domain"
)

// Sittings answers how far a student is with an assignment of theirs, by the
// rules of their result page.
type Sittings interface {
	Sitting(ctx context.Context, studentID, assignmentID string) (domain.Sitting, error)
}
