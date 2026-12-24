package domain

import (
	"context"
	"time"

	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/paging"
)

// Write is who changes what, and when, as the audit log records it.
type Write struct {
	actor.Actor
	Now time.Time
}

// CourseFilter is a page of the caller's own courses, of one Status or, when it
// is empty, of both. Figures adds how much of each the caller's students have
// finished.
type CourseFilter struct {
	UserID  string
	Query   string
	Status  Status
	Page    int
	Limit   int
	Figures bool
}

// Repository keeps the courses with their units and lessons. Every write locks
// the course's row, checks what the actor may do with it and is audited in its
// own transaction. A course the scope cannot read is ErrCourseNotFound, and its
// units and lessons are ErrUnitNotFound and ErrLessonNotFound.
type Repository interface {
	// Courses also counts the caller's courses matching the query, whatever the
	// status.
	Courses(ctx context.Context, filter CourseFilter) ([]CourseCard, Counts, paging.Page, error)
	Course(ctx context.Context, scope access.Scope, id string) (Course, error)
	CreateCourse(ctx context.Context, w Write, fields CourseFields) (Course, error)
	UpdateCourse(ctx context.Context, w Write, id string, fields CourseFields) (Course, error)
	// DeleteCourse is an AssignedError while a class that is not archived has the
	// course.
	DeleteCourse(ctx context.Context, w Write, id string) error
	// CopyCourse copies a course the scope can read, with its units and lessons,
	// into a draft of the actor's, and each word list and test they use once. A
	// test lesson of the copy is a draft, since its test has no version yet.
	CopyCourse(ctx context.Context, w Write, id string) (Course, error)
	// PublishCourse publishes the course and, with withDrafts, every whole draft
	// lesson, and is ErrNoLesson when that leaves no lesson published.
	PublishCourse(ctx context.Context, w Write, id string, withDrafts bool) (Course, error)
	SaveOutline(ctx context.Context, w Write, id string, outline []UnitOrder) (Course, error)

	// AddUnit puts the unit at the end. It is a FullError past MaxUnits.
	AddUnit(ctx context.Context, w Write, courseID string, unit Unit) (Unit, error)
	UpdateUnit(ctx context.Context, w Write, id string, fields UnitFields) (Unit, error)
	DeleteUnit(ctx context.Context, w Write, id string) error

	Lesson(ctx context.Context, scope access.Scope, id string) (Lesson, error)
	// AddLesson puts the lesson at the end of the unit. It is a FullError past
	// MaxLessons in the course.
	AddLesson(ctx context.Context, w Write, unitID string, lesson Lesson) (Lesson, error)
	// UpdateLesson makes the whole change or none of it. The word list and the
	// test must be the course owner's and, unless the lesson has them already,
	// ones the scope can read, and every file it names is locked so that
	// none is deleted before the lesson names it.
	UpdateLesson(ctx context.Context, w Write, id string, change LessonChange) (Lesson, error)
	DeleteLesson(ctx context.Context, w Write, id string) error

	// AddClasses gives a published course to classes the caller teaches, all of
	// them or none, and answers them by name. A class that has it keeps its own
	// settings.
	AddClasses(ctx context.Context, w Write, courseID string, classIDs []string, settings ClassSettings) ([]CourseClass, error)
	// Given is the enabled students of those of classIDs that w gave the course
	// to, without the ones another class of theirs had brought it before.
	Given(ctx context.Context, w Write, courseID string, classIDs []string) (Given, error)
	// UpdateClass never takes back a unit the class had been let into.
	UpdateClass(ctx context.Context, w Write, courseID, classID string, settings ClassSettings) (CourseClass, error)
	RemoveClass(ctx context.Context, w Write, courseID, classID string) error

	// Taken is the lesson's course as the student has it.
	Taken(ctx context.Context, studentID, lessonID string) (Taken, error)
	// StudentCourses is the published courses of the student's active classes, by
	// title, each once and without its Lessons.
	StudentCourses(ctx context.Context, studentID string) ([]StudentCourse, error)
	// StudentCourse is ErrCourseNotFound for a course StudentCourses leaves out.
	StudentCourse(ctx context.Context, studentID, courseID string) (StudentCourse, error)
	// StudentLesson is a published lesson, whole, with its course and, for a test
	// lesson, the assignment that delivers it to the student, if one does. It is
	// ErrLessonNotFound when the student has no such course, and does not ask
	// whether the lesson is open.
	StudentLesson(ctx context.Context, studentID, lessonID string) (course StudentCourse, lesson Lesson, assignmentID string, err error)
	// CompleteLesson keeps the first moment the student finished the lesson.
	CompleteLesson(ctx context.Context, studentID, lessonID string, at time.Time) error
	// LessonsShowing is the published lessons that play or show the file, or
	// practise a word with that recording, in courses the student takes.
	LessonsShowing(ctx context.Context, studentID, assetID string) ([]string, error)

	// Followed is the caller's classes that have the course, by name with the
	// archived ones last, or follow.ClassID alone, which is ErrClassNotFound when
	// it is not one of them.
	Followed(ctx context.Context, scope access.Scope, follow Follow) (Followed, error)

	// ExtendWindows gives AssignmentWindow more to every assignment of a test
	// lesson that is open with less than WindowMargin left, while a class it
	// is for has the course. It is the system's own write, under the
	// notification scheduler's lock, and answers busy, having written nothing,
	// while another run holds that.
	ExtendWindows(ctx context.Context, now time.Time) (extended int, busy bool, err error)
	// NextExtension is the next moment after now that ExtendWindows has work, or
	// nil.
	NextExtension(ctx context.Context, now time.Time) (*time.Time, error)
}
