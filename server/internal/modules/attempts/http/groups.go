package http

import (
	"context"
	"fmt"
	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/attempts/domain"
	mediahttp "quizzivy/internal/modules/media/http"
	testshttp "quizzivy/internal/modules/tests/http"
	"quizzivy/internal/platform/httpapi"
	"quizzivy/internal/platform/httpx"
	"time"
)

// reader is the student a file is signed for, and until when they need it: a
// paper's files last until its deadline, so a recording started late, played
// again or reached after an hour of other questions is not refused part way.
// A result's have no such moment.
type reader struct {
	studentID string
	until     time.Time
}

func (h Attempts) groupAsset(ctx context.Context, who reader, id string) (*openapi.MediaAsset, error) {
	if h.media == nil {
		return nil, httpx.ErrNotImplemented
	}
	signed, err := h.media.MintForStudent(ctx, who.studentID, id, who.until)
	if err != nil {
		return nil, err
	}
	asset, err := h.media.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return &openapi.MediaAsset{
		Id: httpapi.ParseUUID(asset.ID), Kind: openapi.MediaKind(asset.Kind),
		MimeType: openapi.MediaAssetMimeType(asset.MimeType), OriginalFilename: asset.OriginalFilename,
		Bytes: int(asset.Bytes), DurationMs: asset.DurationMs, CreatedAt: asset.CreatedAt, Url: signed.URL,
	}, nil
}

func sharedReviewContext(ctx context.Context, shared *domain.SharedReviewContext, resolve func(context.Context, string) (*openapi.MediaAsset, error)) (*openapi.SharedReviewContext, error) {
	if shared == nil {
		return nil, nil
	}
	groups, err := testshttp.StudentGroups(ctx, shared.Groups, resolve)
	if err != nil {
		return nil, err
	}
	transcripts := shared.Transcripts
	if transcripts == nil {
		transcripts = map[string]string{}
	}
	out := &openapi.SharedReviewContext{Groups: groups, Transcripts: transcripts}
	if shared.AudioPlays != nil {
		out.AudioPlays = &shared.AudioPlays
	}
	return out, nil
}

// signedAssets signs each asset a question's prose shows, in order, through
// sign: a student's paper mints through the reach check, which only frozen
// prompt references pass; a released explanation signs as staff do, because
// the result's policy gate is its only way out (D-064 ruling 6).
func (h Attempts) signedAssets(ctx context.Context, ids []string, sign func(context.Context, string) (*openapi.MediaAsset, error)) ([]openapi.MediaAsset, error) {
	out := make([]openapi.MediaAsset, len(ids))
	for i, id := range ids {
		asset, err := sign(ctx, id)
		if err != nil {
			return nil, err
		}
		out[i] = *asset
	}
	return out, nil
}

// promptAssets signs the images a question's prompt shows for the student
// sitting it; nil when it shows none.
func (h Attempts) promptAssets(ctx context.Context, who reader, ids []string) (*[]openapi.MediaAsset, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	assets, err := h.signedAssets(ctx, ids, func(ctx context.Context, id string) (*openapi.MediaAsset, error) {
		return h.groupAsset(ctx, who, id)
	})
	if err != nil {
		return nil, fmt.Errorf("sign prompt media: %w", err)
	}
	return &assets, nil
}

func (h Attempts) adminGroupAsset(ctx context.Context, id string) (*openapi.MediaAsset, error) {
	if h.media == nil {
		return nil, httpx.ErrNotImplemented
	}
	asset, err := h.media.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	url, err := h.media.SignedURL(ctx, asset)
	if err != nil {
		return nil, err
	}
	out := mediahttp.ToAPIMediaAsset(asset, url)
	return &out, nil
}
