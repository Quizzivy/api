//go:build e2e || perf

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/core"
	"quizzivy/internal/core/wiring"
	"quizzivy/internal/platform/config"
	"quizzivy/internal/platform/db"
)

// This file is shared by the end-to-end tier (build tag e2e) and the query
// review at volume (build tag perf, perf_flow_test.go). The two differ in
// where their database comes from: the e2e TestMain moves every test onto a
// database of its own and sets routeFixtures; the query review runs on the
// seeded database TEST_DATABASE_URL names, and sets appTracer to record the
// statements the application sends.
var (
	// routeFixtures, when set, moves a test's configuration onto the
	// database and buckets the test binary owns.
	routeFixtures func(*config.Config) error
	// appTracer, when set, is attached to the application's own pool.
	appTracer pgx.QueryTracer
)

// world is one whole application, assembled the way cmd/api assembles it,
// served in-process over HTTP against the database TEST_DATABASE_URL names.
type world struct {
	t      *testing.T
	server *httptest.Server
	pool   *pgxpool.Pool
	cfg    config.Config
}

func boot(t *testing.T, configure ...func(*config.Config)) *world {
	t.Helper()
	return bootLogging(t, slog.New(slog.DiscardHandler), configure...)
}

func bootLogging(t *testing.T, logger *slog.Logger, configure ...func(*config.Config)) *world {
	t.Helper()
	return assemble(t, logger, nil, configure...)
}

func assemble(t *testing.T, logger *slog.Logger, options []wiring.Option, configure ...func(*config.Config)) *world {
	t.Helper()
	cfg := e2eConfig(t, configure...)
	ctx := context.Background()
	var app *core.App
	var server *httptest.Server
	var pool *pgxpool.Pool
	t.Cleanup(func() {
		if server != nil {
			server.Close()
		}
		if app != nil {
			app.Close()
		}
		if pool != nil {
			pool.Close()
		}
	})
	poolConfig, err := db.PoolConfig(cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("assemble the application: %v", err)
	}
	poolConfig.ConnConfig.Tracer = appTracer
	appPool, err := db.OpenConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("assemble the application: %v", err)
	}
	app, err = core.NewOnPool(ctx, cfg, logger, appPool, options...)
	if err != nil {
		t.Fatalf("assemble the application: %v", err)
	}
	handler, err := app.Handler()
	if err != nil {
		t.Fatalf("router: %v", err)
	}
	server = httptest.NewServer(handler)
	pool, err = pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	return &world{t: t, server: server, pool: pool, cfg: cfg}
}

func e2eConfig(t *testing.T, configure ...func(*config.Config)) config.Config {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; the end-to-end suite needs a database")
	}
	cfg := config.Config{
		Port:                        "0",
		Env:                         "test",
		DatabaseURL:                 dsn,
		AllowedOrigins:              []string{"http://localhost:5173"},
		MaxConcurrentPasswordHashes: 4,
		JWTSigningKey:               []byte(strings.Repeat("e2e-signing-key-", 2)),
		JoinCodeKey:                 []byte(strings.Repeat("e2e-join-code-k", 2) + "ey"),
		AccessTokenTTL:              15 * time.Minute,
		RefreshTokenTTL:             30 * 24 * time.Hour,
		MediaRetentionSweep:         true,
	}
	for _, c := range configure {
		c(&cfg)
	}
	if routeFixtures != nil {
		if err := routeFixtures(&cfg); err != nil {
			t.Fatalf("fixture storage: %v", err)
		}
	}
	return cfg
}

// client is one browser: its own cookie jar, so refresh cookies stay with it.
type client struct {
	w     *world
	http  *http.Client
	token string
}

func (w *world) browser() *client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		w.t.Fatal(err)
	}
	return &client{w: w, http: &http.Client{Jar: jar}}
}

func (c *client) login(email, password string) map[string]any {
	c.w.t.Helper()
	status, body := c.call(http.MethodPost, "/auth/login", map[string]any{"email": email, "password": password})
	if status != http.StatusOK {
		c.w.t.Fatalf("login %s: status %d: %v", email, status, body)
	}
	c.token = body["accessToken"].(string)
	return body
}

// call sends JSON and decodes JSON; a body of nil sends nothing.
func (c *client) call(method, path string, payload any) (int, map[string]any) {
	c.w.t.Helper()
	var reader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			c.w.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.w.server.URL+path, reader)
	if err != nil {
		c.w.t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.w.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	body := map[string]any{}
	if len(raw) > 0 {
		var decoded any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			c.w.t.Fatalf("%s %s answered %d with a body that is not JSON: %s", method, path, resp.StatusCode, raw)
		}
		if m, ok := decoded.(map[string]any); ok {
			body = m
		} else {
			body["items"] = decoded
		}
	}
	return resp.StatusCode, body
}

func (c *client) must(status int, method, path string, payload any) map[string]any {
	c.w.t.Helper()
	got, body := c.call(method, path, payload)
	if got != status {
		c.w.t.Fatalf("%s %s: status %d, want %d: %v", method, path, got, status, body)
	}
	return body
}
