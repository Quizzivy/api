package db_test

import (
	"database/sql"
	"maps"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"quizzivy/internal/platform/db"
)

// §13.7 requires every migration to have a Down that actually works. This is
// what makes that true rather than aspirational: up -> down -> up must leave a
// byte-identical schema, and the intermediate state must be genuinely empty.
//
// An unreversible migration is cheap to fix on the day it is written and
// expensive months later, when the only way to test a change is against
// production-shaped data.

func openMigrate(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := sql.Open("pgx", db.TestDSN(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("dialect: %v", err)
	}
	goose.SetLogger(goose.NopLogger())
	return conn
}

// schemaSnapshot captures everything migrations create in `app`, ordered
// deterministically so two runs are comparable as strings.
func schemaSnapshot(t *testing.T, conn *sql.DB) string {
	t.Helper()
	const q = `
WITH types AS (
  SELECT 'type ' || t.typname || ' = ' ||
         coalesce((SELECT string_agg(e.enumlabel, ',' ORDER BY e.enumsortorder)
                   FROM pg_enum e WHERE e.enumtypid = t.oid), '') AS line
  FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
  WHERE n.nspname = 'app' AND t.typtype = 'e'
),
funcs AS (
  SELECT 'func ' || p.proname || '(' || pg_get_function_identity_arguments(p.oid) || ') ' ||
         CASE p.provolatile WHEN 'i' THEN 'immutable' WHEN 's' THEN 'stable' ELSE 'volatile' END AS line
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
  WHERE n.nspname = 'app'
),
tables AS (
  SELECT 'table ' || c.relname || '(' ||
         (SELECT string_agg(a.attname || ':' || format_type(a.atttypid, a.atttypmod) ||
                            CASE WHEN a.attnotnull THEN ' NOT NULL' ELSE '' END, ', '
                            ORDER BY a.attnum)
          FROM pg_attribute a WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped)
         || ')' AS line
  FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
  WHERE n.nspname = 'app' AND c.relkind = 'r'
),
indexes AS (
  SELECT 'index ' || indexname || ' = ' || indexdef AS line
  FROM pg_indexes WHERE schemaname = 'app'
),
constraints AS (
  SELECT 'constraint ' || c.conname || ' = ' || pg_get_constraintdef(c.oid) AS line
  FROM pg_constraint c JOIN pg_namespace n ON n.oid = c.connamespace
  WHERE n.nspname = 'app'
)
SELECT coalesce(string_agg(line, E'\n' ORDER BY line), '')
FROM (
  SELECT line FROM types
  UNION ALL SELECT line FROM funcs
  UNION ALL SELECT line FROM tables
  UNION ALL SELECT line FROM indexes
  UNION ALL SELECT line FROM constraints
) all_objects;`

	var snapshot string
	if err := conn.QueryRow(q).Scan(&snapshot); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	return snapshot
}

// scratchDatabase creates a database of its own for the destructive round trip
// and drops it afterwards.
func scratchDatabase(t *testing.T) string {
	t.Helper()
	admin, err := sql.Open("pgx", db.TestDSN(t))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = admin.Close() }()
	if err := admin.Ping(); err != nil {
		t.Fatalf("ping: %v", err)
	}
	const name = "quizzivy_migrate_check"
	if _, err := admin.Exec(`DROP DATABASE IF EXISTS ` + name); err != nil {
		t.Fatalf("dropping a leftover %s: %v", name, err)
	}
	if _, err := admin.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatalf("creating %s: %v\n\n"+
			"The migrate role needs CREATEDB for this test. Re-run provisioning\n"+
			"(`make db-provision`, or ALTER ROLE quizzivy_migrate CREATEDB).", name, err)
	}
	t.Cleanup(func() {
		cleanup, err := sql.Open("pgx", db.TestDSN(t))
		if err != nil {
			return
		}
		defer func() { _ = cleanup.Close() }()
		_, _ = cleanup.Exec(`DROP DATABASE IF EXISTS ` + name)
	})

	return swapDatabase(t, db.TestDSN(t), name)
}

// swapDatabase rewrites the database name in a DSN, leaving everything else --
// credentials, host, sslmode -- exactly as configured.
func swapDatabase(t *testing.T, dsn, name string) string {
	t.Helper()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL is not a URL: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func TestMigrationsAreReversible(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 not set; skipping the destructive migration round trip " +
			"(it creates and drops a scratch database)")
	}

	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatalf("open scratch: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.Ping(); err != nil {
		t.Fatalf("ping scratch: %v", err)
	}
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatalf("dialect: %v", err)
	}
	goose.SetLogger(goose.NopLogger())

	dir := db.MigrationsDir(t)

	if err := goose.Up(conn, dir); err != nil {
		t.Fatalf("first up: %v", err)
	}
	before := schemaSnapshot(t, conn)
	if before == "" {
		t.Fatal("snapshot is empty after `up`; the query or the migrations are wrong")
	}

	if err := goose.Reset(conn, dir); err != nil {
		t.Fatalf("reset: %v", err)
	}
	empty := schemaSnapshot(t, conn)
	if empty != "" {
		t.Errorf("`down` left objects behind in schema app:\n%s", empty)
	}
	var schemas int
	if err := conn.QueryRow(
		`SELECT count(*) FROM information_schema.schemata WHERE schema_name = 'app'`,
	).Scan(&schemas); err != nil {
		t.Fatalf("schema check: %v", err)
	}
	if schemas != 0 {
		t.Error("schema app survived `down`")
	}

	if err := goose.Up(conn, dir); err != nil {
		t.Fatalf("second up: %v", err)
	}
	after := schemaSnapshot(t, conn)

	if before != after {
		t.Errorf("schema differs after up -> down -> up\n--- before ---\n%s\n--- after ---\n%s", before, after)
	}
}

func TestFoundationObjectsExist(t *testing.T) {
	conn := openMigrate(t)
	if err := goose.Up(conn, db.MigrationsDir(t)); err != nil {
		t.Fatalf("up: %v", err)
	}

	var enums int
	if err := conn.QueryRow(`
		SELECT count(*) FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace
		WHERE n.nspname = 'app' AND t.typtype = 'e'`).Scan(&enums); err != nil {
		t.Fatal(err)
	}
	if enums != 7 {
		t.Errorf("found %d enum types in app, want 7 (§13.2 plus D-15, less user_role since T-R3.1, plus F1's assignment_mode)", enums)
	}

	for _, fn := range []string{"immutable_unaccent", "set_updated_at"} {
		var n int
		if err := conn.QueryRow(`
			SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
			WHERE n.nspname = 'app' AND p.proname = $1`, fn).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			t.Errorf("app.%s() is missing", fn)
		}
	}
}

