//go:build perf && !e2e

package e2e

// The query review at volume (T-R9.11): the real router, in-process, against
// the database the volume seed filled (seed/volume/volume.sql), which
// TEST_DATABASE_URL names. It never creates or drops anything: it reads, and
// the take-test screens write one autosave at a time into one live attempt.
//
//	go test -tags perf ./tests/ -run TestQueryReviewAtVolume -count=1 -v [-explain]
//
// Every screen is timed over 50 runs against its p95 budget, the statements
// each run sends are counted through a pgx tracer on the application's pool
// and held to a pinned count, and the screens a class's size could grow are
// read for a small and a large subject, whose counts must be equal. With
// -explain, the test writes EXPLAIN (ANALYZE, BUFFERS) of every distinct
// statement, and the indexes no scan has used, to docs/perf/explain-<date>.md.
//
// Background jobs never run here: the harness builds the router and never
// calls Serve, so the start-up housekeeping, the notification retention among
// them, keeps its hands off the seed's eighteen months of notifications.

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	explainFlag = flag.Bool("explain", false, "write EXPLAIN (ANALYZE, BUFFERS) of every distinct statement to docs/perf/explain-<date>.md")
	runsFlag    = flag.Int("runs", 50, "timed runs per screen")
)

// statement is one SQL text the application sent, with the arguments of its
// first sending, which -explain replays.
type statement struct {
	sql  string
	args []any
}

// recorder is the tracer on the application's pool: it keeps every statement
// sent since the last take, single and batched alike.
type recorder struct {
	mu  sync.Mutex
	got []statement
}

func (r *recorder) add(sql string, args []any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, statement{sql: sql, args: slices.Clone(args)})
}

func (r *recorder) take() []statement {
	r.mu.Lock()
	defer r.mu.Unlock()
	got := r.got
	r.got = nil
	return got
}

func (r *recorder) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	r.add(data.SQL, data.Args)
	return ctx
}

func (r *recorder) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (r *recorder) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return ctx
}

func (r *recorder) TraceBatchQuery(_ context.Context, _ *pgx.Conn, data pgx.TraceBatchQueryData) {
	r.add(data.SQL, data.Args)
}

func (r *recorder) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

// request is one HTTP call a screen makes.
type request struct {
	method string
	path   string
	body   func() any
}

// probe is a screen read for one subject of a given size.
type probe struct {
	label string
	as    *client
	req   request
}

// screen is one screen of the review: what it calls, as whom, its budget and
// its pinned statement count.
type screen struct {
	name       string
	budget     time.Duration
	statements int
	as         *client
	req        request
	// perMinute is the screen's per-user rate limit, when it has one: the
	// router is rebuilt, with fresh limiters, before it is reached.
	perMinute int
	// sizes are the same screen over a small and a large subject.
	sizes []probe
}

// measured is what a screen's runs gave.
type measured struct {
	screen     *screen
	p50, p95   time.Duration
	statements int
	sizes      []string
	sent       []statement
}

// perfWorld is the application under review and its tracer.
type perfWorld struct {
	t   *testing.T
	rec *recorder
	w   *world
	// calls counts each client's calls since the router was last built,
	// for the screens with a rate limit.
	calls map[*client]int
}

func TestQueryReviewAtVolume(t *testing.T) {
	rec := &recorder{}
	appTracer = rec
	t.Cleanup(func() { appTracer = nil })
	pw := &perfWorld{t: t, rec: rec, w: boot(t), calls: map[*client]int{}}
	fx := loadVolumeFixtures(t, pw.w)
	screens := pw.screens(fx)

	var results []measured
	for i := range screens {
		results = append(results, pw.measure(&screens[i]))
	}
	report(t, results)
	if *explainFlag {
		writeCapture(t, pw.w, results)
	}
	for _, m := range results {
		if m.p95 >= m.screen.budget {
			t.Errorf("%s: p95 %s, budget %s", m.screen.name, m.p95.Round(time.Millisecond), m.screen.budget)
		}
		if m.statements != m.screen.statements {
			t.Errorf("%s: %d statements a run, pinned at %d", m.screen.name, m.statements, m.screen.statements)
		}
	}
}

