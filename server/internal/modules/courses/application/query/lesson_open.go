package query

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
)

// LessonOpenFor asks whether a lesson is open to a student now.
type LessonOpenFor struct {
	StudentID string
	LessonID  string
}

type LessonOpenForHandler struct {
	*support.Service
}

func (s LessonOpenForHandler) Handle(ctx context.Context, q LessonOpenFor) (bool, error) {
	taken, err := s.Repo.Taken(ctx, q.StudentID, q.LessonID)
	return err == nil && taken.Open(q.LessonID, s.Now()), err
}
