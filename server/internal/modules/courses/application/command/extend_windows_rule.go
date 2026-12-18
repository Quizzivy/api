package command

import (
	"context"
	"time"

	"quizzivy/internal/modules/courses/application/internal/support"
)

// ExtendCourseWindows keeps the assignments of test lessons open while a class
// has the course. The notification scheduler runs it (T-R10.8b).
type ExtendCourseWindows struct{ Now time.Time }

// Extended is what a run did. Busy is a run that wrote nothing because another
// machine's held the scheduler's lock.
type Extended struct {
	Assignments int
	Busy        bool
}

type ExtendCourseWindowsHandler struct{ *support.Service }

func (h ExtendCourseWindowsHandler) Handle(ctx context.Context, cmd ExtendCourseWindows) (Extended, error) {
	extended, busy, err := h.Repo.ExtendWindows(ctx, cmd.Now)
	return Extended{Assignments: extended, Busy: busy}, err
}