// The sharing files (00159 to 00161, T-R7.1), and the version before them.
const (
	beforeSharing int64 = 158
	sharing       int64 = 161
)

// TestTheSharingFilesApplyOverPopulatedTablesAndRollBack runs 00159 to 00161
// over a test and a question that already exist, as production's do, then
// walks them down and up again: the columns arrive NULL, the Down removes the
// tables and the columns, and a second Up restores them.
func TestTheSharingFilesApplyOverPopulatedTablesAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, beforeSharing); err != nil {
		t.Fatal(err)
	}
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		newDraftTest(t, tx, f.adminID)
		newQuestion(t, tx, f.adminID, "short_answer", "Câu có trước R7")
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})

	present := func() (tables, columns int) {
		t.Helper()
		if err := conn.QueryRow(`SELECT
			(SELECT count(*) FROM information_schema.tables WHERE table_schema = 'app'
			    AND table_name IN ('question_sets', 'question_set_items', 'content_shares')),
			(SELECT count(*) FROM information_schema.columns WHERE table_schema = 'app'
			    AND table_name IN ('tests', 'questions') AND column_name = 'updated_by')`).Scan(&tables, &columns); err != nil {
			t.Fatal(err)
		}
		return tables, columns
	}
	if err := goose.UpTo(conn, dir, sharing); err != nil {
		t.Fatalf("up over populated tables: %v", err)
	}
	if tables, columns := present(); tables != 3 || columns != 2 {
		t.Fatalf("after up: %d tables and %d columns, want 3 and 2", tables, columns)
	}
	var filled int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM app.tests WHERE updated_by IS NOT NULL)
		+ (SELECT count(*) FROM app.questions WHERE updated_by IS NOT NULL)`).Scan(&filled); err != nil {
		t.Fatal(err)
	}
	if filled != 0 {
		t.Errorf("%d existing rows gained an updated_by", filled)
	}
	if err := goose.DownTo(conn, dir, beforeSharing); err != nil {
		t.Fatalf("down: %v", err)
	}
	if tables, columns := present(); tables != 0 || columns != 0 {
		t.Fatalf("after down: %d tables and %d columns left", tables, columns)
	}
	if err := goose.UpTo(conn, dir, sharing); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if tables, columns := present(); tables != 3 || columns != 2 {
		t.Errorf("after the second up: %d tables and %d columns, want 3 and 2", tables, columns)
	}
}

// The messaging files (00162 to 00167, T-R7.9): the sixth switch, then the five tables.
const messaging int64 = 167

// TestTheMessagingFilesFillTheTiesAndRollBack runs 00162 to 00167 over a class
// that already has a member and a past: a student who joined with a code and
// left, whose class.member_enrolled row is all that is left of it, and a
// student staff added and removed, whose class.member_added row names the
// class only. The fill ties the class's teacher to the first two, since the
// earliest moment known, and cannot know the third (O-R7.8). Then the files go
// down, taking the tables and a saved message.received switch with them, and
// come up again.
func TestTheMessagingFilesFillTheTiesAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, sharing); err != nil {
		t.Fatal(err)
	}
	var teacher, member, joinedAndLeft, addedAndLeft, class string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, member, class = f.adminID, f.studentID, f.classID
		student := func(name string) string {
			var id string
			if err := tx.QueryRow(`INSERT INTO app.users (email, full_name, role_id)
				VALUES ($1 || '-' || uuidv7() || '@example.com', $1, (SELECT id FROM app.roles WHERE builtin_key = 'student')) RETURNING id`, name).Scan(&id); err != nil {
				t.Fatal(err)
			}
			return id
		}
		joinedAndLeft, addedAndLeft = student("joined"), student("added")
		mustExec(t, tx, `INSERT INTO app.class_members (class_id, user_id, joined_via, joined_at, added_by)
			VALUES ($1, $2, 'admin', '2026-09-01T08:00:00Z', $3)`, class, member, teacher)
		mustExec(t, tx, `INSERT INTO app.audit_log (actor_user_id, action, entity, entity_id, occurred_at, diff) VALUES
			($2::uuid, 'class.member_enrolled', 'class_member', $1::uuid, '2026-08-01T08:00:00Z', jsonb_build_object('class_id', $1::text, 'user_id', $2::text, 'join_code_id', uuidv7()::text)),
			($2::uuid, 'class.member_enrolled', 'class_member', $1::uuid, '2026-08-15T08:00:00Z', jsonb_build_object('class_id', $1::text, 'user_id', $2::text, 'join_code_id', uuidv7()::text)),
			($3::uuid, 'class.member_enrolled', 'class_member', $1::uuid, '2026-07-01T08:00:00Z', jsonb_build_object('class_id', $1::text, 'user_id', $3::text, 'join_code_id', uuidv7()::text)),
			($3::uuid, 'class.member_enrolled', 'class_member', $1::uuid, now(), '{"class_id": "not-a-uuid", "user_id": 7}'),
			($4::uuid, 'class.member_added', 'class_member', $1::uuid, now(), NULL),
			($4::uuid, 'class.member_removed', 'class_member', $1::uuid, now(), NULL)`, class, joinedAndLeft, member, teacher)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})

	present := func() (tables int) {
		t.Helper()
		if err := conn.QueryRow(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'app'
			AND table_name IN ('message_attachments', 'conversations', 'messages', 'conversation_reads', 'messaging_ties')`).Scan(&tables); err != nil {
			t.Fatal(err)
		}
		return tables
	}
	if err := goose.UpTo(conn, dir, messaging); err != nil {
		t.Fatalf("up over populated tables: %v", err)
	}
	if n := present(); n != 5 {
		t.Fatalf("after up: %d tables, want 5", n)
	}
	rows, err := conn.Query(`SELECT student_id::text, since FROM app.messaging_ties WHERE staff_id = $1`, teacher)
	if err != nil {
		t.Fatal(err)
	}
	ties := map[string]time.Time{}
	for rows.Next() {
		var student string
		var since time.Time
		if err := rows.Scan(&student, &since); err != nil {
			t.Fatal(err)
		}
		ties[student] = since
	}
	_ = rows.Close()
	want := map[string]time.Time{
		member:        time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC),
		joinedAndLeft: time.Date(2026, 8, 1, 8, 0, 0, 0, time.UTC),
	}
	if len(ties) != len(want) {
		t.Errorf("the fill tied the teacher to %v, want the member and the student who joined and left", ties)
	}
	for student, since := range want {
		if got, ok := ties[student]; !ok || !got.Equal(since) {
			t.Errorf("tie to %s since %v (%v), want since %v", student, got, ok, since)
		}
	}
	if _, ok := ties[addedAndLeft]; ok {
		t.Error("a student staff added and removed is tied; their audit rows name no student")
	}
	if _, err := conn.Exec(`INSERT INTO app.notification_preferences (user_id, event, in_app) VALUES ($1, 'message.received', false)`, member); err != nil {
		t.Fatalf("the sixth switch is refused: %v", err)
	}

	if err := goose.DownTo(conn, dir, sharing); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := present(); n != 0 {
		t.Fatalf("after down: %d messaging tables left", n)
	}
	var switches int
	if err := conn.QueryRow(`SELECT count(*) FROM app.notification_preferences WHERE user_id = $1`, member).Scan(&switches); err != nil || switches != 0 {
		t.Errorf("after down the student keeps %d switches (%v), want the message.received row gone", switches, err)
	}
	if _, err := conn.Exec(`INSERT INTO app.notification_preferences (user_id, event, in_app) VALUES ($1, 'message.received', false)`, member); !db.IsCheckViolation(err, "notification_preferences_event_check") {
		t.Errorf("after down message.received is %v, want R4's check to refuse it", err)
	}
	if err := goose.UpTo(conn, dir, messaging); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if n := present(); n != 5 {
		t.Errorf("after the second up: %d tables, want 5", n)
	}
}