// send makes one call and fails the test unless it answers 200. It returns
// the statements the application sent for it and how long it took.
func (pw *perfWorld) send(as *client, req request, perMinute int) ([]statement, time.Duration) {
	pw.t.Helper()
	if perMinute > 0 {
		if pw.calls[as] >= perMinute {
			pw.rebuild(as)
		}
		pw.calls[as]++
	}
	var payload io.Reader
	var raw []byte
	if req.body != nil {
		raw = mustJSON(pw.t, req.body())
		payload = strings.NewReader(string(raw))
	}
	httpReq, err := http.NewRequest(req.method, as.w.server.URL+req.path, payload)
	if err != nil {
		pw.t.Fatal(err)
	}
	if raw != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Authorization", "Bearer "+as.token)
	pw.rec.take()
	start := time.Now()
	resp, err := as.http.Do(httpReq)
	if err != nil {
		pw.t.Fatalf("%s %s: %v", req.method, req.path, err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	took := time.Since(start)
	if err != nil {
		pw.t.Fatalf("%s %s: %v", req.method, req.path, err)
	}
	if resp.StatusCode != http.StatusOK {
		pw.t.Fatalf("%s %s: status %d: %.400s", req.method, req.path, resp.StatusCode, body)
	}
	return screenStatements(pw.rec.take()), took
}

// ambient are the statements any signed-in request may send, whatever the
// screen: the principal cache, the role grants and the maintenance-window
// snapshot refill themselves when their entries age out, so a slow screen meets them more
// often than a fast one. They are left out of a screen's count.
var ambient = []string{
	"u.session_epoch, u.must_change_password", // access: the principal cache
	"FROM app.role_permissions WHERE role_id", // access: a role's grants
	"FROM app.maintenance_windows",            // availability: the window snapshot
}

func screenStatements(sent []statement) []statement {
	return slices.DeleteFunc(sent, func(s statement) bool {
		return slices.ContainsFunc(ambient, func(marker string) bool { return strings.Contains(s.sql, marker) })
	})
}

// rebuild serves the same application again behind a new router, whose rate
// limiters start empty, and moves as onto it. An access token stays good: the
// signing key and the sessions it names are the same.
func (pw *perfWorld) rebuild(as *client) {
	pw.t.Helper()
	pw.w = boot(pw.t)
	as.w = pw.w
	pw.calls[as] = 0
}

// measure warms a screen up, times its runs and reads its sizes.
func (pw *perfWorld) measure(s *screen) measured {
	pw.t.Helper()
	for range 2 {
		pw.send(s.as, s.req, s.perMinute)
	}
	runs := *runsFlag
	took := make([]time.Duration, 0, runs)
	counts := map[int]int{}
	var sent []statement
	for range runs {
		got, d := pw.send(s.as, s.req, s.perMinute)
		took = append(took, d)
		counts[len(got)]++
		if sent == nil {
			sent = got
		} else if len(got) != len(sent) {
			pw.t.Logf("%s: a run sent %d statements, the first %d:\n%s", s.name, len(got), len(sent), heads(got))
		}
	}
	if len(counts) != 1 {
		pw.t.Errorf("%s: the statement count changed between runs: %v", s.name, counts)
	}
	m := measured{screen: s, p50: percentile(took, 50), p95: percentile(took, 95), statements: len(sent), sent: sent}
	m.sizes = pw.compareSizes(s)
	return m
}

// compareSizes reads the screen for each of its subjects and fails the test
// when their statement counts differ: a statement per row would show there.
func (pw *perfWorld) compareSizes(s *screen) []string {
	pw.t.Helper()
	var out []string
	first := -1
	for _, p := range s.sizes {
		pw.send(p.as, p.req, s.perMinute)
		got, _ := pw.send(p.as, p.req, s.perMinute)
		out = append(out, fmt.Sprintf("%s: %d", p.label, len(got)))
		if first == -1 {
			first = len(got)
		} else if len(got) != first {
			pw.t.Errorf("%s: %d statements for %s, %d for %s", s.name, len(got), p.label, first, s.sizes[0].label)
		}
	}
	return out
}

// heads is the first line of each statement, for a log.
func heads(sent []statement) string {
	var b strings.Builder
	for i, st := range sent {
		head, _, _ := strings.Cut(strings.TrimSpace(st.sql), "\n")
		fmt.Fprintf(&b, "  %d. %.120s\n", i+1, head)
	}
	return b.String()
}

// percentile is the nearest-rank percentile p of took.
func percentile(took []time.Duration, p int) time.Duration {
	sorted := slices.Clone(took)
	slices.Sort(sorted)
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank-1, 0)]
}

func report(t *testing.T, results []measured) {
	t.Helper()
	var b strings.Builder
	fmt.Fprintf(&b, "\n%-22s %10s %10s %10s %11s  %s\n", "screen", "p50", "p95", "budget", "statements", "sizes")
	for _, m := range results {
		fmt.Fprintf(&b, "%-22s %10s %10s %10s %11d  %s\n", m.screen.name, m.p50.Round(100*time.Microsecond),
			m.p95.Round(100*time.Microsecond), m.screen.budget, m.statements, strings.Join(m.sizes, ", "))
	}
	t.Log(b.String())
}
