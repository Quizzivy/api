//go:build perf && !e2e

package e2e

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// captureDir is docs/perf at the repository's root, from server/tests.
const captureDir = "../../docs/perf"

// unusedVerdicts is the review's word on each index pg_stat_user_indexes
// shows unscanned on the volume database once the seed and the screens have
// run (T-R9.11). An index that enforces a key or a constraint, or backs a
// foreign key, is kept without an entry here, and the capture says which. No
// btree index is a leading prefix of another with the same predicate, so none
// is redundant: every index below serves a screen, a job or a table the
// review does not drive. An unscanned index with no entry is written as
// needing a verdict.
var unusedVerdicts = map[string]string{
	"ai_credit_requests_pending_idx":           "Keep. The Admin's pending AI credit requests, per month (R6); the seed writes none.",
	"ai_reservations_created_idx":              "Keep. The sweep that releases stale AI reservations (jobs.ReleaseStaleAiReservations), a background job the review does not start.",
	"ai_usage_ledger_month_idx":                "Keep. The AI console's monthly usage (R6); the seed writes no ledger.",
	"attempt_events_retention_idx":             "Keep. The integrity-event retention sweep of `cmd/maintenance` (oldest first, in batches); the review runs no maintenance. 40 MB at a million events, the price of a sweep that does not scan the table.",
	"audit_log_recent_idx":                     "Keep. The audit log, newest first (Admin, R5); the seed writes no audit rows.",
	"audit_log_entity_idx":                     "Keep. The audit log filtered to one entity (Admin, R5); the seed writes no audit rows.",
	"course_lesson_media_references_media_idx": "Keep. Whether a lesson's text shows a media asset, before it is deleted or swept, and which lessons let a student open it; no lesson text in the seed shows one.",
	"course_lessons_media_idx":                 "Keep. Whether a lesson plays a media asset, before it is deleted or swept, and which lessons let a student open it; the review opens no file.",
	"email_outbox_sent_idx":                    "Keep. The outbox prune of sent mail (housekeeping), which the review does not run.",
	"email_outbox_pending_idx":                 "Keep. The mail sender's queue of due mail (`Mail.Run`), a background job the review does not start.",
	"group_recordings_media_idx":               "Keep. Whether a media asset is still used by a bank group recording, before it is deleted or swept; no groups in the seed.",
	"group_stimulus_assets_media_idx":          "Keep. Whether a media asset is still used by a bank group stimulus, before it is deleted or swept; no groups in the seed.",
	"leads_phone_digits_created_at_idx":        "Keep. The landing form's cap: the requests one phone number sent in the last 24 hours; the seed writes no leads.",
	"leads_status_created_at_idx":              "Keep. The leads list narrowed to one status, and the nav's count of new requests; the seed writes no leads.",
	"leads_created_at_idx":                     "Keep. The leads list, newest first; the seed writes no leads.",
	"media_assets_kind_created_idx":            "Keep. The media library, newest first within a kind; the review does not open it.",
	"media_assets_checksum_idx":                "Keep. The \"you already uploaded this\" warning and integrity re-verification (D-06); the review uploads nothing.",
	"notifications_created_at_idx":             "Keep. The daily notification prune (180 days), which the review keeps off by never calling Serve; it is that prune's only index on 50,000 rows.",
	"question_groups_bank_recent_idx":          "Keep. The bank's group list, most recent first; the seed writes no groups.",
	"question_media_references_media_idx":      "Keep. Whether a media asset is referenced from a bank question's prompt, before delete or sweep; no question in the seed has media.",
	"questions_media_idx":                      "Keep. Which bank questions use a media asset (the delete check, 00011); no question in the seed has media.",
	"questions_prompt_trgm_idx":                "Keep. The bank's substring search (accent- and case-blind); the review opens no bank search.",
	"questions_prompt_fts_idx":                 "Keep. The bank's word search (questions/repositories/search.go); a different operator from the trigram index beside it, so not redundant with it.",
	"questions_tags_idx":                       "Keep. The bank's tag filter; the review opens no bank search.",
	"refresh_tokens_family_idx":                "Keep. Revoking a refresh-token family (sign-out, reuse detection, \"sign out other sessions\"); the review never signs out.",
	"refresh_tokens_expiry_idx":                "Keep. The daily prune of expired refresh tokens (`PruneRefreshTokens`), which the review does not run.",
	"tvga_asset_idx":                           "Keep. Whether a published version's group asset still uses a media asset, before delete or sweep; no groups in the seed.",
	"tvgr_asset_idx":                           "Keep. Whether a published version's group recording still uses a media asset, before delete or sweep; no groups in the seed.",
	"tvq_media_references_media_idx":           "Keep. Whether a published version's prompt references a media asset, before delete or sweep; no question in the seed has media.",
	"tvq_media_idx":                            "Keep. Whether a published version uses a media asset: the check that blocks its delete (00011, 00017); no question in the seed has media.",
	"tests_status_id_idx":                      "Keep. The tests list filtered by status, newest first; the review does not open the tests list.",
	"user_import_jobs_open_idx":                "Keep. The user-import worker's open jobs; the seed runs no import.",
	"users_search_trgm_idx":                    "Keep. The people search (name or email, accent- and case-blind, 00138); the review opens no search.",
	"words_audio_idx":                          "Keep. Whether a word's recording is a media asset, before it is deleted or swept, and which lists let a student hear it; the review opens no file.",
	"word_import_artifact_sets_pending":        "Keep. The Word import worker; the seed runs no Word import.",
	"word_import_artifact_sets_source":         "Keep. The Word import worker, by source; the seed runs no Word import.",
	"word_import_artifact_sets_reuse":          "Keep. The Word import worker's reuse of a ready artifact set; the seed runs no Word import.",
	"word_import_artifacts_import":             "Keep. A Word import's artifacts; the seed runs no Word import.",
	"word_import_runs_queue":                   "Keep. The Word import worker's queue; the seed runs no Word import.",
	"word_import_runs_expiry":                  "Keep. The Word import worker's expired leases; the seed runs no Word import.",
	"word_import_sources_filename_search":      "Keep. The Word import history's search by file name; the seed runs no Word import.",
	"word_import_sources_pending":              "Keep. The Word import worker's pending sources; the seed runs no Word import.",
	"word_imports_status_history":              "Keep. The Word import history filtered by status; the seed runs no Word import.",
	"word_imports_title_search":                "Keep. The Word import history's search by title; the seed runs no Word import.",
	"word_imports_retention":                   "Keep. The Word import retention sweep; the seed runs no Word import.",
	"word_imports_history":                     "Keep. The Word import history, newest first; the seed runs no Word import.",
}