// TestTheTieFileDeletesTheAnonymisedAccountsTiesAndRollsBack runs 00169 over
// a teacher tied to an anonymised student, as 00167's fill ties one, and to
// one who is not. The anonymised student's tie goes and the other stays. Down
// gives the triggers 00167's bodies back, which tie an anonymised member
// again, and up runs a second time.
func TestTheTieFileDeletesTheAnonymisedAccountsTiesAndRollsBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, tieFile int64 = 168, 169
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var teacher, kept, gone, class string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, kept, class = f.adminID, f.studentID, f.classID
		if err := tx.QueryRow(`INSERT INTO app.users (email, full_name, role_id)
			VALUES ('gone-' || uuidv7() || '@example.com', 'Học viên', (SELECT id FROM app.roles WHERE builtin_key = 'student')) RETURNING id`).Scan(&gone); err != nil {
			t.Fatal(err)
		}
		mustExec(t, tx, `UPDATE app.users SET email = 'anonymous-' || id::text || '@anonymous.invalid', disabled_at = now() WHERE id = $1`, gone)
		mustExec(t, tx, `INSERT INTO app.messaging_ties (staff_id, student_id) VALUES ($1, $2), ($1, $3)`, teacher, kept, gone)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	tiedTo := func() map[string]bool {
		t.Helper()
		rows, err := conn.Query(`SELECT student_id::text FROM app.messaging_ties WHERE staff_id = $1`, teacher)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]bool{}
		for rows.Next() {
			var student string
			if err := rows.Scan(&student); err != nil {
				t.Fatal(err)
			}
			out[student] = true
		}
		return out
	}
	if err := goose.UpTo(conn, dir, tieFile); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := tiedTo(); !got[kept] || got[gone] || len(got) != 1 {
		t.Errorf("after up the teacher is tied to %v, want %s alone", got, kept)
	}

	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, tx, `INSERT INTO app.class_members (class_id, user_id, joined_via, added_by) VALUES ($1, $2, 'admin', $3)`, class, gone, teacher)
	mustExec(t, tx, `SET CONSTRAINTS app.class_members_fill_messaging_ties IMMEDIATE`)
	var back bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM app.messaging_ties WHERE staff_id = $1 AND student_id = $2)`, teacher, gone).Scan(&back); err != nil {
		t.Fatal(err)
	}
	_ = tx.Rollback()
	if !back {
		t.Error("after down the member trigger still leaves an anonymised member out, want 00167's body back")
	}
	if err := goose.UpTo(conn, dir, tieFile); err != nil {
		t.Fatalf("second up: %v", err)
	}
}

// TestTheWidenedSwitchesTakeTheWeeklySummaryAndRollBack runs 00170, T-R7.13's
// widen_notification_preference_events, over saved switches. Up admits
// summary.weekly beside 00162's message.received, which is the plan's
// seven-key list. Its Down deletes the summary.weekly rows and keeps the
// message.received ones under 00162's six keys; 00162's own Down then deletes
// those and restores R4's five, so the two Downs together are the plan's one.
func TestTheWidenedSwitchesTakeTheWeeklySummaryAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, widened, beforeSixth int64 = 169, 170, 161
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var teacher, student string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, student = f.adminID, f.studentID
		mustExec(t, tx, `INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES
			($1, 'attempt.flagged', true, false), ($2, 'message.received', false, false)`, teacher, student)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	weekly := func() error {
		_, err := conn.Exec(`INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES ($1, 'summary.weekly', false, true)`, teacher)
		return err
	}
	if err := weekly(); !db.IsCheckViolation(err, "notification_preferences_event_check") {
		t.Fatalf("before 00170 summary.weekly is %v, want the check to refuse it", err)
	}
	if err := goose.UpTo(conn, dir, widened); err != nil {
		t.Fatalf("up over saved switches: %v", err)
	}
	if err := weekly(); err != nil {
		t.Fatalf("after 00170 summary.weekly is refused: %v", err)
	}
	var definition string
	if err := conn.QueryRow(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'notification_preferences_event_check'`).Scan(&definition); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"attempt.submitted", "attempt.flagged", "assignment.closing", "assignment.due_soon", "result.ready", "message.received", "summary.weekly"} {
		if !strings.Contains(definition, "'"+event+"'") {
			t.Errorf("the widened check %s lacks %s", definition, event)
		}
	}
	if strings.Contains(definition, "NOT VALID") {
		t.Errorf("the widened check was left unvalidated: %s", definition)
	}
	events := func() []string {
		t.Helper()
		rows, err := conn.Query(`SELECT event FROM app.notification_preferences WHERE user_id IN ($1, $2) ORDER BY event`, teacher, student)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var e string
			if err := rows.Scan(&e); err != nil {
				t.Fatal(err)
			}
			out = append(out, e)
		}
		return out
	}
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := events(); !slices.Equal(got, []string{"attempt.flagged", "message.received"}) {
		t.Errorf("after 00170's down the switches are %v, want the weekly summary's row gone and the others kept", got)
	}
	if err := weekly(); !db.IsCheckViolation(err, "notification_preferences_event_check") {
		t.Errorf("after 00170's down summary.weekly is %v, want 00162's check to refuse it", err)
	}
	if err := goose.DownTo(conn, dir, beforeSixth); err != nil {
		t.Fatalf("down past 00162: %v", err)
	}
	if got := events(); !slices.Equal(got, []string{"attempt.flagged"}) {
		t.Errorf("after both downs the switches are %v, want R4's alone", got)
	}
	if err := goose.UpTo(conn, dir, widened); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if err := weekly(); err != nil {
		t.Errorf("after the second up summary.weekly is refused: %v", err)
	}
}

