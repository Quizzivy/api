package wiring

import (
	"quizzivy/internal/core/adapters"
	mediaapp "quizzivy/internal/modules/media/application"
	notificationsapp "quizzivy/internal/modules/notifications/application"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

// vocabulary keeps the word lists and their words (T-R10.4), whose recordings
// the media application reads, and lets a student play those they practise.
// notifications asks it whom to remind to practise (T-R10.6).
func vocabulary(dbx db.Context, media *mediaapp.Application, notifications *notificationsapp.Application) vocabularyhttp.Vocabulary {
	app := vocabularyapp.New(vocabularyrepo.NewPostgres(dbx).WithFiles(adapters.RecordingFiles{})).
		WithRecordings(adapters.Recordings{Kinds: adapters.MediaKinds{Media: media}})
	if media != nil {
		media.WithStudentReach(adapters.WordReach{Query: app.Queries.AssetReach})
	}
	notifications.WithPractice(adapters.Practice{Query: app.Queries.Reminder})
	return vocabularyhttp.NewVocabulary(app)
}
