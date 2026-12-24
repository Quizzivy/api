package probe

import (
	"errors"
	"fmt"
	"io"
)

// ErrUnsupportedType is anything outside §11.1's allowlist.
var ErrUnsupportedType = errors.New("probe: unsupported media type")

// ErrUnmeasurable is a file that sniffs as audio but whose duration cannot be
// read.
var ErrUnmeasurable = errors.New("probe: cannot determine duration")

// The audio MIME types this package identifies, per §11.1's allowlist.
const (
	MIMEMP3 = "audio/mpeg"
	MIMEMP4 = "audio/mp4"
)

// Audio identifies and measures an audio file.
func Audio(r io.ReaderAt, size int64) (mime string, durationMs int, err error) {
	if size <= 0 {
		return "", 0, fmt.Errorf("%w: empty file", ErrUnsupportedType)
	}

	switch sniff(r, size) {
	case MIMEMP3:
		ms, err := mp3Duration(r, size)
		if err != nil {
			return "", 0, fmt.Errorf("%w: %v", ErrUnmeasurable, err)
		}
		return MIMEMP3, ms, nil

	case MIMEMP4:
		ms, err := mp4Duration(r, size)
		if err != nil {
			return "", 0, fmt.Errorf("%w: %v", ErrUnmeasurable, err)
		}
		return MIMEMP4, ms, nil

	default:
		return "", 0, ErrUnsupportedType
	}
}

// MayBeAudio reports whether a file's first bytes are ones Audio measures. An
// MP4 of either kind begins alike, so it is a maybe, which Video settles once
// the whole file is here.
func MayBeAudio(head []byte) bool {
	return len(head) >= HeaderBytes && sniffHead(head) != ""
}

func sniff(r io.ReaderAt, _ int64) string {
	head := make([]byte, HeaderBytes)
	if n, err := r.ReadAt(head, 0); err != nil && n < HeaderBytes {
		return ""
	}
	return sniffHead(head)
}

// sniffHead is the type of the file that begins with head, HeaderBytes long.
func sniffHead(head []byte) string {
	if string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "M4A ", "M4B ", "mp42", "mp41", "isom", "iso2", "dash", "M4V ":
			return MIMEMP4
		default:
			return ""
		}
	}

	if string(head[0:3]) == "ID3" {
		return MIMEMP3
	}
	if _, err := parseFrameHeader(head[0:4]); err == nil {
		return MIMEMP3
	}
	return ""
}
