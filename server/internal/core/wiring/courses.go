package wiring

import (
	"quizzivy/internal/core/adapters"
	assignmentsapp "quizzivy/internal/modules/assignments/application"
	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	coursesapp "quizzivy/internal/modules/courses/application"
	courseshttp "quizzivy/internal/modules/courses/http"
	coursesrepo "quizzivy/internal/modules/courses/repositories"
	mediaapp "quizzivy/internal/modules/media/application"
	mediarepo "quizzivy/internal/modules/media/repositories"
	questionsrepo "quizzivy/internal/modules/questions/repositories"
	testsapp "quizzivy/internal/modules/tests/application"
	testscmd "quizzivy/internal/modules/tests/application/command"
	testsdomain "quizzivy/internal/modules/tests/domain"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	vocabularycmd "quizzivy/internal/modules/vocabulary/application/command"
	vocabularydomain "quizzivy/internal/modules/vocabulary/domain"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/cqrs"
)

// courses keeps a teacher's courses (T-R10.8a), whose lessons play and show
// files of the media library, and whose test lessons are assignments (T-R10.8b).
// Copying a course copies the word lists and tests it uses (T-R10.10).
// A student plays and sees what the lessons open to them hold (T-R10.9).
func courses(dbx db.Context, media *mediaapp.Application) *coursesapp.Application {
	files := adapters.LessonFiles{Media: media}
	app := coursesapp.New(coursesrepo.NewPostgres(dbx, files, adapters.NewLessonAssignments()).WithCopies(lessonCopies()), files).
		WithSittings(adapters.Sittings{Query: assignmentsapp.New(assignmentsrepo.NewPostgres(dbx)).Queries.StudentDetail})
	if media != nil {
		media.WithStudentReach(adapters.LessonReach{Query: app.Queries.AssetReach})
	}
	return app
}

func lessonCopies() adapters.LessonCopies {
	return adapters.LessonCopies{
		Lists: func(scoped db.Context) cqrs.CommandHandler[vocabularycmd.CopyList, vocabularydomain.List] {
			return vocabularyapp.New(vocabularyrepo.NewPostgres(scoped)).Commands.CopyList
		},
		Tests: func(scoped db.Context) cqrs.CommandHandler[testscmd.Copy, testsdomain.Test] {
			questions := questionsrepo.NewPostgres(scoped).WithMedia(adapters.QuestionMedia{})
			return testsapp.New(testStore(scoped, questions, mediarepo.NewPostgres(scoped))).Commands.Copy
		},
	}
}

func coursesTransport(app *coursesapp.Application, media *mediaapp.Application) courseshttp.Courses {
	return courseshttp.NewCourses(app, adapters.CoursesMedia(media))
}
