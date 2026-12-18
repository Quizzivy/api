package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// What a streamed upload may take once its handler asks for more time, for a
// file too large for StreamingReadTimeout on a slow connection. The answer is
// given longer than the body, since the file is stored in between.
const (
	LongUploadReadTimeout  = 15 * time.Minute
	LongUploadWriteTimeout = 17 * time.Minute
)

type uploadKeyType struct{}

// Upload is the transport's side of one streamed request: the length it
// declared, and its deadlines.
type Upload struct {
	DeclaredBytes int64
	moreTime      func()
}

// MoreTime moves the connection's deadlines to LongUploadReadTimeout and
// LongUploadWriteTimeout from now. It does nothing outside a streamed request.
func (u Upload) MoreTime() {
	if u.moreTime != nil {
		u.moreTime()
	}
}

// UploadFromContext answers the streamed request ctx belongs to, or the zero
// Upload.
func UploadFromContext(ctx context.Context) Upload {
	u, _ := ctx.Value(uploadKeyType{}).(Upload)
	return u
}

func withUpload(logger *slog.Logger, w http.ResponseWriter, r *http.Request) *http.Request {
	ctx := r.Context()
	return r.WithContext(context.WithValue(ctx, uploadKeyType{}, Upload{
		DeclaredBytes: max(r.ContentLength, 0),
		moreTime: func() {
			controller, now := http.NewResponseController(w), time.Now()
			if err := controller.SetReadDeadline(now.Add(LongUploadReadTimeout)); err != nil {
				logger.Warn("long_upload_deadline", "err", err, "path", r.URL.Path, "request_id", RequestIDFromContext(ctx))
				return
			}
			if err := controller.SetWriteDeadline(now.Add(LongUploadWriteTimeout)); err != nil {
				logger.Warn("long_upload_deadline", "err", err, "path", r.URL.Path, "request_id", RequestIDFromContext(ctx))
			}
		},
	}))
}
