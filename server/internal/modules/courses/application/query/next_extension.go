package query

import (
	"context"
	"time"

	"quizzivy/internal/modules/courses/application/internal/support"
)

// NextExtension asks when ExtendCourseWindows next has work after Now. The
// answer is nil when no assignment waits for it.
type NextExtension struct{ Now time.Time }

type NextExtensionHandler struct{ *support.Service }

func (s NextExtensionHandler) Handle(ctx context.Context, q NextExtension) (*time.Time, error) {
	return s.Repo.NextExtension(ctx, q.Now)
}
