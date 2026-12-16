//go:build integration

package tests

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/modules/gradebook/application"
	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/modules/gradebook/repositories"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
)

// countingTracer counts every statement the pool sends.
type countingTracer struct{ n atomic.Int64 }

func (c *countingTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *countingTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type world struct {
	tx      pgx.Tx
	tracer  *countingTracer
	version string

	a, b, admin, lonely       string
	an, binh, chi, dung, tuan string
	classA, archived, classB  string
	hk1, hk2                  string
	a1, a2, a3, a5, draft     string
}

func (w *world) id(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var id string
	if err := w.tx.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) user(t *testing.T, builtin, name string) string {
	t.Helper()
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return w.id(t, `INSERT INTO app.users (email, full_name, role_id) VALUES ($1, $2, (SELECT id FROM app.roles WHERE builtin_key = $3)) RETURNING id::text`,
		"gradebook-"+hex.EncodeToString(b)+"@example.test", name, builtin)
}

func (w *world) class(t *testing.T, name, teacher string, members ...string) string {
	t.Helper()
	class := w.id(t, `INSERT INTO app.classes (name, teacher_id) VALUES ($1, $2) RETURNING id::text`, name, teacher)
	for _, m := range members {
		w.id(t, `INSERT INTO app.class_members (class_id, user_id, joined_via, added_by) VALUES ($1, $2, 'admin', $3) RETURNING user_id::text`, class, m, teacher)
	}
	return class
}

// assignment targets class, closing at closes (UTC); a draft is not published.
func (w *world) assignment(t *testing.T, author, class, closes, category string, weight int, published bool) string {
	t.Helper()
	id := w.id(t, `INSERT INTO app.assignments (test_id, test_version_id, opens_at, closes_at, duration_minutes, max_attempts, created_by, published_at, gradebook_category, gradebook_weight)
		SELECT v.test_id, v.id, $2::timestamptz - interval '7 days', $2::timestamptz, 45, 3, $3, CASE WHEN $4 THEN $2::timestamptz - interval '8 days' END, $5, $6
		  FROM app.test_versions v WHERE v.id = $1 RETURNING id::text`,
		w.version, closes, author, published, category, weight)
	w.id(t, `INSERT INTO app.assignment_classes (assignment_id, class_id) VALUES ($1, $2) RETURNING class_id::text`, id, class)
	return id
}

// attempt hands in attempt no on assignment, graded with earned out of 10
// when earned is not negative, voided when void.
func (w *world) attempt(t *testing.T, assignment, student string, no int, earned float64, void bool) string {
	t.Helper()
	status, reason := "submitted", ""
	if earned >= 0 {
		status = "graded"
	}
	if void {
		status, reason = "voided", "test"
	}
	return w.id(t, `INSERT INTO app.attempts (assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
		        started_at, deadline_at, submitted_at, graded_at, score_earned, score_total, void_reason)
		SELECT a.id, $2, $3, $4::smallint, $6::app.attempt_status, gen_random_uuid(), 1, sha256('b'::bytea),
		       a.closes_at - interval '2 days' + $4::smallint * interval '1 hour', a.closes_at,
		       a.closes_at - interval '2 days' + $4::smallint * interval '1 hour' + interval '30 minutes',
		       CASE WHEN $5::numeric >= 0 THEN a.closes_at - interval '1 day' END,
		       CASE WHEN $5::numeric >= 0 THEN $5::numeric END, CASE WHEN $5::numeric >= 0 THEN 10 END, nullif($7, '')
		  FROM app.assignments a WHERE a.id = $1 RETURNING id::text`,
		assignment, w.version, student, no, earned, status, reason)
}

func newWorld(t *testing.T, terms bool) *world {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{tracer: &countingTracer{}}
	cfg.ConnConfig.Tracer = w.tracer
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if w.tx, err = pool.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.tx.Rollback(context.Background()) })

	w.a, w.b, w.admin, w.lonely = w.user(t, "teacher", "Cô A"), w.user(t, "teacher", "Cô B"), w.user(t, "admin", "Quản trị"), w.user(t, "teacher", "Thầy lẻ")
	w.an, w.binh, w.chi, w.dung = w.user(t, "student", "An"), w.user(t, "student", "Bình"), w.user(t, "student", "Chi"), w.user(t, "student", "Dũng")
	w.tuan = w.user(t, "teacher", "Tuấn")
	w.id(t, `UPDATE app.users SET disabled_at = now() WHERE id = $1 RETURNING id::text`, w.dung)
	w.classA = w.class(t, "Lớp A", w.a, w.binh, w.an, w.chi, w.dung, w.tuan)
	w.archived = w.class(t, "Lớp 0 cũ", w.a, w.an)
	w.id(t, `UPDATE app.classes SET archived_at = now() WHERE id = $1 RETURNING id::text`, w.archived)
	w.classB = w.class(t, "Lớp B", w.b, w.an)

	test := w.id(t, `INSERT INTO app.tests (title, status, current_version, created_by, owner_id) VALUES ('Unit 1', 'published', 1, $1, $1) RETURNING id::text`, w.a)
	w.version = w.id(t, `INSERT INTO app.test_versions (test_id, version, total_points, published_by) VALUES ($1, 1, 10, $2) RETURNING id::text`, test, w.a)
	if !terms {
		// Terms are organisation-wide: this transaction, rolled back, holds none.
		if _, err := w.tx.Exec(context.Background(), `DELETE FROM app.terms`); err != nil {
			t.Fatal(err)
		}
	} else {
		w.hk1 = w.id(t, `INSERT INTO app.terms (name, starts_on, ends_on, created_by) VALUES ('HK1 2091', DATE '2091-01-01', DATE '2091-05-31', $1) RETURNING id::text`, w.admin)
		w.hk2 = w.id(t, `INSERT INTO app.terms (name, starts_on, ends_on, created_by) VALUES ('HK2 2091', DATE '2091-06-01', DATE '2091-12-31', $1) RETURNING id::text`, w.admin)
	}
	w.a2 = w.assignment(t, w.a, w.classA, "2091-03-01T10:00:00Z", "homework", 10, true)
	w.a1 = w.assignment(t, w.a, w.classA, "2091-02-10T10:00:00Z", "test", 30, true)
	w.a3 = w.assignment(t, w.a, w.classA, "2091-07-01T10:00:00Z", "test", 10, true)
	// 17:30 UTC on 31 May is 00:30 on 1 June in Asia/Ho_Chi_Minh: HK2's.
	w.a5 = w.assignment(t, w.a, w.classA, "2091-05-31T17:30:00Z", "test", 20, true)
	w.draft = w.assignment(t, w.a, w.classA, "2091-02-20T10:00:00Z", "test", 10, false)

	w.attempt(t, w.a1, w.an, 1, 6, false)
	w.attempt(t, w.a1, w.an, 2, 9, false)
	w.attempt(t, w.a1, w.an, 3, 10, true)
	w.attempt(t, w.a2, w.an, 1, -1, false)
	w.attempt(t, w.a1, w.binh, 1, 5, false)
	w.attempt(t, w.a1, w.binh, 2, -1, false)
	w.attempt(t, w.a1, w.chi, 1, 10, false)
	w.id(t, `DELETE FROM app.class_members WHERE class_id = $1 AND user_id = $2 RETURNING user_id::text`, w.classA, w.chi)
	return w
}

