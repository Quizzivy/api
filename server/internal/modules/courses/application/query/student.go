package query

import (
	"context"
	"slices"
	"time"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
)

// StudentCourses is a student's courses, those with lessons left first.
type StudentCourses struct{ StudentID string }

// CourseAt is a course with the lesson its student is at, if any.
type CourseAt struct {
	domain.StudentCourse
	Current domain.Ref
}

type StudentCoursesHandler struct{ *support.Service }

func (h StudentCoursesHandler) Handle(ctx context.Context, q StudentCourses) ([]CourseAt, error) {
	courses, err := h.Repo.StudentCourses(ctx, q.StudentID)
	if err != nil {
		return nil, err
	}
	out := make([]CourseAt, len(courses))
	for i, course := range courses {
		out[i] = CourseAt{StudentCourse: course, Current: course.Current(h.Now())}
	}
	slices.SortStableFunc(out, func(a, b CourseAt) int { return finished(a) - finished(b) })
	return out, nil
}

func finished(course CourseAt) int {
	if done, total := course.Counts(); done < total {
		return 0
	}
	return 1
}

// StudentCourse is one course of a student's, with what of it is open.
type StudentCourse struct {
	StudentID string
	ID        string
}

// CourseOpen is a course with the release of each of its units, in order.
type CourseOpen struct {
	domain.StudentCourse
	Released []domain.UnitRelease
}

type StudentCourseHandler struct{ *support.Service }

func (h StudentCourseHandler) Handle(ctx context.Context, q StudentCourse) (CourseOpen, error) {
	course, err := h.Repo.StudentCourse(ctx, q.StudentID, q.ID)
	if err != nil {
		return CourseOpen{}, err
	}
	return CourseOpen{StudentCourse: course, Released: domain.Release(course.Units, *course.Taking, h.Now())}, nil
}

// StudentLesson is one lesson open to a student, and a domain.LockedError while
// it is not.
type StudentLesson struct {
	StudentID string
	ID        string
}

type StudentLessonHandler struct{ *support.Service }

func (h StudentLessonHandler) Handle(ctx context.Context, q StudentLesson) (domain.StudentLesson, error) {
	course, lesson, assignmentID, err := h.OpenLesson(ctx, q.StudentID, q.ID)
	if err != nil {
		return domain.StudentLesson{}, err
	}
	place, _ := course.Place(q.ID)
	out := domain.StudentLesson{Lesson: lesson, Place: place, Done: !course.Taking.Finished[q.ID].IsZero()}
	if assignmentID == "" || h.Sittings == nil {
		return out, nil
	}
	sitting, err := h.Sittings.Sitting(ctx, q.StudentID, assignmentID)
	if err != nil {
		return domain.StudentLesson{}, err
	}
	out.Sitting = &sitting
	return out, nil
}

// LessonList is the word list of a flashcards lesson open to a student. Any
// other lesson is domain.ErrLessonNotFound.
type LessonList struct {
	StudentID string
	LessonID  string
}

type LessonListHandler struct{ *support.Service }

func (h LessonListHandler) Handle(ctx context.Context, q LessonList) (string, error) {
	_, lesson, _, err := h.OpenLesson(ctx, q.StudentID, q.LessonID)
	if err != nil {
		return "", err
	}
	if lesson.Kind != domain.Flashcards || lesson.WordList == nil {
		return "", domain.ErrLessonNotFound
	}
	return lesson.WordList.ID, nil
}

// AssetReach asks whether a lesson open to the student plays or shows a file, or
// practises a word with that recording.
type AssetReach struct {
	StudentID string
	AssetID   string
}

type AssetReachHandler struct{ *support.Service }

func (h AssetReachHandler) Handle(ctx context.Context, q AssetReach) (bool, error) {
	lessons, err := h.Repo.LessonsShowing(ctx, q.StudentID, q.AssetID)
	if err != nil {
		return false, err
	}
	for _, id := range lessons {
		taken, err := h.Repo.Taken(ctx, q.StudentID, id)
		if err != nil {
			return false, err
		}
		if taken.Open(id, h.Now()) {
			return true, nil
		}
	}
	return false, nil
}

// OpenedToday asks which units of a student's courses the day Now falls on
// opened to them (domain.Taken.OpenedToday).
type OpenedToday struct {
	StudentID string
	Now       time.Time
}

// Opened is how many units opened, and the first one's title and course.
type Opened struct {
	Units    int
	Title    string
	CourseID string
}

type OpenedTodayHandler struct{ *support.Service }

func (h OpenedTodayHandler) Handle(ctx context.Context, q OpenedToday) (Opened, error) {
	courses, err := h.Repo.StudentCourses(ctx, q.StudentID)
	if err != nil {
		return Opened{}, err
	}
	var out Opened
	for _, course := range courses {
		titles := course.OpenedToday(q.Now)
		if len(titles) > 0 && out.Units == 0 {
			out.Title, out.CourseID = titles[0], course.ID
		}
		out.Units += len(titles)
	}
	return out, nil
}