// TestTheSwitchesTakeThePracticeReminderAndRollBack runs 00198 over saved
// switches: Up admits practice.reminder beside 00170's seven keys, and Down
// deletes its rows alone and refuses it again.
func TestTheSwitchesTakeThePracticeReminderAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, widened int64 = 197, 198
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var student string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		student = f.studentID
		mustExec(t, tx, `INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES ($1, 'summary.weekly', false, false)`, student)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	remind := func() error {
		_, err := conn.Exec(`INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES ($1, 'practice.reminder', false, false)`, student)
		return err
	}
	kept := func() (events string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT string_agg(event, ' ' ORDER BY event) FROM app.notification_preferences WHERE user_id = $1`, student).Scan(&events); err != nil {
			t.Fatal(err)
		}
		return events
	}
	definition := func() (check string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'notification_preferences_event_check'`).Scan(&check); err != nil {
			t.Fatal(err)
		}
		return check
	}
	seven := definition()
	if err := remind(); !db.IsCheckViolation(err, "notification_preferences_event_check") {
		t.Fatalf("before 00198 practice.reminder is %v, want the check to refuse it", err)
	}
	for round := range 2 {
		if err := goose.UpTo(conn, dir, widened); err != nil {
			t.Fatalf("up %d: %v", round, err)
		}
		if check := definition(); strings.Contains(check, "NOT VALID") || !strings.Contains(check, "'summary.weekly'") {
			t.Errorf("the widened check is %s", check)
		}
		if err := remind(); err != nil {
			t.Fatalf("after 00198 practice.reminder is refused: %v", err)
		}
		if err := goose.DownTo(conn, dir, before); err != nil {
			t.Fatalf("down %d: %v", round, err)
		}
		if got := kept(); got != "summary.weekly" {
			t.Errorf("after the down the switches are %s, want the reminder's row alone gone", got)
		}
		if got := definition(); got != seven {
			t.Errorf("after the down the check is %s, want 00170's %s", got, seven)
		}
	}
}

