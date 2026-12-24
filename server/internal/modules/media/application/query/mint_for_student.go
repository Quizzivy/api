package query

import (
	"context"
	"errors"
	"quizzivy/internal/modules/media/application/internal/support"
	"quizzivy/internal/modules/media/application/model"
	"quizzivy/internal/modules/media/domain"
	"time"
)

// MintForStudent issues a signed URL only for an asset the student can reach
// through an attempt of their own (§11.2) or through content that another
// module keeps (ports.StudentReach). Until, when set, is the moment the student
// stops needing the asset, and the URL lasts until then.
type MintForStudent struct {
	StudentID string
	AssetID   string
	Until     time.Time
}

type MintForStudentHandler struct {
	*support.Service
}

func (s MintForStudentHandler) Handle(ctx context.Context, q MintForStudent) (model.SignedURLResult, error) {
	ok, err := s.reachable(ctx, q)
	if err != nil {
		return model.SignedURLResult{}, err
	}
	if !ok {
		return model.SignedURLResult{}, domain.ErrForbidden
	}

	asset, err := s.Repo.Get(ctx, q.AssetID)
	if errors.Is(err, domain.ErrNotFound) {
		return model.SignedURLResult{}, domain.ErrForbidden
	}
	if err != nil {
		return model.SignedURLResult{}, err
	}
	return s.Mint(ctx, asset, q.Until)
}

func (s MintForStudentHandler) reachable(ctx context.Context, q MintForStudent) (bool, error) {
	ok, err := s.Repo.ReachableByStudent(ctx, q.StudentID, q.AssetID)
	for _, reach := range s.Reach {
		if ok || err != nil {
			break
		}
		ok, err = reach.Reaches(ctx, q.StudentID, q.AssetID)
	}
	return ok, err
}
