package domain

import (
	"errors"

	"quizzivy/internal/shared/validation"
)

// ValidationError names the fields of a request that are outside their bounds.
type ValidationError = validation.Error

var (
	// ErrCourseNotFound is a course that is missing, deleted or not readable by
	// the caller, answered alike.
	ErrCourseNotFound = errors.New("courses: course not found")
	// ErrUnitNotFound is a unit that is missing, or whose course is.
	ErrUnitNotFound = errors.New("courses: unit not found")
	// ErrLessonNotFound is a lesson that is missing, or whose course is.
	ErrLessonNotFound = errors.New("courses: lesson not found")
	// ErrReadOnly is a change by a caller who may read the course but not edit it.
	ErrReadOnly = errors.New("courses: the course can be read but not changed")
	// ErrOwnerOnly is an owner's action by a caller who holds a grant.
	ErrOwnerOnly = errors.New("courses: only the course's owner may do this")
	// ErrOutlineMismatch is an outline that does not name every unit and lesson
	// of the course exactly once.
	ErrOutlineMismatch = errors.New("courses: the outline does not match the course")
	// ErrNoLesson is a course published with no lesson to show.
	ErrNoLesson = errors.New("courses: no lesson would be published")
	// ErrCourseNotPublished is a draft course given to a class.
	ErrCourseNotPublished = errors.New("courses: the course is not published")
	// ErrClassNotFound is a class the caller does not teach or that does not have
	// the course, or that does not exist, answered alike.
	ErrClassNotFound = errors.New("courses: class not found")
	// ErrClassArchived is an archived class given a course.
	ErrClassArchived = errors.New("courses: the class is archived")
	// ErrTestNotPublished is a test with no published version.
	ErrTestNotPublished = errors.New("courses: the test has no published version")
)

// Limit is what a course may hold no more of.
type Limit string

const (
	LimitUnits   Limit = "units"
	LimitLessons Limit = "lessons"
)

// FullError refuses to add to a course that holds its most units or lessons.
type FullError struct{ Limit Limit }

func (e *FullError) Error() string { return "courses: the course holds its most " + string(e.Limit) }

// IncompleteError refuses to publish a lesson without what its kind needs.
type IncompleteError struct{ Missing Missing }

func (e *IncompleteError) Error() string {
	return "courses: the lesson has no " + string(e.Missing)
}

// NotOwnedError refuses a word list or a test that is not the course owner's, or
// does not exist, answered alike. Field is the field that names it.
type NotOwnedError struct{ Field string }

func (e *NotOwnedError) Error() string { return "courses: " + e.Field + " is not the course owner's" }

// Ref is a class, a course or a unit, as a page names it.
type Ref struct {
	ID   string
	Name string
}

// AssignedError refuses to delete a course a class has. It names the classes
// the caller can read and counts the others.
type AssignedError struct {
	Classes []Ref
	Others  int
}

func (e *AssignedError) Error() string { return "courses: a class has the course" }

// FileNotFound refuses a file that is missing, deleted, of the wrong type or not
// readable by the caller, answered alike. field is the field that names it.
func FileNotFound(field string) error {
	return validation.Refuse(field, "Không tìm thấy tệp này trong kho của bạn.", "No such file is among yours.")
}

// LockedError is a lesson not open to the student yet, with what comes first.
// Lesson is named when that is another lesson.
type LockedError struct {
	CourseID string
	Lesson   *Ref
	Lock
}

func (e *LockedError) Error() string { return "courses: the lesson is locked: " + string(e.Reason) }