// findings is what the review found and changed, written into every capture
// so that a capture taken later still says why the statements read as they
// do.
const findings = `## Findings (T-R9.11, 2026-12-16)

- **Generic plans.** pgx prepares each statement once per connection, and after five runs
  Postgres may switch it to a generic plan, made without the parameter values. At volume the
  generic plans of the Reports statements ran about 3.5 times slower (p50 230 ms to 750 ms) and
  the grading queue's about 6 times (20 ms to 115 ms). Both now pass ` + "`db.CustomPlan`" + `
  (` + "`pgx.QueryExecModeCacheDescribe`" + `), which plans each run for its values in one round trip.
  The plans below are custom plans; the 50 timed runs per screen go through the real path.
- **Reports without statistics.** On a fresh load not yet analysed, the watch list ran for more than
  a minute (cancelled at 60 s): the planner inlined the CTEs it saw once and put the previous
  period's aggregate on the inner side of a nested loop, recomputed per counted attempt and per
  pupil. Every report CTE is now MATERIALIZED, ` + "`dropped`" + ` aggregates each period per student
  before joining them, and the attendance roster filters by an array of pupils instead of joining
  them. Without statistics the four statements now take 188, 70, 158 and 151 ms (figures, weekly,
  skills, watch list), and with statistics their results are identical to before.
- **JIT.** Without statistics the monitor's statement was estimated past ` + "`jit_above_cost`" + ` and spent
  520 ms compiling a statement that ran in a millisecond. The application's pool now turns JIT
  off unless its DSN asks for it (` + "`db.PoolConfig`" + `).
- **No N+1.** Each screen's statement count is pinned in perf_flow_test.go and equal for its small
  and large subject (the last column above). The grading queue read each paper of the queue in
  five statements, one paper after another (51 statements for one teacher, 61 for another); it
  now reads every paper of the queue in the same five. The all-classes export sends the
  gradebook's three statements per class, never per student, under its cap of 40 classes.
- **Indexes.** No index was added. No btree index is a leading prefix of another with the same
  predicate; every unscanned index is listed at the end with why it stays.

## Findings on Learn (T-R10.19, 2026-12-18)

- **Within budget.** With 120,000 word reviews, 100,000 days of practice, 12 courses and 50,000
  finished lessons, each Learn screen's p95 is under a third of its budget. No index was added.
- **The practice session** counted the words met today in a list once for each word of it not met
  yet; it now counts them once for each list. Its generic plan read every student's reviews of each
  word, so it now passes ` + "`db.CustomPlan`" + ` too. Side by side, for a student who has met few words,
  the statement went from 71 ms to 7 ms, and from 145 ms under the generic plan; the cards are
  the same.
- **A word list's statistics** are the slowest of them: they read every review of its words, so
  they grow with the classes that have the list, not with the centre.
- **No N+1.** Each screen sends the same number of statements for the student who has met the
  fewest words and the one who has met the most, for a teacher with few classes on a course and
  one with many, and for the least and the most reviewed list.

`