func (w *world) app(today string) *application.Application {
	now, _ := time.Parse(time.RFC3339, today+"T05:00:00Z")
	return application.New(repositories.NewPostgres(db.NewContext(w.tx))).WithClock(func() time.Time { return now })
}

func (w *world) read(t *testing.T, today string, q domain.Query) (domain.Gradebook, error) {
	t.Helper()
	return w.app(today).Queries.Gradebook.Handle(context.Background(), query.Gradebook{Query: q})
}

func (w *world) must(t *testing.T, today string, q domain.Query) domain.Gradebook {
	t.Helper()
	book, err := w.read(t, today, q)
	if err != nil {
		t.Fatal(err)
	}
	return book
}

func columnIDs(b domain.Gradebook) []string {
	out := make([]string, len(b.Columns))
	for i, c := range b.Columns {
		out[i] = c.AssignmentID
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestTheGradebookCountsTheBestGradedAttemptAndLeavesPendingAndMissingOut(t *testing.T) {
	w := newWorld(t, true)
	book := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}})

	if book.Class == nil || book.Class.ID != w.classA || book.Class.Archived {
		t.Fatalf("class %+v, want Lớp A, the first tab", book.Class)
	}
	if len(book.Classes) != 1 || book.Classes[0].ID != w.classA {
		t.Errorf("tabs %+v, want Lớp A alone: the archived class is no tab", book.Classes)
	}
	if book.Term == nil || book.Term.ID != w.hk1 || len(book.Terms) != 2 || book.Terms[0].ID != w.hk2 {
		t.Errorf("term %+v of %+v, want HK1 (today's) of HK2, HK1", book.Term, book.Terms)
	}
	if !equal(columnIDs(book), []string{w.a1, w.a2}) {
		t.Errorf("columns %v, want a1 then a2 by close; the draft and HK2's left out", columnIDs(book))
	}
	if s := book.CategoryShares(); s.Test != 75 || s.Homework != 25 {
		t.Errorf("shares %+v, want 75 / 25", s)
	}
	if book.Total != 2 || len(book.Rows) != 2 || book.Rows[0].StudentID != w.an || book.Rows[1].StudentID != w.binh {
		t.Fatalf("rows %+v (total %d), want An, Bình: removed, disabled and staff members are no row", book.Rows, book.Total)
	}
	an, binh := book.Rows[0], book.Rows[1]
	if c := an.Cells[0]; c.State != domain.Graded || c.Score != 9 || c.Max != 10 || c.AwaitingGrading {
		t.Errorf("An on a1 %+v, want graded 9/10: the best graded, the voided 10 ignored", c)
	}
	if c := an.Cells[1]; c.State != domain.Pending || c.AttemptID == "" || c.Ratio != nil {
		t.Errorf("An on a2 %+v, want pending", c)
	}
	if c := binh.Cells[0]; c.State != domain.Graded || c.Score != 5 || !c.AwaitingGrading {
		t.Errorf("Bình on a1 %+v, want graded 5/10 and awaiting grading beside it", c)
	}
	if c := binh.Cells[1]; c.State != domain.Missing || c.AttemptID != "" {
		t.Errorf("Bình on a2 %+v, want missing", c)
	}
	if f := book.Final(an); f == nil || *f != 90 {
		t.Errorf("An's final %v, want 90: a pending cell is left out", f)
	}
	if f := book.Final(binh); f == nil || *f != 50 {
		t.Errorf("Bình's final %v, want 50", f)
	}
}

