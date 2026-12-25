package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

type recorderKey struct{}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	writeErr    error
	mu          sync.Mutex
	fields      []any
}

// AddLogFields adds key-value pairs to the request's log line, which Logging
// writes once the request is answered. Outside Logging it does nothing.
func AddLogFields(ctx context.Context, args ...any) {
	rec, ok := ctx.Value(recorderKey{}).(*statusRecorder)
	if !ok {
		return
	}
	rec.mu.Lock()
	rec.fields = append(rec.fields, args...)
	rec.mu.Unlock()
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	if s.wroteHeader {
		return
	}
	s.wroteHeader = code >= http.StatusOK
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusRecorder) Write(p []byte) (int, error) {
	s.wroteHeader = true
	n, err := s.ResponseWriter.Write(p)
	if err != nil && s.writeErr == nil {
		s.writeErr = err
	}
	return n, err
}

// Logging emits one structured line per request, keyed by the same request id
// the client sees. The status it logs is the last one asked for, so a request
// answered by StatusClientClosedRequest after its response began still reads
// 499, though the connection has carried only the first. It also remembers the
// first failed write of the response, which ClientGone reads. The fields the
// chain added with AddLogFields follow the request's own, and a 429 is logged
// as a warning. A request that ends in a panic has its line too.
func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			defer rec.log(logger, r, start)
			next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), recorderKey{}, rec)))
		})
	}
}

func (s *statusRecorder) log(logger *slog.Logger, r *http.Request, start time.Time) {
	args := []any{
		"method", r.Method,
		"path", r.URL.Path,
		"status", s.status,
		"duration_ms", time.Since(start).Milliseconds(),
		"request_id", RequestIDFromContext(r.Context()),
	}
	s.mu.Lock()
	args = append(args, s.fields...)
	s.mu.Unlock()
	level := slog.LevelInfo
	if s.status == http.StatusTooManyRequests {
		level = slog.LevelWarn
	}
	logger.Log(r.Context(), level, "http", args...)
}
