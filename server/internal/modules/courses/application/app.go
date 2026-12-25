// Package application is the courses module's use cases (T-R10.8a): a teacher's
// courses, their units and lessons, the order they come in and what of them
// students may see.
package application

import (
	"log/slog"
	"time"

	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/application/ports"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/cqrs"
)

// Application is every use case of the module: commands change it, queries read it.
type Application struct {
	Commands Commands
	Queries  Queries
	service  *support.Service
}

// Commands are the module's writes.
type Commands struct {
	CreateCourse  cqrs.CommandHandler[command.CreateCourse, domain.Course]
	UpdateCourse  cqrs.CommandHandler[command.UpdateCourse, domain.Course]
	DeleteCourse  cqrs.CommandHandler[command.DeleteCourse, cqrs.Nothing]
	CopyCourse    cqrs.CommandHandler[command.CopyCourse, domain.Course]
	PublishCourse cqrs.CommandHandler[command.PublishCourse, domain.Course]
	SaveOutline   cqrs.CommandHandler[command.SaveOutline, domain.Course]
	AddUnit       cqrs.CommandHandler[command.AddUnit, domain.Unit]
	UpdateUnit    cqrs.CommandHandler[command.UpdateUnit, domain.Unit]
	DeleteUnit    cqrs.CommandHandler[command.DeleteUnit, cqrs.Nothing]
	AddLesson     cqrs.CommandHandler[command.AddLesson, domain.Lesson]
	UpdateLesson  cqrs.CommandHandler[command.UpdateLesson, domain.Lesson]
	DeleteLesson  cqrs.CommandHandler[command.DeleteLesson, cqrs.Nothing]
	AddClasses    cqrs.CommandHandler[command.AddClasses, []domain.CourseClass]
	UpdateClass   cqrs.CommandHandler[command.UpdateClass, domain.CourseClass]
	RemoveClass   cqrs.CommandHandler[command.RemoveClass, cqrs.Nothing]

	ExtendCourseWindows cqrs.CommandHandler[command.ExtendCourseWindows, command.Extended]
	CompleteLesson      cqrs.CommandHandler[command.CompleteLesson, command.Completed]
}

// Queries are the module's reads.
type Queries struct {
	Courses cqrs.QueryHandler[query.Courses, query.CoursePage]
	Course  cqrs.QueryHandler[query.Course, domain.Course]
	Lesson  cqrs.QueryHandler[query.Lesson, domain.Lesson]
	// LessonOpenFor is the gate in front of a test lesson's attempt.
	LessonOpenFor cqrs.QueryHandler[query.LessonOpenFor, bool]
	NextExtension cqrs.QueryHandler[query.NextExtension, *time.Time]

	StudentCourses cqrs.QueryHandler[query.StudentCourses, []query.CourseAt]
	StudentCourse  cqrs.QueryHandler[query.StudentCourse, query.CourseOpen]
	StudentLesson  cqrs.QueryHandler[query.StudentLesson, domain.StudentLesson]
	LessonList     cqrs.QueryHandler[query.LessonList, string]
	OpenedToday    cqrs.QueryHandler[query.OpenedToday, query.Opened]
	AssetReach     cqrs.QueryHandler[query.AssetReach, bool]

	CourseClasses  cqrs.QueryHandler[query.CourseClasses, []domain.ClassProgress]
	Progress       cqrs.QueryHandler[query.Progress, domain.CourseProgress]
	CourseStudents cqrs.QueryHandler[query.CourseStudents, query.StudentPage]
}

// New builds the application over repo. files answers what a lesson may play and
// show.
func New(repo domain.Repository, files ports.Files) *Application {
	service := &support.Service{Repo: repo, Files: files, Now: time.Now}
	return &Application{
		Commands: Commands{
			CreateCourse:  command.CreateCourseHandler{Service: service},
			UpdateCourse:  command.UpdateCourseHandler{Service: service},
			DeleteCourse:  command.DeleteCourseHandler{Service: service},
			CopyCourse:    command.CopyCourseHandler{Service: service},
			PublishCourse: command.PublishCourseHandler{Service: service},
			SaveOutline:   command.SaveOutlineHandler{Service: service},
			AddUnit:       command.AddUnitHandler{Service: service},
			UpdateUnit:    command.UpdateUnitHandler{Service: service},
			DeleteUnit:    command.DeleteUnitHandler{Service: service},
			AddLesson:     command.AddLessonHandler{Service: service},
			UpdateLesson:  command.UpdateLessonHandler{Service: service},
			DeleteLesson:  command.DeleteLessonHandler{Service: service},
			AddClasses:    command.AddClassesHandler{Service: service},
			UpdateClass:   command.UpdateClassHandler{Service: service},
			RemoveClass:   command.RemoveClassHandler{Service: service},

			ExtendCourseWindows: command.ExtendCourseWindowsHandler{Service: service},
			CompleteLesson:      command.CompleteLessonHandler{Service: service},
		},
		Queries: Queries{
			Courses:       query.CoursesHandler{Service: service},
			Course:        query.CourseHandler{Service: service},
			Lesson:        query.LessonHandler{Service: service},
			LessonOpenFor: query.LessonOpenForHandler{Service: service},
			NextExtension: query.NextExtensionHandler{Service: service},

			StudentCourses: query.StudentCoursesHandler{Service: service},
			StudentCourse:  query.StudentCourseHandler{Service: service},
			StudentLesson:  query.StudentLessonHandler{Service: service},
			LessonList:     query.LessonListHandler{Service: service},
			OpenedToday:    query.OpenedTodayHandler{Service: service},
			AssetReach:     query.AssetReachHandler{Service: service},

			CourseClasses:  query.CourseClassesHandler{Service: service},
			Progress:       query.ProgressHandler{Service: service},
			CourseStudents: query.CourseStudentsHandler{Service: service},
		},
		service: service,
	}
}

// WithSittings shows a student how far they are with a test lesson's test.
func (a *Application) WithSittings(sittings ports.Sittings) *Application {
	a.service.Sittings = sittings
	return a
}

// WithNotifier supplies the notifier that tells students their class got a
// course, and the logger a failed notification is written to. Without one
// nobody is told.
func (a *Application) WithNotifier(notifier ports.Notifier, logger *slog.Logger) *Application {
	a.service.Notifier, a.service.Logger = notifier, logger
	return a
}

// SetClock replaces the time source. Tests only.
func (a *Application) SetClock(now func() time.Time) { a.service.Now = now }
