package wiring

import (
	"quizzivy/internal/core/adapters"
	mediaapp "quizzivy/internal/modules/media/application"
	vocabularyapp "quizzivy/internal/modules/vocabulary/application"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	vocabularyrepo "quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

// vocabulary keeps the word lists and their words (T-R10.4), whose recordings
// the media application reads.
func vocabulary(dbx db.Context, media *mediaapp.Application) vocabularyhttp.Vocabulary {
	return vocabularyhttp.NewVocabulary(vocabularyapp.New(vocabularyrepo.NewPostgres(dbx)).
		WithRecordings(adapters.Recordings{Kinds: adapters.MediaKinds{Media: media}}))
}
