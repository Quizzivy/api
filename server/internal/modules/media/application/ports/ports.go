package ports

import (
	"context"
	"io"
	"time"
)

// ObjectStore is the slice of internal/storage this package uses.
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, body io.Reader, size int64) error
	Delete(ctx context.Context, key string) error
	SignedURL(ctx context.Context, key string, ttl time.Duration) (string, error)
}

// AudioProbe measures an upload that is not an image: its MIME type and its
// duration, failing with the domain's ErrUnsupportedType or ErrUnmeasurable.
// MayBeAudio reads a file's first HeaderBytes, before the rest has arrived, and
// is false only for a file Audio would call unsupported.
type AudioProbe interface {
	MayBeAudio(head []byte) bool
	Audio(r io.ReaderAt, size int64) (mime string, durationMs int, err error)
}

// VideoProbe tells a video from audio in the same container. MayBeVideo reads
// a file's first HeaderBytes, before the rest has arrived; Video reads
// the whole file, and answers ok false for one that is not a video, or fails
// with the domain's ErrUnmeasurable.
type VideoProbe interface {
	MayBeVideo(head []byte) bool
	Video(r io.ReaderAt, size int64) (mime string, durationMs int, ok bool, err error)
}

// HeaderBytes is how much of a file MayBeAudio and MayBeVideo need.
const HeaderBytes = 12

// ImageProbe reads an image's size in pixels from its header. ok is false
// when the header cannot be read, and the image is then stored without one.
type ImageProbe interface {
	Image(r io.ReaderAt, size int64) (width, height int, ok bool)
}

// StudentReach tells whether a student may play or see an asset through a kind
// of content that another module keeps: a word of a list they practise, say.
type StudentReach interface {
	Reaches(ctx context.Context, studentID, assetID string) (bool, error)
}