// TestTheSwitchesOfOpeningsSessionsAndColleaguesRollBack runs 00206 over saved
// switches: Up admits the three beside 00198's eight and gives whoever saved
// Test due soon the same value for the notices it no longer governs. Down
// deletes the three's rows alone and restores 00198's check.
func TestTheSwitchesOfOpeningsSessionsAndColleaguesRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, widened int64 = 205, 206
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var teacher, student string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, student = f.adminID, f.studentID
		mustExec(t, tx, `INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES
			($1, 'attempt.flagged', true, false), ($2, 'assignment.due_soon', false, false), ($2, 'result.ready', true, true)`, teacher, student)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	saved := func() (rows string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT string_agg(event || '=' || in_app || '/' || email, ' ' ORDER BY user_id = $1::uuid DESC, event)
			FROM app.notification_preferences WHERE user_id IN ($1, $2)`, teacher, student).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	definition := func() (check string) {
		t.Helper()
		if err := conn.QueryRow(`SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'notification_preferences_event_check'`).Scan(&check); err != nil {
			t.Fatal(err)
		}
		return check
	}
	add := func(event string) error {
		_, err := conn.Exec(`INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES ($1, $2, false, false)`, teacher, event)
		return err
	}
	eight, rows := definition(), saved()
	three := []string{"assignment.opened", "session.changed", "content.shared"}
	for _, event := range three {
		if err := add(event); !db.IsCheckViolation(err, "notification_preferences_event_check") {
			t.Fatalf("before 00206 %s is %v, want the check to refuse it", event, err)
		}
	}
	for round := range 2 {
		if err := goose.UpTo(conn, dir, widened); err != nil {
			t.Fatalf("up %d: %v", round, err)
		}
		if strings.Contains(definition(), "NOT VALID") {
			t.Errorf("the widened check was left unvalidated: %s", definition())
		}
		if got, want := saved(), "attempt.flagged=true/false assignment.due_soon=false/false assignment.opened=false/false result.ready=true/true"; got != want {
			t.Errorf("after up the switches are %s, want %s", got, want)
		}
		for _, event := range three {
			if err := add(event); err != nil {
				t.Errorf("after 00206 %s is refused: %v", event, err)
			}
		}
		if err := goose.DownTo(conn, dir, before); err != nil {
			t.Fatalf("down %d: %v", round, err)
		}
		if got := saved(); got != rows {
			t.Errorf("after down the switches are %s, want %s", got, rows)
		}
		if got := definition(); got != eight {
			t.Errorf("after down the check is %s, want 00198's %s", got, eight)
		}
	}
}

// TestThePreR7SwitchesGetTheDecksEmailAndUpRunsAgain runs 00171 over the rows
// R4's settings page saved, each with email false. A staff member's switches
// whose email the deck draws on are turned on, those it draws off stay off,
// and a row set to true through the API is kept. A student's email becomes
// their in-app switch. Down leaves the rows, and up runs a second time.
func TestThePreR7SwitchesGetTheDecksEmailAndUpRunsAgain(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, reset int64 = 170, 171
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var teacher, student string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, student = f.adminID, f.studentID
		mustExec(t, tx, `INSERT INTO app.notification_preferences (user_id, event, in_app, email) VALUES
			($1, 'attempt.flagged', true, false), ($1, 'message.received', false, false), ($1, 'attempt.submitted', true, false),
			($1, 'assignment.closing', true, true), ($2, 'result.ready', true, false), ($2, 'assignment.due_soon', false, true)`, teacher, student)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	emails := func() map[string]bool {
		t.Helper()
		rows, err := conn.Query(`SELECT CASE WHEN user_id = $1 THEN 'staff ' ELSE 'student ' END || event, email
			FROM app.notification_preferences WHERE user_id IN ($1, $2)`, teacher, student)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]bool{}
		for rows.Next() {
			var key string
			var on bool
			if err := rows.Scan(&key, &on); err != nil {
				t.Fatal(err)
			}
			out[key] = on
		}
		return out
	}
	want := map[string]bool{
		"staff attempt.flagged": true, "staff message.received": true, "staff attempt.submitted": false,
		"staff assignment.closing": true, "student result.ready": true, "student assignment.due_soon": false,
	}
	if err := goose.UpTo(conn, dir, reset); err != nil {
		t.Fatalf("up: %v", err)
	}
	if got := emails(); !maps.Equal(got, want) {
		t.Errorf("after 00171 the email switches are %v, want %v", got, want)
	}
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	if got := emails(); !maps.Equal(got, want) {
		t.Errorf("after 00171's down the email switches are %v, want them left as up wrote them", got)
	}
	if err := goose.UpTo(conn, dir, reset); err != nil {
		t.Fatalf("second up: %v", err)
	}
}

// TestTheSuppressionListComesAndGoesWithItsMigration runs 00172 up, down and
// up again on a database whose outbox already holds mail: Down drops the
// table, rows included, and leaves the outbox alone.
func TestTheSuppressionListComesAndGoesWithItsMigration(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, suppressions int64 = 171, 172
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`INSERT INTO app.email_outbox (to_address, template, locale) VALUES ('waiting@example.com', 'account_invite', 'vi')`); err != nil {
		t.Fatal(err)
	}
	present := func() bool {
		t.Helper()
		var table *string
		if err := conn.QueryRow(`SELECT to_regclass('app.email_suppressions')::text`).Scan(&table); err != nil {
			t.Fatal(err)
		}
		return table != nil
	}
	if present() {
		t.Fatal("the list exists before 00172")
	}
	if err := goose.UpTo(conn, dir, suppressions); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := conn.Exec(`INSERT INTO app.email_suppressions (address, reason, provider_event_id) VALUES ('waiting@example.com', 'bounced', 'msg_1')`); err != nil {
		t.Fatalf("after up a suppression is refused: %v", err)
	}
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	var waiting int
	if err := conn.QueryRow(`SELECT count(*) FROM app.email_outbox WHERE to_address = 'waiting@example.com'`).Scan(&waiting); err != nil || waiting != 1 || present() {
		t.Errorf("after down: list present %v, outbox rows %d %v; want the list gone and the outbox kept", present(), waiting, err)
	}
	if err := goose.UpTo(conn, dir, suppressions); err != nil {
		t.Fatalf("second up: %v", err)
	}
	var listed int
	if err := conn.QueryRow(`SELECT count(*) FROM app.email_suppressions`).Scan(&listed); err != nil || listed != 0 {
		t.Errorf("after the second up the list holds %d rows (%v), want an empty table", listed, err)
	}
}

// TestTheDecisionEmailGrantsComeAndGoWithTheirMigration runs 00173 up, down
// and up again: Down revokes exactly what Up granted, so the maintenance role
// holds 00172's grants again, and drops the outbox guard with its function.
func TestTheDecisionEmailGrantsComeAndGoWithTheirMigration(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, grants int64 = 172, 173
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	held := func() map[string]string {
		t.Helper()
		rows, err := conn.Query(maintenanceGrantsQuery, maintenanceRole)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]string{}
		for rows.Next() {
			var table, priv, columns string
			if err := rows.Scan(&table, &priv, &columns); err != nil {
				t.Fatal(err)
			}
			out[table+" "+priv] = columns
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	guarded := func() bool {
		t.Helper()
		var guard *string
		if err := conn.QueryRow(`SELECT to_regprocedure('app.email_outbox_maintenance_guard()')::text`).Scan(&guard); err != nil {
			t.Fatal(err)
		}
		return guard != nil
	}
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	was := held()
	if err := goose.UpTo(conn, dir, grants); err != nil {
		t.Fatalf("up: %v", err)
	}
	if now := held(); now["email_outbox INSERT"] == "" || !guarded() {
		t.Fatalf("after up the role holds %v and the guard exists %v", now, guarded())
	}
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	if after := held(); !maps.Equal(after, was) || guarded() {
		t.Errorf("after down the role holds %v, want %v; the guard exists %v", after, was, guarded())
	}
	if err := goose.UpTo(conn, dir, grants); err != nil {
		t.Fatalf("second up: %v", err)
	}
}

// The timetable files (00175 to 00178, T-R8.2), and the version before them.
const (
	beforeTimetable int64 = 174
	timetable       int64 = 178
)

// TestTheTimetableFilesApplyOverPopulatedTablesAndRollBack runs 00175 to
// 00178 over a class and accounts that already exist, as production's do,
// stores a term, a series, an occurrence and a mark, then walks the four files
// down and up again: Down drops the tables, rows included, and keeps the class
// and the accounts, and a second Up brings back four empty tables.
func TestTheTimetableFilesApplyOverPopulatedTablesAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, beforeTimetable); err != nil {
		t.Fatal(err)
	}
	var existing fixture
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		existing = f
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})

	tables := []string{"terms", "class_session_series", "class_sessions", "attendance_marks"}
	present := func() (n int) {
		t.Helper()
		if err := conn.QueryRow(`SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'app' AND table_name = ANY($1)`, tables).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := present(); n != 0 {
		t.Fatalf("%d timetable tables exist before 00175", n)
	}
	if err := goose.UpTo(conn, dir, timetable); err != nil {
		t.Fatalf("up over populated tables: %v", err)
	}
	if n := present(); n != len(tables) {
		t.Fatalf("after up: %d tables, want %d", n, len(tables))
	}
	if _, err := conn.Exec(`WITH term AS (
		  INSERT INTO app.terms (name, starts_on, ends_on, created_by) VALUES ('Học kỳ 1', DATE '2026-09-01', DATE '2027-01-15', $1)
		), series AS (
		  INSERT INTO app.class_session_series (class_id, weekday, start_time, duration_minutes, starts_on, ends_on, time_zone, created_by)
		  VALUES ($3, 1, '18:00', 90, DATE '2026-09-07', DATE '2027-01-11', 'Asia/Ho_Chi_Minh', $1) RETURNING id
		), session AS (
		  INSERT INTO app.class_sessions (class_id, series_id, series_date, starts_at, duration_minutes, created_by)
		  SELECT $3, id, DATE '2026-09-14', TIMESTAMPTZ '2026-09-14 18:00+07', 90, $1 FROM series RETURNING id
		)
		INSERT INTO app.attendance_marks (session_id, student_id, status, marked_by, marked_at)
		SELECT id, $2, 'present', $1, now() FROM session`, existing.adminID, existing.studentID, existing.classID); err != nil {
		t.Fatalf("after up the timetable takes no rows: %v", err)
	}
	if err := goose.DownTo(conn, dir, beforeTimetable); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := present(); n != 0 {
		t.Fatalf("after down: %d timetable tables left", n)
	}
	var kept int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM app.classes WHERE id = $1) + (SELECT count(*) FROM app.users WHERE id IN ($2, $3))`,
		existing.classID, existing.adminID, existing.studentID).Scan(&kept); err != nil || kept != 3 {
		t.Errorf("after down %d of the class and its two accounts are left (%v), want all 3", kept, err)
	}
	if err := goose.UpTo(conn, dir, timetable); err != nil {
		t.Fatalf("second up: %v", err)
	}
	for _, table := range tables {
		var rows int
		if err := conn.QueryRow(`SELECT count(*) FROM app.` + table).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("after the second up app.%s holds %d rows (%v), want an empty table", table, rows, err)
		}
	}
}

