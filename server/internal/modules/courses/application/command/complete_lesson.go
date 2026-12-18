package command

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/validation"
)

// CompleteLesson marks a reading, a video or a recording as done. The other
// kinds are done by practising or by handing in.
type CompleteLesson struct {
	StudentID string
	LessonID  string
}

// Completed is the student's count in the course with the lesson done, and the
// lesson after it, if there is one.
type Completed struct {
	Done, Total int
	Next        *domain.Ref
}

type CompleteLessonHandler struct{ *support.Service }

func (h CompleteLessonHandler) Handle(ctx context.Context, cmd CompleteLesson) (Completed, error) {
	course, lesson, _, err := h.OpenLesson(ctx, cmd.StudentID, cmd.LessonID)
	if err != nil {
		return Completed{}, err
	}
	if lesson.Kind == domain.Flashcards || lesson.Kind == domain.Test {
		return Completed{}, validation.Refuse("id", "Bài này tự hoàn thành khi bạn luyện hết từ hoặc nộp bài.",
			"This lesson is done once its words are practised or its test is handed in.")
	}
	place, _ := course.Place(cmd.LessonID)
	out := Completed{Next: place.Next}
	out.Done, out.Total = course.Counts()
	if !course.Taking.Finished[cmd.LessonID].IsZero() {
		return out, nil
	}
	out.Done++
	return out, h.Repo.CompleteLesson(ctx, cmd.StudentID, cmd.LessonID, h.Now())
}
