package adapters

import (
	"context"
	"errors"

	mediadomain "quizzivy/internal/modules/media/domain"
	questionsdomain "quizzivy/internal/modules/questions/domain"
	"quizzivy/internal/shared/access"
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