// The tie triggers' contract step (00179, R8), and the version before it.
const (
	beforeTieDrop int64 = 178
	tieDrop       int64 = 179
)

// TestTheTieTriggerDropKeepsTheTiesAndRollsBack runs 00179 over a stored tie:
// up drops 00167's two fill triggers and their functions and keeps the table
// and its rows, so a member written straight to the table is tied by no one.
// Down brings both back as 00167 made them, with 00169's bodies: deferred to
// the commit, search_path pinned, no EXECUTE for PUBLIC, tying a new member
// and a new teacher's members and leaving an anonymised member out. Then up
// runs a second time.
func TestTheTieTriggerDropKeepsTheTiesAndRollsBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, beforeTieDrop); err != nil {
		t.Fatal(err)
	}
	var teacher, student string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		teacher, student = f.adminID, f.studentID
		mustExec(t, tx, `INSERT INTO app.messaging_ties (staff_id, student_id) VALUES ($1, $2)`, teacher, student)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})

	const triggers = `SELECT count(*) FROM pg_trigger t
		  JOIN pg_proc p ON p.oid = t.tgfoid
		 WHERE t.tgname = p.proname AND t.tgname IN ('class_members_fill_messaging_ties', 'classes_fill_messaging_ties')
		   AND t.tgrelid = ('app.' || split_part(t.tgname, '_fill_', 1))::regclass
		   AND t.tgdeferrable AND t.tginitdeferred
		   AND p.pronamespace = 'app'::regnamespace AND NOT p.prosecdef
		   AND p.proconfig = ARRAY['search_path=pg_catalog, pg_temp']
		   AND NOT has_function_privilege('public', p.oid, 'EXECUTE')`
	const functions = `SELECT count(*) FROM pg_proc WHERE pronamespace = 'app'::regnamespace
		   AND proname IN ('class_members_fill_messaging_ties', 'classes_fill_messaging_ties')`
	count := func(query string) (n int) {
		t.Helper()
		if err := conn.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// tiedBy writes a member, an anonymised member and a change of teacher
	// straight to the tables, fires every deferred trigger, and reports which
	// of the three pairs are tied. It rolls back.
	tiedBy := func() (member, anonymised, heir bool) {
		t.Helper()
		withTx(t, conn, func(tx *sql.Tx, f fixture) {
			var gone, next string
			if err := tx.QueryRow(`INSERT INTO app.users (email, full_name, role_id)
				VALUES ('gone-' || uuidv7() || '@example.com', 'Học viên', (SELECT id FROM app.roles WHERE builtin_key = 'student')) RETURNING id`).Scan(&gone); err != nil {
				t.Fatal(err)
			}
			mustExec(t, tx, `UPDATE app.users SET email = 'anonymous-' || id::text || '@anonymous.invalid', disabled_at = now() WHERE id = $1`, gone)
			mustExec(t, tx, `INSERT INTO app.class_members (class_id, user_id, joined_via, added_by) VALUES ($1, $2, 'admin', $4), ($1, $3, 'admin', $4)`,
				f.classID, f.studentID, gone, f.adminID)
			mustExec(t, tx, `SET CONSTRAINTS ALL IMMEDIATE`)
			if err := tx.QueryRow(`INSERT INTO app.users (email, full_name, role_id)
				VALUES ('heir-' || uuidv7() || '@example.com', 'Giáo viên mới', (SELECT id FROM app.roles WHERE builtin_key = 'teacher')) RETURNING id`).Scan(&next); err != nil {
				t.Fatal(err)
			}
			mustExec(t, tx, `UPDATE app.classes SET teacher_id = $2 WHERE id = $1`, f.classID, next)
			mustExec(t, tx, `SET CONSTRAINTS ALL IMMEDIATE`)
			tied := func(staff, student string) (ok bool) {
				t.Helper()
				if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM app.messaging_ties WHERE staff_id = $1 AND student_id = $2)`, staff, student).Scan(&ok); err != nil {
					t.Fatal(err)
				}
				return ok
			}
			member, anonymised, heir = tied(f.adminID, f.studentID), tied(f.adminID, gone) || tied(next, gone), tied(next, f.studentID)
		})
		return member, anonymised, heir
	}
	if n := count(triggers); n != 2 {
		t.Fatalf("before 00179 %d of the two fill triggers are as 00167 made them", n)
	}

	if err := goose.UpTo(conn, dir, tieDrop); err != nil {
		t.Fatalf("up: %v", err)
	}
	if n, f := count(`SELECT count(*) FROM pg_trigger WHERE tgname LIKE '%fill_messaging_ties'`), count(functions); n != 0 || f != 0 {
		t.Errorf("after up %d fill triggers and %d functions are left, want none", n, f)
	}
	var kept int
	if err := conn.QueryRow(`SELECT count(*) FROM app.messaging_ties WHERE staff_id = $1 AND student_id = $2`, teacher, student).Scan(&kept); err != nil || kept != 1 {
		t.Errorf("after up the stored tie is there %d times (%v), want once", kept, err)
	}
	if member, anonymised, heir := tiedBy(); member || anonymised || heir {
		t.Errorf("after up a write straight to the tables ties the member %v, the anonymised member %v, the new teacher %v; want none", member, anonymised, heir)
	}

	if err := goose.DownTo(conn, dir, beforeTieDrop); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(triggers); n != 2 {
		t.Errorf("after down %d of the two fill triggers are as 00167 made them, want both", n)
	}
	if member, anonymised, heir := tiedBy(); !member || anonymised || !heir {
		t.Errorf("after down the triggers tie the member %v, the anonymised member %v, the new teacher %v; want the member and the new teacher only", member, anonymised, heir)
	}

	if err := goose.UpTo(conn, dir, tieDrop); err != nil {
		t.Fatalf("second up: %v", err)
	}
	if n := count(functions); n != 0 {
		t.Errorf("after the second up %d fill functions are left, want none", n)
	}
}

// The vocabulary files (00183 to 00187, T-R10.1), and the version before them.
const (
	beforeVocabulary int64 = 182
	vocabulary       int64 = 187
)

// TestTheVocabularyFilesApplyOverPopulatedTablesAndRollBack runs 00183 to
// 00187 over a class and accounts that already exist, stores a row in each
// table, then walks the five files down and up again: Down drops the tables,
// rows included, and keeps the class and the accounts, and a second Up brings
// back five empty tables.
func TestTheVocabularyFilesApplyOverPopulatedTablesAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, beforeVocabulary); err != nil {
		t.Fatal(err)
	}
	var existing fixture
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		existing = f
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})

	tables := []string{"word_lists", "words", "flashcard_assignments", "word_reviews", "practice_days"}
	present := func() (n int) {
		t.Helper()
		if err := conn.QueryRow(`SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'app' AND table_name = ANY($1)`, tables).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := present(); n != 0 {
		t.Fatalf("%d vocabulary tables exist before 00183", n)
	}
	if err := goose.UpTo(conn, dir, vocabulary); err != nil {
		t.Fatalf("up over populated tables: %v", err)
	}
	withTx(t, conn, func(tx *sql.Tx, _ fixture) {
		list := newWordList(t, tx, existing.adminID)
		mustExec(t, tx, `INSERT INTO app.flashcard_assignments (word_list_id, class_id, assigned_by) VALUES ($1, $2, $3)`,
			list, existing.classID, existing.adminID)
		mustExec(t, tx, reviewed, existing.studentID, newWord(t, tx, list, "sibling", 0))
		mustExec(t, tx, `INSERT INTO app.practice_days (student_id, day, reviews) VALUES ($1, DATE '2026-12-18', 1)`, existing.studentID)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	if err := goose.DownTo(conn, dir, beforeVocabulary); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := present(); n != 0 {
		t.Fatalf("after down: %d vocabulary tables left", n)
	}
	var kept int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM app.classes WHERE id = $1) + (SELECT count(*) FROM app.users WHERE id IN ($2, $3))`,
		existing.classID, existing.adminID, existing.studentID).Scan(&kept); err != nil || kept != 3 {
		t.Errorf("after down %d of the class and its two accounts are left (%v), want all 3", kept, err)
	}
	if err := goose.UpTo(conn, dir, vocabulary); err != nil {
		t.Fatalf("second up: %v", err)
	}
	for _, table := range tables {
		var rows int
		if err := conn.QueryRow(`SELECT count(*) FROM app.` + table).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("after the second up app.%s holds %d rows (%v), want an empty table", table, rows, err)
		}
	}
}

// TestTheVideoFilesApplyOverStoredMediaAndRefuseToLeaveAVideoBehind runs 00188
// and 00189 over a stored recording and a picture, walks them down and up
// again, and then finds both Downs refusing while a video exists.
func TestTheVideoFilesApplyOverStoredMediaAndRefuseToLeaveAVideoBehind(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	const allowed int64 = 189
	if err := goose.UpTo(conn, dir, vocabulary); err != nil {
		t.Fatal(err)
	}
	var existing fixture
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		existing = f
		mustExec(t, tx, `INSERT INTO app.media_assets (kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
			VALUES ('audio', 'a', 'audio/mp4', 52428800, 300000, 'a.m4a', repeat('x', 32)::bytea, $1, $1),
			       ('image', 'i', 'image/png', 10485760, NULL, 'i.png', repeat('x', 32)::bytea, $1, $1)`, f.adminID)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	for _, step := range []struct {
		name string
		run  func() error
	}{
		{"up", func() error { return goose.UpTo(conn, dir, allowed) }},
		{"down", func() error { return goose.DownTo(conn, dir, vocabulary) }},
		{"second up", func() error { return goose.UpTo(conn, dir, allowed) }},
	} {
		if err := step.run(); err != nil {
			t.Fatalf("%s over stored media: %v", step.name, err)
		}
	}
	var video string
	if err := conn.QueryRow(videoInsert, existing.adminID, "video/mp4", 1024, 1000).Scan(&video); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(conn, dir, vocabulary); err == nil || !strings.Contains(err.Error(), "a video asset exists") {
		t.Errorf("down with a video stored: %v, want it refused", err)
	}
	if _, err := conn.Exec(`DELETE FROM app.media_assets WHERE id = $1`, video); err != nil {
		t.Fatal(err)
	}
	if err := goose.DownTo(conn, dir, vocabulary); err != nil {
		t.Errorf("down once the video is gone: %v", err)
	}
}

// A listening file of 45 minutes and 95 MiB (00207, T-V11.8): the file applies
// over stored media, undoes over it, applies again, and then its Down refuses
// while a file only the new checks allow exists, one longer or one larger.
func TestLongListeningFilesApplyOverStoredMediaAndRefuseToLeaveOneBehind(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	const before, long int64 = 206, 207
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO app.media_assets (kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
		VALUES ('audio', $2, 'audio/mpeg', $3, $4, 'a.mp3', repeat('x', 32)::bytea, $1, $1) RETURNING id::text`
	var existing fixture
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		existing = f
		mustExec(t, tx, insert, f.adminID, "at-the-old-limits", 52428800, 300000)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	for _, step := range []struct {
		name string
		run  func() error
	}{
		{"up", func() error { return goose.UpTo(conn, dir, long) }},
		{"down", func() error { return goose.DownTo(conn, dir, before) }},
		{"second up", func() error { return goose.UpTo(conn, dir, long) }},
	} {
		if err := step.run(); err != nil {
			t.Fatalf("%s over stored media: %v", step.name, err)
		}
	}
	var unproven int
	if err := conn.QueryRow(`SELECT count(*) FROM pg_constraint WHERE conrelid = 'app.media_assets'::regclass AND NOT convalidated`).Scan(&unproven); err != nil {
		t.Fatal(err)
	}
	if unproven != 0 {
		t.Errorf("%d checks of media_assets were left unvalidated", unproven)
	}
	for _, file := range []struct {
		name              string
		bytes, durationMs int
	}{{"longer", 1024, 2700000}, {"larger", 99614720, 1000}} {
		var id string
		if err := conn.QueryRow(insert, existing.adminID, file.name, file.bytes, file.durationMs).Scan(&id); err != nil {
			t.Fatalf("a %s listening file: %v", file.name, err)
		}
		if err := goose.DownTo(conn, dir, before); err == nil || !strings.Contains(err.Error(), "a long listening file exists") {
			t.Errorf("down with a %s listening file stored: %v, want it refused", file.name, err)
		}
		if _, err := conn.Exec(`DELETE FROM app.media_assets WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Errorf("down once the long files are gone: %v", err)
	}
}

// TestTheClassSessionNoticesRollBack runs 00208 up and down twice: the table
// refuses entries that are no list and a notice without an author, goes with its
// class, and is gone after Down.
func TestTheClassSessionNoticesRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, created int64 = 207, 208
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	for round := range 2 {
		if err := goose.UpTo(conn, dir, created); err != nil {
			t.Fatalf("up %d: %v", round, err)
		}
		withTx(t, conn, func(tx *sql.Tx, f fixture) {
			var class string
			if err := tx.QueryRow(`INSERT INTO app.classes (name, teacher_id) VALUES ('Lớp báo lịch', $1) RETURNING id::text`, f.adminID).Scan(&class); err != nil {
				t.Fatal(err)
			}
			add := func(entries string, authors string) error {
				if _, err := tx.Exec(`SAVEPOINT s`); err != nil {
					t.Fatal(err)
				}
				_, err := tx.Exec(`INSERT INTO app.class_session_notices (class_id, opened_at, entries, authors) VALUES ($1::uuid, now(), $2::jsonb, $3::uuid[])`, class, entries, authors)
				if err != nil {
					mustExec(t, tx, `ROLLBACK TO SAVEPOINT s`)
				}
				return err
			}
			if err := add(`[]`, "{"+f.adminID+"}"); err != nil {
				t.Errorf("a notice is refused: %v", err)
			}
			if err := add(`{}`, "{"+f.adminID+"}"); !db.IsCheckViolation(err, "class_session_notices_entries_check") {
				t.Errorf("entries that are no list: %v", err)
			}
			if err := add(`[]`, "{}"); !db.IsCheckViolation(err, "class_session_notices_authors_check") {
				t.Errorf("a notice nobody made: %v", err)
			}
			mustExec(t, tx, `DELETE FROM app.classes WHERE id = $1::uuid`, class)
			var left int
			if err := tx.QueryRow(`SELECT count(*) FROM app.class_session_notices WHERE class_id = $1::uuid`, class).Scan(&left); err != nil || left != 0 {
				t.Errorf("a deleted class leaves %d notices (%v)", left, err)
			}
		})
		if err := goose.DownTo(conn, dir, before); err != nil {
			t.Fatalf("down %d: %v", round, err)
		}
		var there bool
		if err := conn.QueryRow(`SELECT to_regclass('app.class_session_notices') IS NOT NULL`).Scan(&there); err != nil || there {
			t.Errorf("after Down the table stands: %v (%v)", there, err)
		}
	}
}

