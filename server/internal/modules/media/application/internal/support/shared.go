package support

import (
	"fmt"
	"io"
	"path"
	"quizzivy/internal/modules/media/domain"
	"quizzivy/internal/shared/content"
	"quizzivy/internal/shared/filetype"
	"strings"
	"time"

	"github.com/google/uuid"
)

// SniffImage is §11.1's image allowlist, matched on magic bytes:
// shared/filetype's Image, which message attachments read too.
//
// Extensions and Content-Type are not consulted, for images as for audio: both
// come from the uploader, and the question is what the file is.
func SniffImage(head []byte) string {
	return filetype.Image(head)
}

const copyBuffer = 32 << 10

// BoundedCopy copies at most limit+1 bytes, so exceeding the limit is
// detectable without ever holding limit+n of an attacker's choosing. It reads
// through one small buffer, whatever the size of the upload.
//
// The +1 matters: copying exactly `limit` cannot distinguish a file at the
// limit from one over it, and a file of exactly the limit is one we accept.
func BoundedCopy(dst io.Writer, src io.Reader, limit int64) (int64, error) {
	n, err := io.CopyBuffer(dst, io.LimitReader(src, limit+1), make([]byte, copyBuffer))
	if err != nil {
		return n, fmt.Errorf("media: reading upload: %w", err)
	}
	if n > limit {
		return n, domain.ErrTooLarge
	}
	return n, nil
}

type UploadInput struct {
	Filename   string
	Body       io.Reader
	UploaderID string
	IP         string
	UserAgent  string
}

func ExtensionFor(mime string) string {
	switch mime {
	case "audio/mpeg":
		return ".mp3"
	case "audio/mp4", "audio/aac":
		return ".m4a"
	case "video/mp4":
		return ".mp4"
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	}
	return ""
}

// CheckFilename refuses a file name that SanitiseFilename cannot make storable: one holding U+0000.
func CheckFilename(name string) error {
	if strings.ContainsRune(name, 0) {
		return domain.ErrInvalidFilename
	}
	return nil
}

func SanitiseFilename(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(content.NFC(name)), "\\", "/"))
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == "/" {
		return "tệp-không-tên"
	}
	if r := []rune(name); len(r) > 200 {
		name = string(r[:200])
	}
	return name
}

// DefaultSignedURLTTL is §11.2's ten minutes, to which Lifetime adds the time a
// recording plays. Short because the URL IS the capability: one that outlives
// its purpose cannot be revoked afterwards.
const DefaultSignedURLTTL = 10 * time.Minute

// LongestSignedURL bounds a URL signed until a moment a caller names, such as
// the deadline of an attempt on an assignment that closes weeks from now.
const LongestSignedURL = 12 * time.Hour

// NewAssetID mints the id up front, because the storage key contains it -- the
// object has to be written before the row exists, so the row cannot supply it.
func NewAssetID() (string, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return "", domain.ErrNoID
	}
	return id.String(), nil
}
