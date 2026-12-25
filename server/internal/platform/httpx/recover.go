package httpx

import (
	"log/slog"
	"net/http"
	"runtime/debug"
)

// WriteInternal answers 500 with the envelope of a failure that is the
// server's own.
func WriteInternal(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusInternalServerError, CodeInternal,
		TextFor(r, "Đã xảy ra lỗi. Vui lòng thử lại.", "Something went wrong. Try again."))
}

// Recover answers a request whose handler panicked with WriteInternal, and
// logs the panic at ERROR with its stack and the request's id. Once the
// response has begun its status can no longer change, so the connection is
// cut instead: a body that simply ended would look complete to the client.
// http.ErrAbortHandler, which asks for that cut, passes through. It belongs
// directly inside Logging, whose line then carries the 500.
func Recover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec, ok := w.(*statusRecorder)
			if !ok {
				rec = &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			}
			defer func() {
				fault := recover()
				if fault == nil {
					return
				}
				if fault == http.ErrAbortHandler {
					panic(fault)
				}
				logger.Error("handler panicked", "code", "HANDLER_PANICKED", "panic", fault,
					"request_id", RequestIDFromContext(r.Context()), "stack", string(debug.Stack()))
				if rec.wroteHeader {
					rec.WriteHeader(http.StatusInternalServerError)
					panic(http.ErrAbortHandler)
				}
				rec.Header().Del("Content-Length")
				rec.Header().Del("Content-Encoding")
				WriteInternal(rec, r)
			}()
			next.ServeHTTP(rec, r)
		})
	}
}
