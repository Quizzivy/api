package router_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"quizzivy/internal/core/router"
)

type brokenDB struct{}

func (brokenDB) Ping(context.Context) error { panic("the pool is nil") }

func TestAPanicBehindTheRouterAnswersTheEnvelopeTheSPACanRead(t *testing.T) {
	var logs bytes.Buffer
	h, err := router.New(router.Deps{Principals: newFakePrincipals(), DB: brokenDB{}, Tokens: testIssuer(t)},
		slog.New(slog.NewTextHandler(&logs, nil)), []string{allowedOrigin}, "")
	if err != nil {
		t.Fatal(err)
	}
	rec := send(h, http.MethodGet, "/healthz", map[string]string{"Origin": allowedOrigin})
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"code":"INTERNAL"`) {
		t.Errorf("answered %d %s, want 500 with the INTERNAL envelope", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Errorf("Access-Control-Allow-Origin = %q, so the page cannot read the answer", got)
	}
	for _, want := range []string{"HANDLER_PANICKED", "the pool is nil", "status=500"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the log does not hold %s:\n%s", want, logs.String())
		}
	}
}
