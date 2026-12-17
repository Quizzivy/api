package command

import (
	"context"
	"errors"
	"fmt"

	"quizzivy/internal/modules/messaging/application/internal/support"
	"quizzivy/internal/modules/messaging/domain"
)

// MakePreviews is the backfill of pictures' previews (DG-234): it tries the
// preview of at most Limit pictures that were uploaded before previews
// existed, oldest first, and returns how many it settled. A picture the
// server cannot decode, or whose object is gone, is settled with no preview
// and shown as a chip. A preview is recorded once: when the file was removed
// meanwhile, or another run recorded it first, the object just stored is
// removed again. The first other failure, the store's or the database's,
// stops the batch and is the error, leaving that picture for the next run.
// It is one step of the daily housekeeping, repeated while it returns Limit.
type MakePreviews struct {
	Limit int
}

type MakePreviewsHandler struct {
	*support.Service
}

func (h MakePreviewsHandler) Handle(ctx context.Context, c MakePreviews) (int, error) {
	if c.Limit <= 0 {
		return 0, errors.New("make previews: limit must be positive")
	}
	if h.Files == nil || h.Previews == nil {
		return 0, nil
	}
	sources, err := h.Repo.PreviewsToMake(ctx, c.Limit)
	if err != nil {
		return 0, fmt.Errorf("make previews: %w", err)
	}
	for done, source := range sources {
		made, err := h.make(ctx, source)
		if err != nil {
			return done, fmt.Errorf("make previews: %w", err)
		}
		saved, err := h.Repo.SavePreview(ctx, source.ID, made)
		if made.Key != "" && (err != nil || !saved) {
			_ = h.Files.Delete(ctx, made.Key)
		}
		if err != nil {
			return done, fmt.Errorf("make previews: %w", err)
		}
	}
	return len(sources), nil
}

func (h MakePreviewsHandler) make(ctx context.Context, source domain.PreviewSource) (domain.MadePreview, error) {
	picture, err := h.Files.Open(ctx, source.StorageKey)
	switch {
	case errors.Is(err, domain.ErrObjectMissing):
		return domain.MadePreview{}, nil
	case err != nil:
		return domain.MadePreview{}, err
	}
	defer func() { _ = picture.Close() }()
	return h.MakePreview(ctx, source.ID, picture)
}
