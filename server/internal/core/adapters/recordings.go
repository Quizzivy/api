package adapters

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	mediaapp "quizzivy/internal/modules/media/application"
	mediadomain "quizzivy/internal/modules/media/domain"
	mediarepo "quizzivy/internal/modules/media/repositories"
	questionsdomain "quizzivy/internal/modules/questions/domain"
	vocabularyquery "quizzivy/internal/modules/vocabulary/application/query"
	vocabularydomain "quizzivy/internal/modules/vocabulary/domain"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
)

// Recordings answers the vocabulary module's Recordings port from the media
// application: an audio file the scope may read.
type Recordings struct{ Kinds MediaKinds }

func (r Recordings) Readable(ctx context.Context, scope access.Scope, assetID string) (bool, error) {
	kind, err := r.Kinds.Kind(ctx, scope, assetID)
	if errors.Is(err, questionsdomain.ErrMediaNotFound) {
		return false, nil
	}
	return kind == string(mediadomain.KindAudio), err
}

// RecordingFiles answers the vocabulary repository's Files from the media
// repository: the row lock that a delete and a replacement of the file wait
// for.
type RecordingFiles struct{}

func (RecordingFiles) Lock(ctx context.Context, tx pgx.Tx, assetID string) error {
	err := mediarepo.LockForVersionUse(ctx, tx, assetID)
	if errors.Is(err, mediadomain.ErrNotFound) {
		return vocabularydomain.ErrRecordingNotFound
	}
	return err
}

// VocabularyMedia is the media port for the vocabulary transport, nil when object storage is off.
func VocabularyMedia(app *mediaapp.Application) vocabularyhttp.Media {
	if app == nil {
		return nil
	}
	return Media{app: app}
}

// WordReach answers the media module's StudentReach port from the vocabulary
// application: a student plays the recordings of the words they practise.
type WordReach struct {
	Query cqrs.QueryHandler[vocabularyquery.AssetReach, bool]
}

func (r WordReach) Reaches(ctx context.Context, studentID, assetID string) (bool, error) {
	return r.Query.Handle(ctx, vocabularyquery.AssetReach{StudentID: studentID, AssetID: assetID})
}