func TestAColumnBelongsToTheTermThatHoldsItsCloseInTheViewersZone(t *testing.T) {
	w := newWorld(t, true)
	book := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, TermID: w.hk2})
	if !equal(columnIDs(book), []string{w.a5, w.a3}) {
		t.Errorf("HK2's columns %v, want a5 (1 June in Ho Chi Minh) then a3", columnIDs(book))
	}
	after := w.must(t, "2092-02-01", domain.Query{Scope: access.Scope{UserID: w.a}})
	if after.Term == nil || after.Term.ID != w.hk2 {
		t.Errorf("after every term, term %+v, want the latest past, HK2", after.Term)
	}
	before := w.must(t, "2090-02-01", domain.Query{Scope: access.Scope{UserID: w.a}})
	if before.Term != nil || len(before.Columns) != 4 {
		t.Errorf("before every term, term %+v and %d columns, want every published assignment", before.Term, len(before.Columns))
	}
}

// An Admin's teacher workspace lists only the classes the Admin teaches;
// another teacher's class, named by id, still opens (Quizzivy/api#127).
func TestAnAdminsTabsAreTheirOwnClassesWhileAnotherOpensById(t *testing.T) {
	w := newWorld(t, true)
	own := w.class(t, "Lớp Quản trị", w.admin, w.an)
	tabs := func(b domain.Gradebook) []string {
		ids := make([]string, len(b.Classes))
		for i, c := range b.Classes {
			ids[i] = c.ID
		}
		return ids
	}
	scope := access.Scope{UserID: w.admin, All: true}
	book := w.must(t, "2091-03-15", domain.Query{Scope: scope})
	if !equal(tabs(book), []string{own}) || book.Class == nil || book.Class.ID != own {
		t.Errorf("tabs %v, shown %+v, want only the Admin's own class", tabs(book), book.Class)
	}
	other := w.must(t, "2091-03-15", domain.Query{Scope: scope, ClassID: w.classB})
	if other.Class == nil || other.Class.ID != w.classB || !equal(tabs(other), []string{w.classB, own}) {
		t.Errorf("Lớp B by id: shown %+v, tabs %v, want it shown beside the Admin's own", other.Class, tabs(other))
	}
	report, err := w.report(t, "2091-03-15", domain.ReportRequest{Scope: scope, Range: domain.Range8w})
	if err != nil {
		t.Fatal(err)
	}
	if report.Total != 1 {
		t.Errorf("the report across classes counts %d students, want the one of the Admin's class", report.Total)
	}
}

