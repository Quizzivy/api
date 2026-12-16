//go:build e2e

package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	identitydomain "quizzivy/internal/modules/identity/domain"
)

// The parts of the harness only the end-to-end tier uses: accounts it makes
// for itself, sign-in variants and the editor's revision check. The query
// review (build tag perf) shares harness_test.go and signs in as the volume
// seed's accounts instead.

func nonce(t *testing.T) string {
	t.Helper()
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// teacher provisions the practice's admin account the way the seed does, and
// returns the credentials a browser would type.
func (w *world) teacher() (email, password string) {
	w.t.Helper()
	return w.createStaff("admin")
}

func (w *world) createStaff(builtinKey string) (email, password string) {
	w.t.Helper()
	password = "nhan-vien-" + nonce(w.t)
	hash, err := identitydomain.Passwords.Hash(context.Background(), password)
	if err != nil {
		w.t.Fatal(err)
	}
	email = builtinKey + "-" + nonce(w.t) + "@example.com"
	tag, err := w.pool.Exec(context.Background(),
		`INSERT INTO app.users (email, full_name, role_id, password_hash)
		 SELECT $1, 'Cô Thương', r.id, $2 FROM app.roles r WHERE r.builtin_key = $3`,
		email, hash, builtinKey)
	if err != nil {
		w.t.Fatalf("staff %s: %v", builtinKey, err)
	}
	if tag.RowsAffected() != 1 {
		w.t.Fatalf("staff %s: no built-in role has that key", builtinKey)
	}
	return email, password
}

// loginSettled signs in as login does and, for an account that must still
// change its temporary password, chooses another, as a person does before
// anything else, so the session can act.
func (c *client) loginSettled(email, password string) map[string]any {
	c.w.t.Helper()
	body := c.login(email, password)
	if user, _ := body["user"].(map[string]any); user["mustChangePassword"] == true {
		c.must(http.StatusNoContent, http.MethodPost, "/auth/change-password", map[string]any{"newPassword": "mat-khau-da-chon-" + nonce(c.w.t)})
	}
	return body
}

func (c *client) signIn(email, password string) (token string, epoch int) {
	c.w.t.Helper()
	c.login(email, password)
	parts := strings.Split(c.token, ".")
	if len(parts) != 3 {
		c.w.t.Fatalf("the access token is not a JWT: %q", c.token)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		c.w.t.Fatal(err)
	}
	var claims struct {
		Epoch int `json:"sep"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		c.w.t.Fatal(err)
	}
	return c.token, claims.Epoch
}

// editQuestion saves body over the question as the editor does: it reads the
// question and sends the updatedAt it read as expectedUpdatedAt, which
// updateQuestion requires since R8 (T-R8.1). The caller's body is not changed.
func (c *client) editQuestion(status int, questionID string, body map[string]any) map[string]any {
	c.w.t.Helper()
	sent := maps.Clone(body)
	sent["expectedUpdatedAt"] = c.must(http.StatusOK, http.MethodGet, "/teacher/questions/"+questionID, nil)["updatedAt"]
	return c.must(status, http.MethodPatch, "/teacher/questions/"+questionID, sent)
}

// questionRevision is the expectedUpdatedAt updateQuestion requires: the
// question's updatedAt when c reaches it, otherwise a fixed instant, so a
// request for a missing or unreachable question is still well formed and
// answers as such.
func (c *client) questionRevision(questionID string) any {
	c.w.t.Helper()
	if got := c.send(http.MethodGet, "/teacher/questions/"+questionID, nil); success(got) {
		return got.json["updatedAt"]
	}
	return "2026-01-01T00:00:00Z"
}

func id(body map[string]any) string {
	return body["id"].(string)
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }
