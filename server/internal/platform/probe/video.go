package probe

import (
	"errors"
	"fmt"
	"io"
)

// MIMEVideoMP4 is the one video type this package identifies (DG-94).
const MIMEVideoMP4 = "video/mp4"

// VideoHeaderBytes is how much of a file MayBeVideo reads.
const VideoHeaderBytes = 12

// MayBeVideo reports whether a file's first bytes are an MP4 header that a
// video carries: an ftyp box whose major brand is not audio's own (M4A, M4B).
// Phones and recorders put the same brands on audio, so it is a maybe, which
// Video settles once the whole file is here.
func MayBeVideo(head []byte) bool {
	if len(head) < VideoHeaderBytes || string(head[4:8]) != "ftyp" {
		return false
	}
	switch string(head[8:12]) {
	case "isom", "iso2", "mp41", "mp42", "avc1", "M4V ", "dash":
		return true
	}
	return false
}

// Video measures an MP4 file that has a picture track. ok is false for any
// other file, an MP4 of sound alone among them. A file with such a header but
// no readable index or duration fails with ErrUnmeasurable.
func Video(r io.ReaderAt, size int64) (durationMs int, ok bool, err error) {
	head := make([]byte, VideoHeaderBytes)
	if _, err := r.ReadAt(head, 0); err != nil || !MayBeVideo(head) {
		return 0, false, nil
	}
	moov, length, err := findAtom(r, 0, size, "moov")
	if err != nil {
		return 0, true, fmt.Errorf("%w: mp4: %v", ErrUnmeasurable, err)
	}
	picture, err := hasPictureTrack(r, moov, moov+length)
	if err != nil {
		return 0, true, fmt.Errorf("%w: mp4: %v", ErrUnmeasurable, err)
	}
	if !picture {
		return 0, false, nil
	}
	if durationMs, err = mp4Duration(r, size); err != nil {
		return 0, true, fmt.Errorf("%w: %v", ErrUnmeasurable, err)
	}
	return durationMs, true, nil
}

// hasPictureTrack looks for a track (moov/trak) whose handler
// (mdia/hdlr) is "vide".
func hasPictureTrack(r io.ReaderAt, from, until int64) (bool, error) {
	offset := from
	for range maxTracks {
		trak, length, err := findAtom(r, offset, until, "trak")
		if errors.Is(err, errNoAtom) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		handler, err := trackHandler(r, trak, trak+length)
		if err != nil {
			return false, err
		}
		if handler == "vide" {
			return true, nil
		}
		offset = trak + length
	}
	return false, errors.New("too many tracks")
}

// trackHandler reads a track's handler type, or "" for a track that names none.
func trackHandler(r io.ReaderAt, from, until int64) (string, error) {
	mdia, length, err := findAtom(r, from, until, "mdia")
	if errors.Is(err, errNoAtom) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	hdlr, length, err := findAtom(r, mdia, mdia+length, "hdlr")
	if errors.Is(err, errNoAtom) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// Version and flags (4 bytes), pre_defined (4), then the handler type.
	if length < 12 {
		return "", errors.New("short hdlr")
	}
	kind := make([]byte, 4)
	if _, err := r.ReadAt(kind, hdlr+8); err != nil {
		return "", errors.New("unreadable hdlr")
	}
	return string(kind), nil
}