func TestWithoutTermsEveryPublishedAssignmentIsAColumn(t *testing.T) {
	w := newWorld(t, false)
	book := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}})
	if len(book.Terms) != 0 || book.Term != nil || !equal(columnIDs(book), []string{w.a1, w.a2, w.a5, w.a3}) {
		t.Errorf("term %+v, columns %v, want none and every published one by close", book.Term, columnIDs(book))
	}
}

func TestAllTermsMakesEveryPublishedAssignmentAColumnWhileTermsExist(t *testing.T) {
	w := newWorld(t, true)
	book := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, TermID: w.hk1, AllTerms: true})
	if len(book.Terms) != 2 || book.Term != nil || !equal(columnIDs(book), []string{w.a1, w.a2, w.a5, w.a3}) {
		t.Errorf("term %+v, columns %v, want none and every published one by close, HK1's termId ignored", book.Term, columnIDs(book))
	}
	got, err := w.export(t, domain.DefaultExportCaps, query.Export{Query: domain.Query{Scope: access.Scope{UserID: w.a}, AllTerms: true}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Term != nil || len(got.Books) != 1 || len(got.Books[0].Columns) != 4 {
		t.Errorf("export term %+v with %d books, want none and Lớp A's four columns", got.Term, len(got.Books))
	}
}

func TestTheClassAndTermAreReadOnlyWithinTheCallersScope(t *testing.T) {
	w := newWorld(t, true)
	if _, err := w.read(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.b}, ClassID: w.classA}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another teacher's class: %v, want ErrNotFound", err)
	}
	if _, err := w.read(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, ClassID: "0195e2f8-0000-7000-8000-000000000000"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("an unknown class: %v, want ErrNotFound", err)
	}
	if _, err := w.read(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, TermID: "0195e2f8-0000-7000-8000-000000000000"}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("an unknown term: %v, want ErrNotFound", err)
	}
	archived := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, ClassID: w.archived})
	if archived.Class == nil || !archived.Class.Archived || archived.Total != 1 {
		t.Errorf("the archived class %+v (total %d), want it read, marked archived", archived.Class, archived.Total)
	}
	admin := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.admin, All: true}, ClassID: w.classB})
	if admin.Class == nil || admin.Class.ID != w.classB {
		t.Errorf("scope.all on Lớp B: %+v", admin.Class)
	}
	none := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.lonely}})
	if none.Class != nil || len(none.Columns) != 0 || len(none.Rows) != 0 || none.Total != 0 {
		t.Errorf("a teacher without classes: %+v", none)
	}
}

func TestTheRowsArePagedAndTheStatementsDoNotGrowWithTheClass(t *testing.T) {
	w := newWorld(t, true)
	page := w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}, Page: 2, Limit: 1})
	if page.Total != 2 || len(page.Rows) != 1 || page.Rows[0].StudentID != w.binh || len(page.Rows[0].Cells) != 2 {
		t.Errorf("page 2 of 1: %+v (total %d), want Bình with both cells", page.Rows, page.Total)
	}
	count := func() int64 {
		before := w.tracer.n.Load()
		w.must(t, "2091-03-15", domain.Query{Scope: access.Scope{UserID: w.a}})
		return w.tracer.n.Load() - before
	}
	small := count()
	for i := 0; i < 30; i++ {
		s := w.user(t, "student", "Học viên")
		w.id(t, `INSERT INTO app.class_members (class_id, user_id, joined_via, added_by) VALUES ($1, $2, 'admin', $3) RETURNING user_id::text`, w.classA, s, w.a)
		w.attempt(t, w.a1, s, 1, 7, false)
	}
	if large := count(); small != 5 || large != small {
		t.Errorf("statements: %d for two students, %d for thirty-two; want 5 for both", small, large)
	}
}
