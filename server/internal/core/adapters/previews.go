package adapters

import (
	"context"
	"errors"
	"io"
	"log/slog"

	messagingdomain "quizzivy/internal/modules/messaging/domain"
	"quizzivy/internal/platform/imagesafe"
)

// previewLimits are a message picture's (DG-234): the upload's own bounds of
// 20 MiB and 10000 pixels a side, and the decode budget and scan count every
// image the server decodes keeps to. A picture past the budget, such as a
// 48-megapixel photo, makes no preview and is shown as a chip.
var previewLimits = imagesafe.Limits{
	MaxFileBytes:    messagingdomain.MaxAttachmentBytes,
	MinSide:         1,
	MaxSide:         messagingdomain.MaxImageSide,
	OutSide:         messagingdomain.PreviewSide,
	MaxDecodedBytes: imagesafe.MaxDecodedBytes,
	MaxScans:        imagesafe.MaxScans,
}

// FitProcessor is the part of imagesafe.Processor that MessagingPreviews uses.
type FitProcessor interface {
	Fit(ctx context.Context, body io.Reader, lim imagesafe.Limits) ([]byte, int, int, error)
}

// MessagingPreviews makes a picture's preview for the messaging module's
// Previews port through imagesafe, sharing the server's gate of images
// decoded at once with profile photos and logos. Each way imagesafe refuses a
// picture is messaging's ErrNoPreview; a decoder panic it survived is also
// logged at Warn.
type MessagingPreviews struct {
	Processor FitProcessor
	Log       *slog.Logger
}

func (p MessagingPreviews) Preview(ctx context.Context, picture io.Reader) ([]byte, messagingdomain.ImagePreview, error) {
	data, width, height, err := p.Processor.Fit(ctx, picture, previewLimits)
	switch {
	case err == nil:
		return data, messagingdomain.ImagePreview{Width: width, Height: height}, nil
	case errors.Is(err, imagesafe.ErrTooLarge), errors.Is(err, imagesafe.ErrUnsupported),
		errors.Is(err, imagesafe.ErrUnreadable), errors.Is(err, imagesafe.ErrDimensions):
		if p.Log != nil && errors.Is(err, imagesafe.ErrDecoderPanic) {
			p.Log.WarnContext(ctx, "message picture decoder panicked", "err", err)
		}
		return nil, messagingdomain.ImagePreview{}, errors.Join(messagingdomain.ErrNoPreview, err)
	default:
		return nil, messagingdomain.ImagePreview{}, err
	}
}
