package httpx_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"quizzivy/internal/platform/httpx"
)

func breakDown() { panic("index out of range [3] with length 3") }

type panicLine struct {
	Msg       string `json:"msg"`
	Level     string `json:"level"`
	Code      string `json:"code"`
	Panic     string `json:"panic"`
	Stack     string `json:"stack"`
	RequestID string `json:"request_id"`
	Status    int    `json:"status"`
}

func recovering(logs io.Writer, handler http.HandlerFunc) http.Handler {
	logger := slog.New(slog.NewJSONHandler(logs, nil))
	return httpx.RequestID(httpx.Logging(logger)(httpx.Recover(logger)(handler)))
}

func linesOf(t *testing.T, logs *bytes.Buffer) []panicLine {
	t.Helper()
	var lines []panicLine
	for raw := range bytes.Lines(logs.Bytes()) {
		var line panicLine
		if err := json.Unmarshal(raw, &line); err != nil {
			t.Fatalf("log line %q: %v", raw, err)
		}
		lines = append(lines, line)
	}
	return lines
}

func TestAHandlerThatPanicsAnswers500AndIsLoggedUnderTheIDTheClientReads(t *testing.T) {
	var logs bytes.Buffer
	rec := httptest.NewRecorder()
	recovering(&logs, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://my.example.test")
		w.Header().Set("Content-Length", "12")
		breakDown()
	}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app/home", nil))

	var body httpx.Error
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	if rec.Code != http.StatusInternalServerError || body.Error.Code != httpx.CodeInternal || body.Error.Message == "" {
		t.Errorf("answered %d %+v, want 500 with the INTERNAL envelope", rec.Code, body.Error)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got == "" {
		t.Error("the page cannot read the answer: the header the chain had set is gone")
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("the envelope goes out with the Content-Length of another body, %s", got)
	}
	if !strings.Contains(logs.String(), `"code":"HANDLER_PANICKED","request_id":"`+body.Error.RequestID+`","panic":`) {
		t.Errorf("the line does not name the request before the panic's own words:\n%s", logs.String())
	}
	lines := linesOf(t, &logs)
	if len(lines) != 2 {
		t.Fatalf("logged %d lines, want the panic and the request:\n%s", len(lines), logs.String())
	}
	fault, request := lines[0], lines[1]
	if fault.Level != "ERROR" || fault.Code != "HANDLER_PANICKED" || !strings.Contains(fault.Panic, "index out of range") || !strings.Contains(fault.Stack, "tests_test.breakDown") {
		t.Errorf("the panic is logged as %+v", fault)
	}
	if request.Msg != "http" || request.Status != http.StatusInternalServerError {
		t.Errorf("the request is logged as %+v, want status 500", request)
	}
	if id := body.Error.RequestID; id == "" || fault.RequestID != id || request.RequestID != id {
		t.Errorf("the client reads id %q, the panic's line has %q and the request's %q", id, fault.RequestID, request.RequestID)
	}
}

func TestAPanicAfterTheResponseBeganCutsTheConnection(t *testing.T) {
	var logs bytes.Buffer
	done := make(chan struct{})
	chain := recovering(&logs, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"items":[`)
		_ = http.NewResponseController(w).Flush()
		breakDown()
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		chain.ServeHTTP(w, r)
	}))
	defer srv.Close()

	res, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if body, err := io.ReadAll(res.Body); err == nil {
		t.Errorf("half an answer reads as a whole one: %q", body)
	}
	<-done
	lines := linesOf(t, &logs)
	if len(lines) != 2 || lines[0].Code != "HANDLER_PANICKED" || lines[1].Status != http.StatusInternalServerError {
		t.Errorf("logged %+v, want the panic and the request with status 500", lines)
	}
}

func TestAnAbortTheHandlerAskedForIsNotAPanicOfOurs(t *testing.T) {
	var logs bytes.Buffer
	defer func() {
		if fault := recover(); fault != http.ErrAbortHandler {
			t.Errorf("the server got %v, want http.ErrAbortHandler", fault)
		}
		if lines := linesOf(t, &logs); len(lines) != 1 || lines[0].Msg != "http" {
			t.Errorf("logged %+v, want the request alone", lines)
		}
	}()
	recovering(&logs, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/app/home", nil))
}
