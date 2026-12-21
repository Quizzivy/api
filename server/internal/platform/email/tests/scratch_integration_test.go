//go:build integration

package email_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"quizzivy/internal/platform/db"
)

// scratch is the package's own database, made by the first test that asks for
// a pool and dropped by TestMain. A Dispatcher expires, releases, defers,
// counts and sends every due row of app.email_outbox, so on the database the
// other packages write to at the same time it would act on their mail: a row
// of theirs would spend this test's budget or move its counts, and this test
// would close a row they still read.
var scratch struct {
	once sync.Once
	name string
	dsn  string
}

func TestMain(m *testing.M) {
	code := m.Run()
	if scratch.name != "" {
		if err := dropScratch(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

func scratchDSN(t *testing.T) string {
	t.Helper()
	shared := db.TestDSN(t)
	scratch.once.Do(func() { createScratch(t, shared) })
	if scratch.dsn == "" {
		t.Fatal("the package's database could not be created; the first test that asked for it says why")
	}
	return scratch.dsn
}

func createScratch(t *testing.T, shared string) {
	t.Helper()
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(shared)
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL is not a URL: %v", err)
	}
	name := "qvemail_" + hex.EncodeToString(raw)
	if err := execOn(shared, `CREATE DATABASE `+name); err != nil {
		t.Fatalf("creating %s needs CREATEDB on the migrate role (scripts/provision-db.sh): %v", name, err)
	}
	scratch.name = name
	u.Path = "/" + name
	conn, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	if err := goose.Up(conn, db.MigrationsDir(t)); err != nil {
		t.Fatalf("migrating %s: %v", name, err)
	}
	// The last active Admin cannot be deleted, so one stays for the tests that
	// remove an Admin of their own.
	if _, err := conn.Exec(`
		INSERT INTO app.users (email, full_name, role_id, locale)
		SELECT 'standing-admin@example.com', 'Quản trị viên', id, 'vi' FROM app.roles WHERE builtin_key = 'admin'`); err != nil {
		t.Fatalf("the standing Admin: %v", err)
	}
	scratch.dsn = u.String()
}

func dropScratch() error {
	var err error
	for range 3 {
		if err = execOn(os.Getenv("TEST_DATABASE_URL"), `DROP DATABASE IF EXISTS `+scratch.name+` WITH (FORCE)`); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("dropping the scratch database %s: %w", scratch.name, err)
}

func execOn(dsn, statement string) error {
	conn, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.ExecContext(context.Background(), statement)
	return err
}