// TestTheDigestHoldRollsBack runs 00209 up and down twice: an email may be held
// by the digest and by nothing unknown, and Down frees the ones it held, since
// the checks before it do not know the word.
func TestTheDigestHoldRollsBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	const before, digest int64 = 208, 209
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	add := func(address, held string) error {
		_, err := conn.Exec(`INSERT INTO app.email_outbox (to_address, template, locale, held_by) VALUES ($1, 'assignment_opened', 'vi', $2)`, address, held)
		return err
	}
	if err := add("month@example.com", "month"); err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		if err := add("early@example.com", "digest"); !db.IsCheckViolation(err, "email_outbox_held_by_check") {
			t.Errorf("before 00209 a digest hold is %v, want the check to refuse it", err)
		}
		if err := goose.UpTo(conn, dir, digest); err != nil {
			t.Fatalf("up %d: %v", round, err)
		}
		if err := add("held@example.com", "digest"); err != nil {
			t.Errorf("a digest hold: %v", err)
		}
		if err := add("other@example.com", "week"); !db.IsCheckViolation(err, "email_outbox_held_by_check") {
			t.Errorf("an unknown hold is %v, want the check to refuse it", err)
		}
		if err := goose.DownTo(conn, dir, before); err != nil {
			t.Fatalf("down %d with an email held: %v", round, err)
		}
		var freed, held int
		if err := conn.QueryRow(`SELECT count(*) FILTER (WHERE to_address = 'held@example.com' AND held_by IS NULL),
			count(*) FILTER (WHERE to_address = 'month@example.com' AND held_by = 'month') FROM app.email_outbox`).Scan(&freed, &held); err != nil {
			t.Fatal(err)
		}
		if freed != round+1 || held != 1 {
			t.Errorf("after down %d: %d freed, %d still held by the month", round, freed, held)
		}
	}
}
