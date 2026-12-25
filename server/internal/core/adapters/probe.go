package adapters

import (
	"errors"
	"io"

	mediadomain "quizzivy/internal/modules/media/domain"
	"quizzivy/internal/platform/probe"
)

// AudioProbe adapts the platform probe to media's AudioProbe port.
type AudioProbe struct{}

func (AudioProbe) MayBeAudio(head []byte) bool { return probe.MayBeAudio(head) }

func (AudioProbe) Audio(r io.ReaderAt, size int64) (string, int, error) {
	mime, durationMs, err := probe.Audio(r, size)
	switch {
	case errors.Is(err, probe.ErrUnsupportedType):
		return "", 0, errors.Join(mediadomain.ErrUnsupportedType, err)
	case errors.Is(err, probe.ErrUnmeasurable):
		return "", 0, errors.Join(mediadomain.ErrUnmeasurable, err)
	}
	return mime, durationMs, err
}

// VideoProbe adapts the platform probe to media's VideoProbe port.
type VideoProbe struct{}

func (VideoProbe) MayBeVideo(head []byte) bool { return probe.MayBeVideo(head) }

func (VideoProbe) Video(r io.ReaderAt, size int64) (string, int, bool, error) {
	durationMs, ok, err := probe.Video(r, size)
	if errors.Is(err, probe.ErrUnmeasurable) {
		err = errors.Join(mediadomain.ErrUnmeasurable, err)
	}
	return probe.MIMEVideoMP4, durationMs, ok, err
}

// ImageProbe adapts the platform probe to media's ImageProbe port.
type ImageProbe struct{}

func (ImageProbe) Image(r io.ReaderAt, size int64) (int, int, bool) {
	return probe.Image(r, size)
}