// writeCapture writes docs/perf/explain-<date>.md: the screens' figures, the
// plan of every distinct statement they sent, and the unscanned indexes.
func writeCapture(t *testing.T, w *world, results []measured) {
	t.Helper()
	ctx := context.Background()
	date := time.Now().UTC().Format(time.DateOnly)
	var b strings.Builder
	fmt.Fprintf(&b, "# Query review at volume: EXPLAIN capture, %s\n\n", date)
	b.WriteString("Written by `go test -tags perf ./tests/ -run TestQueryReviewAtVolume -count=1 -explain` in `server/`, " +
		"against a database migrated and loaded with `seed/volume/volume.sql` (T-R9.10, T-R9.11). " +
		"Every plan is `EXPLAIN (ANALYZE, BUFFERS)` of a statement the screen sent, with the arguments it sent, " +
		"run inside a transaction that is rolled back. Times are wall-clock in the test process, router included.\n\n")
	writeFigures(&b, results)
	b.WriteString(findings)
	seen := map[string]string{}
	for _, m := range results {
		fmt.Fprintf(&b, "## %s\n\n", m.screen.name)
		fmt.Fprintf(&b, "`%s %s`, %d statements a run.\n\n", m.screen.req.method, m.screen.req.path, m.statements)
		for i, s := range m.sent {
			writeStatement(ctx, t, &b, w, seen, m.screen.name, i+1, s)
		}
	}
	writeUnused(ctx, t, &b, w)
	if err := os.MkdirAll(captureDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(captureDir, "explain-"+date+".md")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s", path)
}

func writeFigures(b *strings.Builder, results []measured) {
	b.WriteString("## Figures\n\n")
	b.WriteString("| Screen | p50 | p95 | Budget | Statements | Small and large subject |\n|---|---|---|---|---|---|\n")
	for _, m := range results {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %d | %s |\n", m.screen.name, m.p50.Round(100*time.Microsecond),
			m.p95.Round(100*time.Microsecond), m.screen.budget, m.statements, strings.Join(m.sizes, "; "))
	}
	b.WriteString("\n")
}

// control is a statement with no plan of its own.
func control(sql string) bool {
	head := strings.ToLower(strings.TrimSpace(sql))
	for _, word := range []string{"begin", "commit", "rollback", "savepoint", "release", "set ", "select set_config"} {
		if strings.HasPrefix(head, word) {
			return true
		}
	}
	return false
}

