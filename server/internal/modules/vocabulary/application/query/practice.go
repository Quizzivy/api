package query

import (
	"context"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/validation"
)

// Home is what a student has to practise today.
type Home struct{ StudentID string }

type HomeHandler struct{ *support.Service }

func (h HomeHandler) Handle(ctx context.Context, q Home) (domain.PracticeHome, error) {
	return h.Repo.Home(ctx, q.StudentID, h.Now())
}

// Session is the cards a student has to practise now: every list's, one list's,
// or those of a flashcards lesson.
type Session struct {
	StudentID string
	ListID    string
	LessonID  string
}

type SessionHandler struct{ *support.Service }

func (h SessionHandler) Handle(ctx context.Context, q Session) (domain.Session, error) {
	if q.LessonID == "" {
		return h.Repo.Session(ctx, q.StudentID, q.ListID, h.Now())
	}
	if q.ListID != "" {
		return domain.Session{}, validation.Refuse("lessonId", "Chỉ chọn một: danh sách hoặc bài học.", "Name a list or a lesson, not both.")
	}
	listID, err := h.LessonList(ctx, q.StudentID, q.LessonID)
	if err != nil {
		return domain.Session{}, err
	}
	return h.Repo.LessonSession(ctx, q.StudentID, listID, h.Now())
}
