package support

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"quizzivy/internal/modules/media/application/ports"
	"quizzivy/internal/modules/media/domain"
)

// Arrival is what the transport knows of an upload before its bytes are read.
// DeclaredBytes is the length the request gave with its multipart framing, 0
// when it gave none. MoreTime, when set, is called once for a file that may be
// audio or a video, which takes longer to arrive than the deadline every upload
// has.
type Arrival struct {
	DeclaredBytes int64
	MoreTime      func()
}

// framingBytes is the multipart framing an upload's transport cap allows for.
const framingBytes = 128 << 10

// Intake is one upload as it was received: its bytes in a temporary file,
// and what was read from them. Width and Height are set only for an image
// whose header gave its size. Close removes the file, and frees the place of
// one larger than domain.LargeBytes.
type Intake struct {
	Kind       domain.Kind
	MimeType   string
	Bytes      int64
	DurationMs *int
	Width      *int
	Height     *int
	Checksum   []byte
	file       *os.File
	release    func()
}

// Receive streams body to a temporary file and answers what it holds. It
// copies at most domain.LargeBytes, or the audio and video limit for a file
// whose header either may have, and refuses anything longer before it is
// identified. Past domain.LargeBytes one upload is taken at a time, and another
// is refused with ErrUploadBusy, at once when the request declared its length. It then
// identifies the file by its content, measures it against the size and the
// duration of its kind, and reads an image's pixel size. The caller owns the
// Intake and must Close it.
func (s *Service) Receive(body io.Reader, arrival Arrival) (*Intake, error) {
	tmp, err := os.CreateTemp("", "quizzivy-upload-*")
	if err != nil {
		return nil, fmt.Errorf("media: temp file: %w", err)
	}
	in := &Intake{file: tmp, release: func() {}}
	if err := s.measure(in, body, arrival); err != nil {
		in.Close()
		return nil, err
	}
	return in, nil
}

// copyBody copies the upload to w within the limit its header allows, and
// answers its size.
func (s *Service) copyBody(in *Intake, w io.Writer, body io.Reader, arrival Arrival) (int64, error) {
	head := make([]byte, ports.HeaderBytes)
	n, err := io.ReadFull(body, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return int64(n), fmt.Errorf("media: reading upload: %w", err)
	}
	head = head[:n]
	body = io.MultiReader(bytes.NewReader(head), body)
	limit, tooLarge := s.limitOf(head)
	long := limit > domain.LargeBytes
	if long && arrival.MoreTime != nil {
		arrival.MoreTime()
	}
	held := long && arrival.DeclaredBytes-framingBytes > domain.LargeBytes
	if held && !s.takeLarge(in) {
		return 0, domain.ErrUploadBusy
	}
	size, err := BoundedCopy(w, body, domain.LargeBytes)
	if !errors.Is(err, domain.ErrTooLarge) {
		return size, err
	}
	if !long {
		return size, tooLarge
	}
	if !held && !s.takeLarge(in) {
		return size, domain.ErrUploadBusy
	}
	rest, err := BoundedCopy(w, body, limit-size)
	if errors.Is(err, domain.ErrTooLarge) {
		err = tooLarge
	}
	return size + rest, err
}

// limitOf is how many bytes to take of a file that begins with head, and the
// refusal of one that holds more. A file that neither audio nor a video begins
// like is taken as far as any upload is, and then told what it is.
func (s *Service) limitOf(head []byte) (int64, error) {
	switch {
	case s.Probe.MayBeAudio(head), s.Videos != nil && s.Videos.MayBeVideo(head):
		return max(domain.MaxAudioBytes, domain.MaxVideoBytes), domain.ErrTooLarge
	case SniffImage(head) != "":
		return domain.LargeBytes, domain.ErrImageTooLarge
	}
	return domain.LargeBytes, fmt.Errorf("%w: neither audio, an image nor a video", domain.ErrUnsupportedType)
}

// takeLarge takes the one place for an upload larger than domain.LargeBytes,
// which the Intake holds until it is closed, or answers false when it is taken.
func (s *Service) takeLarge(in *Intake) bool {
	select {
	case s.large <- struct{}{}:
		in.release = func() { <-s.large }
		return true
	default:
		return false
	}
}

func (s *Service) measure(in *Intake, body io.Reader, arrival Arrival) error {
	hasher := sha256.New()
	size, err := s.copyBody(in, io.MultiWriter(in.file, hasher), body, arrival)
	if err != nil {
		return err
	}
	if size == 0 {
		return fmt.Errorf("%w: empty file", domain.ErrUnsupportedType)
	}
	kind, mime, durationMs, err := s.Identify(in.file, size)
	if err != nil {
		return err
	}
	if err := domain.Assets.CheckSize(kind, size); err != nil {
		return err
	}
	if err := domain.Assets.CheckDuration(kind, durationMs); err != nil {
		return err
	}
	in.Kind, in.MimeType, in.Bytes, in.DurationMs, in.Checksum = kind, mime, size, durationMs, hasher.Sum(nil)
	if kind == domain.KindImage && s.Images != nil {
		if width, height, ok := s.Images.Image(in.file, size); ok {
			in.Width, in.Height = &width, &height
		}
	}
	return nil
}

// Body is the received bytes from their first, for the one who stores them.
func (in *Intake) Body() (io.Reader, error) {
	if _, err := in.file.Seek(0, io.SeekStart); err != nil {
		return nil, fmt.Errorf("media: rewind: %w", err)
	}
	return in.file, nil
}

// Close removes the temporary file. It is safe to call more than once.
func (in *Intake) Close() {
	_ = in.file.Close()
	_ = os.Remove(in.file.Name())
	in.release()
	in.release = func() {}
}