// writeStatement writes statement n of a screen: its text and plan the
// first time the capture meets it, under a label such as "monitor 2", and a
// reference to that label after.
func writeStatement(ctx context.Context, t *testing.T, b *strings.Builder, w *world, seen map[string]string, screen string, n int, s statement) {
	t.Helper()
	sql := strings.TrimSpace(s.sql)
	if control(sql) {
		fmt.Fprintf(b, "%d. `%s`\n\n", n, oneLine(sql))
		return
	}
	if first, ok := seen[sql]; ok {
		fmt.Fprintf(b, "%d. The same statement as %s, above.\n\n", n, first)
		return
	}
	seen[sql] = fmt.Sprintf("%s %d", screen, n)
	fmt.Fprintf(b, "%d. Statement (%s %d):\n\n```sql\n%s\n```\n\n", n, screen, n, sql)
	plan, err := explain(ctx, w, s)
	if err != nil {
		fmt.Fprintf(b, "   No plan: %v\n\n", err)
		t.Logf("%s, statement %d: no plan: %v", screen, n, err)
		return
	}
	fmt.Fprintf(b, "```text\n%s\n```\n\n", plan)
}

func oneLine(sql string) string {
	return strings.Join(strings.Fields(sql), " ")
}

// explain runs EXPLAIN (ANALYZE, BUFFERS) of s in a transaction it rolls
// back, so that a write is planned and run but leaves nothing.
func explain(ctx context.Context, w *world, s statement) (string, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+s.sql, s.args...)
	if err != nil {
		return "", err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", err
	}
	return strings.Join(lines, "\n"), nil
}

type unusedIndex struct {
	name, table, size, definition  string
	unique, constraint, foreignKey bool
}

// writeUnused lists the app schema's indexes that no scan has used since the
// statistics were last reset, with the review's verdict on each.
func writeUnused(ctx context.Context, t *testing.T, b *strings.Builder, w *world) {
	t.Helper()
	rows, err := w.pool.Query(ctx, `
		SELECT s.indexrelname, s.relname, pg_size_pretty(pg_relation_size(s.indexrelid)), pg_get_indexdef(s.indexrelid),
		       i.indisunique OR i.indisprimary,
		       EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid = s.indexrelid),
		       EXISTS (SELECT 1 FROM pg_constraint c
		                WHERE c.contype = 'f' AND c.conrelid = i.indrelid
		                  AND (SELECT array_agg(k ORDER BY k) FROM unnest(c.conkey) k)
		                    = (SELECT array_agg(k ORDER BY k) FROM unnest(i.indkey::int2[]) WITH ORDINALITY x(k, o)
		                        WHERE o <= cardinality(c.conkey)))
		  FROM pg_stat_user_indexes s JOIN pg_index i ON i.indexrelid = s.indexrelid
		 WHERE s.schemaname = 'app' AND s.idx_scan = 0
		 ORDER BY s.relname, s.indexrelname`)
	if err != nil {
		t.Fatalf("unused indexes: %v", err)
	}
	found, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (unusedIndex, error) {
		var u unusedIndex
		err := row.Scan(&u.name, &u.table, &u.size, &u.definition, &u.unique, &u.constraint, &u.foreignKey)
		return u, err
	})
	if err != nil {
		t.Fatalf("unused indexes: %v", err)
	}
	var reset string
	if err := w.pool.QueryRow(ctx, `SELECT coalesce(stats_reset::text, 'never, so since the database was created') FROM pg_stat_database WHERE datname = current_database()`).Scan(&reset); err != nil {
		t.Fatalf("unused indexes: %v", err)
	}
	fmt.Fprintf(b, "## Unused indexes\n\n%d indexes in schema `app` show `idx_scan = 0` in `pg_stat_user_indexes`, "+
		"counted since the statistics were last reset (%s): the seed's own reads and foreign-key checks, then the screens above.\n\n", len(found), reset)
	b.WriteString("| Index | Table | Size | Verdict |\n|---|---|---|---|\n")
	for _, u := range found {
		fmt.Fprintf(b, "| `%s` | `%s` | %s | %s |\n", u.name, u.table, u.size, verdict(u))
	}
	b.WriteString("\n")
}

func verdict(u unusedIndex) string {
	if v, ok := unusedVerdicts[u.name]; ok {
		return v
	}
	switch {
	case u.unique:
		return "Keep: it enforces a key (`" + u.definition + "`); a key is a rule, used or not."
	case u.constraint:
		return "Keep: it backs a constraint (`" + u.definition + "`)."
	case u.foreignKey:
		return "Keep: it backs a foreign key, so that deleting or re-keying the parent row does not scan this table."
	default:
		return "**No verdict yet.**"
	}
}
