package ports

import (
	coursesquery "quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/shared/cqrs"
)

// LessonGate answers whether the course lesson an assignment delivers is open to
// the student.
type LessonGate = cqrs.QueryHandler[coursesquery.LessonOpenFor, bool]
