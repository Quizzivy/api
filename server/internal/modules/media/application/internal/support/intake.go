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
// a video, which takes longer to arrive than the deadline every upload has.
type Arrival struct {
	DeclaredBytes int64
	MoreTime      func()
}

// framingBytes is the multipart framing an upload's transport cap allows for.
const framingBytes = 128 << 10

// Intake is one upload as it was received: its bytes in a temporary file,
// and what was read from them. Width and Height are set only for an image
// whose header gave its size. Close removes the file, and frees the place of
// an upload larger than audio may be.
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
// copies at most the audio limit, or the video limit for a file whose header a
// video may have, and refuses anything longer before it is identified. Past
// the audio limit one upload is taken at a time, and another is refused with
// ErrUploadBusy, at once when the request declared its length. It then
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
	head := make([]byte, ports.VideoHeaderBytes)
	n, err := io.ReadFull(body, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return int64(n), fmt.Errorf("media: reading upload: %w", err)
	}
	body = io.MultiReader(bytes.NewReader(head[:n]), body)
	if s.Videos == nil || !s.Videos.MayBeVideo(head[:n]) {
		return BoundedCopy(w, body, domain.MaxAudioBytes)
	}

	if arrival.MoreTime != nil {
		arrival.MoreTime()
	}
	held := arrival.DeclaredBytes-framingBytes > domain.MaxAudioBytes
	if held && !s.takeLarge(in) {
		return 0, domain.ErrUploadBusy
	}
	size, err := BoundedCopy(w, body, domain.MaxAudioBytes)
	if !errors.Is(err, domain.ErrTooLarge) {
		return size, err
	}
	if !held && !s.takeLarge(in) {
		return size, domain.ErrUploadBusy
	}
	rest, err := BoundedCopy(w, body, domain.MaxVideoBytes-size)
	if errors.Is(err, domain.ErrTooLarge) {
		err = domain.ErrVideoTooLarge
	}
	return size + rest, err
}

// takeLarge takes the one place for an upload larger than audio may be, which
// the Intake holds until it is closed, or answers false when it is taken.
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
