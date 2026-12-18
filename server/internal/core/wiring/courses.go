package wiring

import (
	"quizzivy/internal/core/adapters"
	assignmentsapp "quizzivy/internal/modules/assignments/application"
	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	coursesapp "quizzivy/internal/modules/courses/application"
	courseshttp "quizzivy/internal/modules/courses/http"
	coursesrepo "quizzivy/internal/modules/courses/repositories"
	mediaapp "quizzivy/internal/modules/media/application"
	"quizzivy/internal/platform/db"
)

// courses keeps a teacher's courses (T-R10.8a), whose lessons play and show
// files of the media library, and whose test lessons are assignments (T-R10.8b).
// A student plays and sees what the lessons open to them hold (T-R10.9).
func courses(dbx db.Context, media *mediaapp.Application) *coursesapp.Application {
	files := adapters.LessonFiles{Media: media}
	app := coursesapp.New(coursesrepo.NewPostgres(dbx, files, adapters.NewLessonAssignments()), files).
		WithSittings(adapters.Sittings{Query: assignmentsapp.New(assignmentsrepo.NewPostgres(dbx)).Queries.StudentDetail})
	if media != nil {
		media.WithStudentReach(adapters.LessonReach{Query: app.Queries.AssetReach})
	}
	return app
}

func coursesTransport(app *coursesapp.Application, media *mediaapp.Application) courseshttp.Courses {
	return courseshttp.NewCourses(app, adapters.CoursesMedia(media))
}
