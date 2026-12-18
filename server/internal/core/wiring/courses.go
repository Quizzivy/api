package wiring

import (
	"quizzivy/internal/core/adapters"
	coursesapp "quizzivy/internal/modules/courses/application"
	courseshttp "quizzivy/internal/modules/courses/http"
	coursesrepo "quizzivy/internal/modules/courses/repositories"
	mediaapp "quizzivy/internal/modules/media/application"
	"quizzivy/internal/platform/db"
)

// courses keeps a teacher's courses (T-R10.8a), whose lessons play and show
// files of the media library.
func courses(dbx db.Context, media *mediaapp.Application) courseshttp.Courses {
	files := adapters.LessonFiles{Media: media}
	return courseshttp.NewCourses(coursesapp.New(coursesrepo.NewPostgres(dbx, files), files), adapters.CoursesMedia(media))
}
