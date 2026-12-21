package query

import (
	"context"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
)

// AssetReach asks whether an asset is the recording of a word in a list the
// student practises, which lets them play it (T-R10.7).
type AssetReach struct {
	StudentID string
	AssetID   string
}

type AssetReachHandler struct{ *support.Service }

func (h AssetReachHandler) Handle(ctx context.Context, q AssetReach) (bool, error) {
	return h.Repo.Practises(ctx, q.StudentID, q.AssetID)
}
