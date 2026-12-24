package wiring

import (
	"quizzivy/internal/core/adapters"
	coursesapp "quizzivy/internal/modules/courses/application"
	mediaapp "quizzivy/internal/modules/media/application"
	notificationsapp "quizzivy/internal/modules/notifications/application"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

// vocabulary keeps the word lists and their words (T-R10.4), whose recordings
// the media application reads, and lets a student play those they practise.
// notifications asks it whom to remind to practise (T-R10.6), and courses which
// units opened that day (T-V11.14); courses tells it the list of a flashcards
// lesson (T-R10.9).
func vocabulary(dbx db.Context, media *mediaapp.Application, notifications *notificationsapp.Application, courses *coursesapp.Application) (*vocabularyapp.Application, vocabularyhttp.Vocabulary) {
	app := vocabularyapp.New(vocabularyrepo.NewPostgres(dbx).WithFiles(adapters.RecordingFiles{})).
		WithRecordings(adapters.Recordings{Kinds: adapters.MediaKinds{Media: media}}).
		WithLessons(adapters.LessonLists{Query: courses.Queries.LessonList})
	if media != nil {
		media.WithStudentReach(adapters.WordReach{Query: app.Queries.AssetReach})
	}
	notifications.WithPractice(adapters.Practice{Query: app.Queries.Reminder, Courses: courses.Queries.OpenedToday})
	return app, vocabularyhttp.NewVocabulary(app, adapters.VocabularyMedia(media))
}
