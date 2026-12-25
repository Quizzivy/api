//go:build integration

package maintenance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"quizzivy/internal/core/maintenance"
	"quizzivy/internal/platform/db"
)

const maintenanceRole = "quizzivy_maintenance"

const (
	studentPlaceholder = "Học viên đã ẩn danh"
	userPlaceholder    = "Người dùng đã ẩn danh"
	removedPayload     = `{"removed": true}`
	answerPayload      = `{"text": "câu trả lời"}`
)

type sweepWorld struct {
	t         *testing.T
	ctx       context.Context
	q         db.Conn
	conn      db.Conn
	exact     bool
	margin    time.Duration
	role      string
	teacher   string
	version   string
	questions [3]string
}

func newSweepWorld(t *testing.T) *sweepWorld {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, sharedScratch(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	w := &sweepWorld{t: t, ctx: ctx, q: tx, conn: tx, exact: true, margin: time.Second}
	w.seed()
	return w
}

func newRoleWorld(t *testing.T) *sweepWorld {
	t.Helper()
	iso := newIsolated(t)
	w := &sweepWorld{t: t, ctx: iso.ctx, q: iso.owner, conn: iso.role, margin: time.Minute, role: maintenanceRole}
	w.seed()
	return w
}

func eachWorld(t *testing.T, test func(t *testing.T, w *sweepWorld)) {
	t.Helper()
	t.Run("owner in a rolled-back transaction", func(t *testing.T) { test(t, newSweepWorld(t)) })
	t.Run("maintenance role", func(t *testing.T) { test(t, newRoleWorld(t)) })
}

func (w *sweepWorld) seed() {
	w.teacher = w.user("Giáo viên Lan", "admin")
	test := w.id(`INSERT INTO app.tests(title, status, current_version, created_by, owner_id)
		VALUES ('Bài kiểm tra', 'published', 1, $1, $1) RETURNING id::text`, w.teacher)
	w.version = w.id(`INSERT INTO app.test_versions(test_id, version, total_points, published_by)
		VALUES ($1, 1, 3, $2) RETURNING id::text`, test, w.teacher)
	section := w.id(`INSERT INTO app.test_version_sections(test_version_id, ordinal, title)
		VALUES ($1, 0, 'Phần 1') RETURNING id::text`, w.version)
	for i := range w.questions {
		w.questions[i] = w.id(`INSERT INTO app.test_version_questions(test_version_section_id, ordinal, type, prompt, points)
			VALUES ($1, $2, 'short_answer', 'Câu hỏi', 1) RETURNING id::text`, section, i)
	}
}

func (w *sweepWorld) sameInstant(got, want time.Time) bool {
	if w.exact {
		return got.Equal(want)
	}
	return got.Sub(want).Abs() < 10*time.Second
}

func (w *sweepWorld) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.q.Exec(w.ctx, sql, args...); err != nil {
		w.t.Fatalf("%v\n%s", err, sql)
	}
}

func (w *sweepWorld) id(sql string, args ...any) string {
	w.t.Helper()
	var id string
	if err := w.q.QueryRow(w.ctx, sql, args...).Scan(&id); err != nil {
		w.t.Fatalf("%v\n%s", err, sql)
	}
	return id
}

func (w *sweepWorld) count(sql string, args ...any) int {
	w.t.Helper()
	var n int
	if err := w.q.QueryRow(w.ctx, sql, args...).Scan(&n); err != nil {
		w.t.Fatalf("%v\n%s", err, sql)
	}
	return n
}

func (w *sweepWorld) cutoff(months int) time.Time {
	w.t.Helper()
	var at time.Time
	err := w.q.QueryRow(w.ctx,
		`SELECT (CURRENT_TIMESTAMP AT TIME ZONE 'UTC' - make_interval(months => $1)) AT TIME ZONE 'UTC'`, months).Scan(&at)
	if err != nil {
		w.t.Fatal(err)
	}
	return at
}

func (w *sweepWorld) retention(answers *int, events int, accounts *int) {
	w.t.Helper()
	w.exec(`UPDATE app.organization_settings
		   SET keep_answers_months = $1, keep_focus_events_months = $2, anonymise_disabled_after_months = $3`, answers, events, accounts)
}

func months(n int) *int { return &n }

func (w *sweepWorld) user(name, role string) string {
	return w.id(`INSERT INTO app.users(email, full_name, display_name, phone, avatar_key, role_id, password_hash, must_change_password)
		VALUES (gen_random_uuid()::text || '@example.test', $1, $1, '0901234567', 'avatars/mau.png',
		        (SELECT id FROM app.roles WHERE builtin_key = $2), 'hash', true) RETURNING id::text`, name, role)
}

func (w *sweepWorld) disable(user string, at time.Time) {
	w.t.Helper()
	w.exec(`UPDATE app.users SET disabled_at = $2 WHERE id = $1`, user, at)
}

func (w *sweepWorld) assignment(opens, closes time.Time, closed *time.Time) string {
	w.t.Helper()
	return w.id(`INSERT INTO app.assignments(test_id, test_version_id, opens_at, closes_at, closed_at, duration_minutes, created_by, published_at)
		SELECT test_id, id, $2, $3, $4, 45, $5, $2 FROM app.test_versions WHERE id = $1
		RETURNING id::text`, w.version, opens, closes, closed, w.teacher)
}

func (w *sweepWorld) closedAt(at time.Time) string {
	return w.assignment(at.Add(-48*time.Hour), at, nil)
}

func (w *sweepWorld) attempt(assignment, student, status string, at time.Time) string {
	w.t.Helper()
	return w.id(`INSERT INTO app.attempts(assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed,
			beacon_token_hash, started_at, deadline_at, submitted_at, graded_at, void_reason)
		SELECT $1::uuid, a.test_version_id, $2::uuid, 1, $3::text::app.attempt_status, uuidv7(), 1,
		       sha256('beacon'::bytea), $4::timestamptz - interval '2 hours',
		       CASE WHEN $3::text = 'timed_out' THEN $4::timestamptz ELSE $4::timestamptz + interval '1 hour' END,
		       CASE WHEN $3::text IN ('submitted', 'graded', 'voided') THEN $4::timestamptz END,
		       CASE WHEN $3::text = 'graded' THEN $4::timestamptz END,
		       CASE WHEN $3::text = 'voided' THEN 'đề lỗi' END
		  FROM app.assignments a WHERE a.id = $1::uuid
		RETURNING id::text`, assignment, student, status, at)
}

func (w *sweepWorld) override(assignment, student string, closes time.Time) {
	w.t.Helper()
	w.exec(`INSERT INTO app.assignment_student_overrides(assignment_id, student_id, closes_at, reason)
		VALUES ($1, $2, $3, 'gia hạn cho học viên')`, assignment, student, closes)
}

func (w *sweepWorld) durationOnly(assignment, student string) {
	w.t.Helper()
	w.exec(`INSERT INTO app.assignment_student_overrides(assignment_id, student_id, duration_minutes, reason)
		VALUES ($1, $2, 90, 'thêm thời gian làm bài')`, assignment, student)
}

func (w *sweepWorld) answers(attempt string) {
	w.t.Helper()
	for _, q := range w.questions[:2] {
		w.exec(`INSERT INTO app.attempt_answers(attempt_id, question_id, payload, requires_manual, auto_score, manual_score,
				graded_by, graded_at, grader_comment)
			VALUES ($1, $2, $3::text::jsonb, true, 1, 2, $4, now(), 'Làm tốt')`, attempt, q, answerPayload, w.teacher)
	}
}

// late is an answer that arrived after the time ran out, over one that counted
// when accepted is true.
func (w *sweepWorld) late(attempt string, accepted bool) {
	w.t.Helper()
	w.exec(`INSERT INTO app.attempt_late_answers(attempt_id, question_id, payload, received_at, last_heard_at, result_released,
			accepted_at, accepted_by, replaced_payload)
		VALUES ($1, $2, $3::text::jsonb, now(), now(), false, CASE WHEN $4 THEN now() END, CASE WHEN $4 THEN $5::uuid END,
			CASE WHEN $4 THEN $3::text::jsonb END)`, attempt, w.questions[0], answerPayload, accepted, w.teacher)
}

func (w *sweepWorld) payloads(attempt string) []string {
	w.t.Helper()
	rows, err := w.q.Query(w.ctx, `SELECT payload::text FROM app.attempt_answers WHERE attempt_id = $1 ORDER BY question_id`, attempt)
	if err != nil {
		w.t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *sweepWorld) removed(attempt string) bool {
	w.t.Helper()
	payloads := w.payloads(attempt)
	if len(payloads) == 0 {
		w.t.Fatalf("attempt %s has no answers", attempt)
	}
	for _, p := range payloads {
		var parsed map[string]any
		if err := json.Unmarshal([]byte(p), &parsed); err != nil {
			w.t.Fatal(err)
		}
		switch {
		case len(parsed) == 1 && parsed["removed"] == true:
		case parsed["text"] == "câu trả lời":
			return false
		default:
			w.t.Fatalf("attempt %s holds %s", attempt, p)
		}
	}
	return true
}

func (w *sweepWorld) event(attempt string, received time.Time) {
	w.t.Helper()
	w.exec(`INSERT INTO app.attempt_events(attempt_id, session_id, kind, occurred_at, received_at)
		VALUES ($1, uuidv7(), 'window_blur', $2, $2)`, attempt, received)
}

func (w *sweepWorld) audits(action string) int {
	w.t.Helper()
	return w.count(`SELECT count(*) FROM app.audit_log WHERE action = $1`, action)
}

func (w *sweepWorld) sweep(opts maintenance.SweepOptions) maintenance.SweepReport {
	w.t.Helper()
	if opts.Batch == 0 {
		opts.Batch = 100
	}
	if opts.Budget == 0 {
		opts.Budget = time.Minute
	}
	report, err := maintenance.RetentionSweep(w.ctx, w.conn, opts)
	if err != nil {
		w.t.Fatalf("sweep: %v (%+v)", err, report)
	}
	if w.role != "" && report.DatabaseRole != w.role {
		w.t.Fatalf("the sweep ran as %q, want %q", report.DatabaseRole, w.role)
	}
	return report
}

func (w *sweepWorld) noActorOnAnyAudit() {
	w.t.Helper()
	if n := w.count(`SELECT count(*) FROM app.audit_log WHERE actor_user_id IS NOT NULL AND action IN
		('retention.answers_removed', 'integrity.retained', 'user.anonymized')`); n != 0 {
		w.t.Fatalf("%d sweep audit rows name an actor", n)
	}
}

type answerCase struct {
	name     string
	attempt  string
	wantGone bool
}

func TestTheAnswersStepRemovesAnswersOncePastTheCutoffOnBothClocks(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(months(12), 13, nil)
		cutoff := w.cutoff(12)
		before, after := cutoff.Add(-w.margin), cutoff.Add(w.margin)
		old := w.closedAt(before)

		var cases []answerCase
		add := func(name, assignment, status string, at time.Time, wantGone bool) {
			attempt := w.attempt(assignment, w.user("Học viên", "student"), status, at)
			w.answers(attempt)
			cases = append(cases, answerCase{name, attempt, wantGone})
		}
		addOverridden := func(name, assignment, status string, at, closes time.Time, wantGone bool) {
			student := w.user("Học viên", "student")
			attempt := w.attempt(assignment, student, status, at)
			w.override(assignment, student, closes)
			w.answers(attempt)
			cases = append(cases, answerCase{name, attempt, wantGone})
		}
		addUnsubmitted := func(name, assignment string, deadline time.Time, wantGone bool) {
			attempt := w.attempt(assignment, w.user("Học viên", "student"), "voided", deadline.Add(-time.Hour))
			w.exec(`UPDATE app.attempts SET submitted_at = NULL WHERE id = $1`, attempt)
			w.answers(attempt)
			cases = append(cases, answerCase{name, attempt, wantGone})
		}
		add("submitted just before the cutoff", old, "submitted", before, true)
		add("graded just before the cutoff", old, "graded", before, true)
		add("voided after it was submitted, just before the cutoff", old, "voided", before, true)
		add("timed out without a submission, by its deadline", old, "timed_out", before, true)
		addUnsubmitted("voided before it was submitted, by its deadline", old, before, true)
		add("submitted just after the cutoff", old, "submitted", after, false)
		add("graded just after the cutoff", old, "graded", after, false)
		add("voided after it was submitted, just after the cutoff", old, "voided", after, false)
		add("timed out, deadline just after the cutoff", old, "timed_out", after, false)
		addUnsubmitted("voided before it was submitted, deadline just after the cutoff", old, after, false)
		add("in progress, however old and overdue", old, "in_progress", before.Add(-time.Hour), false)
		add("in progress, deadline just after the cutoff", old, "in_progress", after.Add(-time.Hour), false)
		add("in progress, its assignment closing just after the cutoff", w.closedAt(after), "in_progress", before.Add(-time.Hour), false)
		add("old attempt, assignment closed just after the cutoff", w.closedAt(after), "submitted", before.Add(-time.Hour), false)
		add("old attempt, assignment still to close", w.assignment(before.Add(-48*time.Hour), cutoff.AddDate(0, 6, 0), nil), "submitted", before.Add(-time.Hour), false)
		closedBefore := before
		add("old attempt, assignment closed by hand before the cutoff", w.assignment(before.Add(-48*time.Hour), cutoff.AddDate(0, 6, 0), &closedBefore), "submitted", before.Add(-time.Hour), true)
		closedAfter := after
		add("old attempt, assignment closed by hand after the scheduled close, which was before the cutoff", w.assignment(before.Add(-48*time.Hour), before.Add(-time.Hour), &closedAfter), "submitted", before.Add(-time.Hour), true)
		addOverridden("old attempt, closed assignment, the student's override keeps it open well past the cutoff", old, "submitted", before, cutoff.AddDate(0, 6, 0), false)
		addOverridden("old attempt, closed assignment, the student's override closing just after the cutoff", old, "submitted", before, after, false)
		addOverridden("old attempt, closed assignment, the student's override closing just before the cutoff", old, "submitted", before, cutoff.Add(-w.margin/2), true)
		addOverridden("old attempt, closed assignment, the student's override earlier than the assignment's close", old, "submitted", before, before.Add(-24*time.Hour), true)
		addOverridden("in progress, deadline long past, the student's override keeps the assignment open", old, "in_progress", before.Add(-time.Hour), cutoff.AddDate(0, 6, 0), false)
		other := w.user("Học viên khác", "student")
		w.override(old, other, cutoff.AddDate(0, 6, 0))
		add("old attempt, another student's override on the same assignment", old, "submitted", before, true)
		if w.exact {
			addOverridden("old attempt, closed assignment, the student's override closing exactly at the cutoff", old, "submitted", before, cutoff, false)
			add("submitted exactly at the cutoff", old, "submitted", cutoff, false)
			add("old attempt, assignment closing exactly at the cutoff", w.closedAt(cutoff), "submitted", before.Add(-time.Hour), false)
		}

		var due int
		for _, c := range cases {
			if c.wantGone {
				due++
			}
		}
		scoresBefore := w.count(`SELECT count(*) FROM app.attempt_answers WHERE auto_score = 1 AND manual_score = 2 AND final_score = 2`)

		report := w.sweep(maintenance.SweepOptions{Apply: true})
		for _, c := range cases {
			if got := w.removed(c.attempt); got != c.wantGone {
				t.Errorf("%s: removed = %v, want %v", c.name, got, c.wantGone)
			}
		}
		if !report.Answers.Enabled || report.Answers.Cutoff == nil || !w.sameInstant(*report.Answers.Cutoff, cutoff) {
			t.Errorf("answers step = %+v, want enabled with cutoff %s", report.Answers, cutoff)
		}
		if report.Answers.OverdueInProgress != 1 {
			t.Errorf("overdueInProgress = %d, want the one attempt in progress past its deadline on a closed assignment", report.Answers.OverdueInProgress)
		}
		if report.Answers.Attempts != int64(due) || report.Answers.Answers != int64(2*due) {
			t.Errorf("answers step counted %d attempts and %d answers, want %d and %d", report.Answers.Attempts, report.Answers.Answers, due, 2*due)
		}
		if got := w.count(`SELECT count(*) FROM app.attempt_answers WHERE auto_score = 1 AND manual_score = 2 AND final_score = 2
			AND grader_comment = 'Làm tốt' AND graded_by IS NOT NULL AND requires_manual`); got != scoresBefore {
			t.Errorf("scores, comments and the grader survive on %d of %d answers", got, scoresBefore)
		}
		if !report.Complete || !report.Applied || report.DatabaseRole == "" {
			t.Errorf("report = %+v", report)
		}

		if got := w.audits("retention.answers_removed"); got != 1 {
			t.Fatalf("%d answers_removed entries for one batch, want 1", got)
		}
		var diff map[string]any
		var entity string
		if err := w.q.QueryRow(w.ctx, `SELECT entity, diff FROM app.audit_log WHERE action = 'retention.answers_removed'`).Scan(&entity, &diff); err != nil {
			t.Fatal(err)
		}
		if entity != "attempt_answers" || diff["attempts"] != float64(due) || diff["answers"] != float64(2*due) || diff["databaseRole"] == nil || diff["cutoff"] == nil {
			t.Errorf("audit entry = %s %v", entity, diff)
		}
		w.noActorOnAnyAudit()

		again := w.sweep(maintenance.SweepOptions{Apply: true})
		if again.Answers.Attempts != 0 || again.Answers.Answers != 0 || w.audits("retention.answers_removed") != 1 {
			t.Errorf("a second run did work: %+v, %d entries", again.Answers, w.audits("retention.answers_removed"))
		}
	})
}

// TestTheAnswersStepRemovesTheLateAnswersToo fails when what a student wrote
// outlives the policy because it arrived after the time ran out: beside the
// answers that count, on a paper with none, or as what an accepted one replaced.
func TestTheAnswersStepRemovesTheLateAnswersToo(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(months(12), 13, nil)
		before, after := w.cutoff(12).Add(-w.margin), w.cutoff(12).Add(w.margin)
		old := w.closedAt(before)
		both := w.attempt(old, w.user("Học viên", "student"), "timed_out", before)
		w.answers(both)
		w.late(both, true)
		alone := w.attempt(old, w.user("Học viên", "student"), "timed_out", before)
		w.late(alone, false)
		recent := w.attempt(old, w.user("Học viên", "student"), "timed_out", after)
		w.late(recent, true)

		first := w.sweep(maintenance.SweepOptions{Apply: true})
		if first.Answers.Attempts != 2 || first.Answers.Answers != 4 {
			t.Errorf("removed %d answers of %d attempts, want 4 of 2", first.Answers.Answers, first.Answers.Attempts)
		}
		held := func(attempt string) int {
			return w.count(`SELECT count(*) FROM app.attempt_late_answers WHERE attempt_id = $1 AND (payload <> $2::text::jsonb OR replaced_payload IS NOT NULL)`, attempt, removedPayload)
		}
		if held(both) != 0 || held(alone) != 0 || held(recent) != 1 {
			t.Errorf("late answers still held: %d, %d and %d, want 0, 0 and the recent one", held(both), held(alone), held(recent))
		}
		if got := w.count(`SELECT count(*) FROM app.attempt_late_answers WHERE accepted_at IS NOT NULL AND accepted_by IS NOT NULL`); got != 2 {
			t.Errorf("%d acceptances are still on record, want 2", got)
		}
		if again := w.sweep(maintenance.SweepOptions{Apply: true}); again.Answers.Answers != 0 || w.audits("retention.answers_removed") != 1 {
			t.Errorf("a second run did work: %+v", again.Answers)
		}
	})
}

func TestTheAnswersStepLeavesWhatItAlreadyRemovedAloneAndAFinishedRunDoesNothing(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(months(12), 13, nil)
		before := w.cutoff(12).Add(-w.margin)
		old := w.closedAt(before)
		half := w.attempt(old, w.user("Học viên", "student"), "submitted", before)
		w.answers(half)
		w.exec(`UPDATE app.attempt_answers SET payload = $2::text::jsonb WHERE attempt_id = $1 AND question_id = $3`,
			half, removedPayload, w.questions[0])
		for range 3 {
			w.answers(w.attempt(old, w.user("Học viên", "student"), "submitted", before))
		}

		first := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 2})
		if first.Answers.Attempts != 4 || first.Answers.Answers != 7 {
			t.Errorf("first run removed %d answers of %d attempts, want 7 of 4: an answer already removed is not removed again", first.Answers.Answers, first.Answers.Attempts)
		}
		entries := w.audits("retention.answers_removed")
		if entries != 2 {
			t.Errorf("%d audit entries for two batches that removed answers, want 2", entries)
		}

		again := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 2})
		if again.Answers.Attempts != 0 || again.Answers.Answers != 0 || again.Answers.Batches != 1 {
			t.Errorf("a second run did work: %+v, want no attempts, no answers and one empty batch", again.Answers)
		}
		if got := w.audits("retention.answers_removed"); got != entries {
			t.Errorf("a second run wrote %d audit entries", got-entries)
		}
	})
}

func TestEveryAttemptStatusIsDecidedByTheAnswersRule(t *testing.T) {
	w := newSweepWorld(t)
	rows, err := w.q.Query(w.ctx, `SELECT unnest(enum_range(NULL::app.attempt_status))::text ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	statuses, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"graded", "in_progress", "submitted", "timed_out", "voided"}
	if !slices.Equal(statuses, want) {
		t.Errorf("attempt statuses are %v, the retention rule (shared/retention) was written for %v: decide whether an answer of the new one is removed", statuses, want)
	}
}

func TestDefaultRetentionKeepsEveryAnswerAndEveryAccount(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, nil)
		old := w.cutoff(240)
		attempt := w.attempt(w.closedAt(old), w.user("Học viên", "student"), "submitted", old)
		w.answers(attempt)
		gone := w.user("Học viên cũ", "student")
		w.disable(gone, old)

		report := w.sweep(maintenance.SweepOptions{Apply: true})
		if report.Answers.Enabled || report.Accounts.Enabled || report.Answers.Cutoff != nil || report.Accounts.Cutoff != nil {
			t.Errorf("steps = %+v, %+v", report.Answers, report.Accounts)
		}
		if w.removed(attempt) {
			t.Error("an answer was removed with keep_answers_months unset")
		}
		if got := w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND full_name = 'Học viên cũ'`, gone); got != 1 {
			t.Error("an account was anonymised with anonymise_disabled_after_months unset")
		}
		if n := w.audits("retention.answers_removed") + w.audits("user.anonymized"); n != 0 {
			t.Errorf("%d audit entries for a sweep that did nothing", n)
		}
	})
}

func TestADryRunCountsWhatARunWouldDoAndWritesNothing(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(months(12), 6, months(12))
		cutoff := w.cutoff(12)
		old := w.closedAt(cutoff.Add(-24 * time.Hour))
		attempt := w.attempt(old, w.user("Học viên", "student"), "submitted", cutoff.Add(-24*time.Hour))
		w.answers(attempt)
		w.event(attempt, w.cutoff(6).Add(-time.Hour))
		extended := w.user("Học viên được gia hạn", "student")
		w.override(old, extended, cutoff.AddDate(0, 6, 0))
		w.answers(w.attempt(old, extended, "submitted", cutoff.Add(-24*time.Hour)))
		gone := w.user("Học viên đã khoá", "student")
		w.disable(gone, cutoff.Add(-time.Hour))
		sitting := w.user("Học viên đang làm bài", "student")
		w.disable(sitting, cutoff.Add(-time.Hour))
		w.attempt(old, sitting, "in_progress", cutoff.Add(-24*time.Hour))
		owner := w.user("Giáo viên có lớp", "teacher")
		w.disable(owner, cutoff.Add(-time.Hour))
		w.id(`INSERT INTO app.classes(name, teacher_id) VALUES ('Lớp còn dạy', $1) RETURNING id::text`, owner)
		audits := w.count(`SELECT count(*) FROM app.audit_log`)

		dry := w.sweep(maintenance.SweepOptions{})
		if dry.Applied {
			t.Error("a dry run reports itself applied")
		}
		if dry.Answers.Attempts != 1 || dry.Answers.Answers != 2 || dry.FocusEvents.Events != 1 ||
			dry.Accounts.Anonymise != 1 || dry.Accounts.SkippedOwners != 1 || dry.Accounts.SkippedInProgress != 1 {
			t.Errorf("dry run counted %+v %+v %+v", dry.Answers, dry.FocusEvents, dry.Accounts)
		}
		if w.removed(attempt) || w.count(`SELECT count(*) FROM app.attempt_events WHERE attempt_id = $1`, attempt) != 1 ||
			w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND full_name = 'Học viên đã khoá'`, gone) != 1 {
			t.Error("a dry run changed data")
		}
		if got := w.count(`SELECT count(*) FROM app.audit_log`); got != audits {
			t.Errorf("a dry run wrote %d audit entries", got-audits)
		}

		run := w.sweep(maintenance.SweepOptions{Apply: true})
		if run.Answers.Attempts != dry.Answers.Attempts || run.Answers.Answers != dry.Answers.Answers ||
			run.FocusEvents.Events != dry.FocusEvents.Events || run.Accounts.Anonymise != dry.Accounts.Anonymise ||
			run.Accounts.SkippedOwners != dry.Accounts.SkippedOwners || run.Accounts.SkippedInProgress != dry.Accounts.SkippedInProgress {
			t.Errorf("the run did %+v %+v %+v, the dry run counted %+v %+v %+v",
				run.Answers, run.FocusEvents, run.Accounts, dry.Answers, dry.FocusEvents, dry.Accounts)
		}
	})
}

func TestTheAnswersStepWorksInBatchesAndKeepsAnAuditEntryForEach(t *testing.T) {
	w := newSweepWorld(t)
	w.retention(months(12), 13, nil)
	at := w.cutoff(12).Add(-time.Hour)
	assignment := w.closedAt(at)
	var attempts []string
	for range 5 {
		attempt := w.attempt(assignment, w.user("Học viên", "student"), "submitted", at)
		w.answers(attempt)
		attempts = append(attempts, attempt)
	}
	report := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 2})
	if report.Answers.Batches != 3 || report.Answers.Attempts != 5 || report.Answers.Answers != 10 {
		t.Errorf("answers step = %+v, want 3 batches of 5 attempts and 10 answers", report.Answers)
	}
	for _, attempt := range attempts {
		if !w.removed(attempt) {
			t.Errorf("attempt %s kept its answers", attempt)
		}
	}
	if got := w.audits("retention.answers_removed"); got != 3 {
		t.Errorf("%d entries for 3 batches", got)
	}
}

func TestARunWhoseBudgetHasEndedDoesNothingAndTheNextRunFinishes(t *testing.T) {
	w := newSweepWorld(t)
	w.retention(months(12), 13, nil)
	at := w.cutoff(12).Add(-time.Hour)
	attempt := w.attempt(w.closedAt(at), w.user("Học viên", "student"), "submitted", at)
	w.answers(attempt)

	spent, err := maintenance.RetentionSweep(w.ctx, w.conn, maintenance.SweepOptions{Apply: true, Batch: 10, Budget: time.Nanosecond})
	if err != nil {
		t.Fatalf("an ended budget is not a failure: %v", err)
	}
	if spent.Complete || len(spent.Failed) != 0 || w.removed(attempt) {
		t.Errorf("report = %+v, removed = %v", spent, w.removed(attempt))
	}
	if next := w.sweep(maintenance.SweepOptions{Apply: true}); !next.Complete || !w.removed(attempt) {
		t.Errorf("the next run did not finish: %+v", next)
	}
}

func TestTheEventsStepUsesTheConfiguredMonthsOnReceiptAndClose(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 6, nil)
		cutoff := w.cutoff(6)
		before, after := cutoff.Add(-w.margin), cutoff.Add(w.margin)
		student := w.user("Học viên", "student")
		closedAssignment := w.closedAt(before)
		closed := w.attempt(closedAssignment, student, "submitted", before)
		openAssignment := w.assignment(before.Add(-48*time.Hour), cutoff.AddDate(0, 3, 0), nil)
		open := w.attempt(openAssignment, w.user("Học viên khác", "student"), "submitted", before)
		closedLate := w.attempt(w.closedAt(after), w.user("Học viên nữa", "student"), "submitted", before)

		overriddenOn := func(assignment string, closes *time.Time) string {
			student := w.user("Học viên có ngoại lệ", "student")
			attempt := w.attempt(assignment, student, "submitted", before)
			if closes == nil {
				w.durationOnly(assignment, student)
			} else {
				w.override(assignment, student, *closes)
			}
			return attempt
		}
		overridden := func(closes *time.Time) string { return overriddenOn(closedAssignment, closes) }
		longExtension, justAfter, justBefore, earlier := cutoff.AddDate(0, 6, 0), after, cutoff.Add(-w.margin/2), before.Add(-24*time.Hour)
		heldOpenLong := overridden(&longExtension)
		heldOpenBriefly := overridden(&justAfter)
		extensionPassed := overridden(&justBefore)
		extensionEarlier := overridden(&earlier)
		durationOnly := overridden(nil)
		stillOpenDespiteEarlierOverride := overriddenOn(openAssignment, &earlier)

		w.event(closed, before)
		remain, swept := 3, 4
		if w.exact {
			w.event(closed, cutoff)
			remain++
		}
		w.event(closed, after)
		w.event(open, before)
		w.event(closedLate, before)
		w.event(heldOpenLong, before)
		w.event(heldOpenBriefly, before)
		w.event(stillOpenDespiteEarlierOverride, before)
		remain += 3
		w.event(extensionPassed, before)
		w.event(extensionEarlier, before)
		w.event(durationOnly, before)

		if dry := w.sweep(maintenance.SweepOptions{}); dry.FocusEvents.Events != int64(swept) {
			t.Errorf("the dry run counts %d events, want the %d the apply removes", dry.FocusEvents.Events, swept)
		}
		report := w.sweep(maintenance.SweepOptions{Apply: true})
		if report.FocusEvents.Events != int64(swept) || !w.sameInstant(report.FocusEvents.Cutoff, cutoff) {
			t.Errorf("events step = %+v, want %d events at cutoff %s", report.FocusEvents, swept, cutoff)
		}
		if got := w.count(`SELECT count(*) FROM app.attempt_events`); got != remain {
			t.Errorf("%d events remain, want %d", got, remain)
		}
		for name, attempt := range map[string]string{"override keeping the assignment open for months": heldOpenLong, "override closing just after the cutoff": heldOpenBriefly, "override earlier than the cutoff on an assignment that is still open": stillOpenDespiteEarlierOverride} {
			if w.count(`SELECT count(*) FROM app.attempt_events WHERE attempt_id = $1`, attempt) != 1 {
				t.Errorf("the event of an attempt with an %s was removed", name)
			}
		}
		for name, attempt := range map[string]string{"override that closed before the cutoff": extensionPassed, "override earlier than the assignment's close": extensionEarlier, "override that sets only a duration": durationOnly} {
			if w.count(`SELECT count(*) FROM app.attempt_events WHERE attempt_id = $1`, attempt) != 0 {
				t.Errorf("the event of an attempt with an %s was kept", name)
			}
		}
		if got := w.count(`SELECT count(*) FROM app.attempts`); got != 9 {
			t.Errorf("%d attempts remain, want 9", got)
		}
		if w.audits("integrity.retained") != 1 {
			t.Errorf("%d integrity.retained entries", w.audits("integrity.retained"))
		}
		w.noActorOnAnyAudit()
	})
}

func TestTheEventsStepPagesByReceiptTimeAndIdWithoutSkippingTiedEvents(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 6, nil)
		cutoff := w.cutoff(6)
		before := cutoff.Add(-w.margin)
		due := w.attempt(w.closedAt(before), w.user("Học viên", "student"), "submitted", before)
		held := w.attempt(w.assignment(before.Add(-48*time.Hour), cutoff.AddDate(0, 3, 0), nil), w.user("Học viên khác", "student"), "submitted", before)
		for range 7 {
			w.event(due, before)
		}
		for range 4 {
			w.event(held, before)
		}
		w.event(held, before.Add(-time.Hour))
		w.event(held, before.Add(-2*time.Hour))

		report := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 3})
		if report.FocusEvents.Events != 7 || report.FocusEvents.Batches != 3 {
			t.Errorf("events step = %+v, want 7 events in 3 batches", report.FocusEvents)
		}
		if w.count(`SELECT count(*) FROM app.attempt_events WHERE attempt_id = $1`, due) != 0 ||
			w.count(`SELECT count(*) FROM app.attempt_events WHERE attempt_id = $1`, held) != 6 {
			t.Error("a batch boundary inside events received at the same instant skipped one, or removed an event that is held")
		}
		if again := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 3}); again.FocusEvents.Events != 0 || again.FocusEvents.Batches != 1 {
			t.Errorf("a second run = %+v, want one empty batch", again.FocusEvents)
		}
	})
}

type accountFixture struct {
	pupil, staff, active, recent, owner, sitting, boundary string
	attempt                                                string
}

func (w *sweepWorld) accounts(cutoff time.Time) accountFixture {
	w.t.Helper()
	before := cutoff.Add(-w.margin)
	var f accountFixture
	f.pupil = w.user("Nguyễn Văn Nam", "student")
	f.staff = w.user("Trần Thị Hoa", "teacher")
	f.active = w.user("Lê Văn Bình", "student")
	f.recent = w.user("Phạm Thị Mai", "student")
	f.owner = w.user("Đỗ Văn Sơn", "teacher")
	f.sitting = w.user("Vũ Thị Lan", "student")
	for _, u := range []string{f.pupil, f.staff, f.owner, f.sitting} {
		w.disable(u, before)
	}
	w.disable(f.recent, cutoff.Add(w.margin))
	if w.exact {
		f.boundary = w.user("Ngô Văn Tâm", "student")
		w.disable(f.boundary, cutoff)
	}

	assignment := w.closedAt(cutoff.AddDate(0, -1, 0))
	f.attempt = w.attempt(assignment, f.pupil, "graded", cutoff.AddDate(0, -1, 0))
	w.answers(f.attempt)
	w.attempt(assignment, f.sitting, "in_progress", before)
	w.id(`INSERT INTO app.classes(name, teacher_id) VALUES ('Lớp của thầy Sơn', $1) RETURNING id::text`, f.owner)

	for _, u := range []string{f.pupil, f.staff, f.active} {
		w.exec(`INSERT INTO app.user_identities(user_id, provider, provider_user_id, email_at_link)
			VALUES ($1::uuid, 'google', $1::uuid::text, $1::uuid::text || '@example.test')`, u)
		w.exec(`INSERT INTO app.refresh_tokens(user_id, family_id, token_hash, expires_at)
			VALUES ($1::uuid, gen_random_uuid(), sha256($1::uuid::text::bytea), now() + interval '1 day')`, u)
		w.exec(`INSERT INTO app.set_password_tokens(user_id, token_hash, purpose, expires_at)
			VALUES ($1::uuid, sha256('unused'::bytea || $1::uuid::text::bytea), 'reset', now() + interval '1 day')`, u)
		w.exec(`INSERT INTO app.set_password_tokens(user_id, token_hash, purpose, expires_at, used_at)
			VALUES ($1::uuid, sha256('used'::bytea || $1::uuid::text::bytea), 'reset', now() + interval '1 day', now())`, u)
	}
	return f
}

func (w *sweepWorld) notification(params string) string {
	w.t.Helper()
	return w.id(`INSERT INTO app.notifications(user_id, kind, params, dedupe_key)
		VALUES ($1, 'attempt.submitted', $2::text::jsonb, gen_random_uuid()::text) RETURNING id::text`, w.teacher, params)
}

func TestTheAccountsStepAnonymisesEveryRoleOnceDisabledPastTheCutoff(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		cutoff := w.cutoff(12)
		f := w.accounts(cutoff)
		byName := w.notification(`{"studentName": "Nguyễn Văn Nam"}`)
		byTeacher := w.notification(`{"teacherName": "Trần Thị Hoa", "count": 2}`)
		nested := w.notification(`{"classNames": ["Lớp 1", "Nguyễn Văn Nam"]}`)
		other := w.notification(`{"studentName": "Lê Văn Bình"}`)
		plain := w.notification(`{"count": 3, "title": "Bài kiểm tra"}`)

		report := w.sweep(maintenance.SweepOptions{Apply: true})
		step := report.Accounts
		if !step.Enabled || step.Cutoff == nil || !w.sameInstant(*step.Cutoff, cutoff) {
			t.Errorf("accounts step = %+v", step)
		}
		if step.Anonymise != 2 || step.SkippedOwners != 1 || step.SkippedInProgress != 1 || step.Notices != 3 {
			t.Errorf("accounts step = %+v, want 2 anonymised, 1 owner and 1 in progress skipped, 3 notices", step)
		}

		for who, want := range map[string]string{f.pupil: studentPlaceholder, f.staff: userPlaceholder} {
			var name, email string
			var display, phone, avatar, password *string
			var mustChange bool
			var disabled *time.Time
			err := w.q.QueryRow(w.ctx, `SELECT full_name, email, display_name, phone, avatar_key, password_hash, must_change_password, disabled_at
				FROM app.users WHERE id = $1`, who).Scan(&name, &email, &display, &phone, &avatar, &password, &mustChange, &disabled)
			if err != nil {
				t.Fatal(err)
			}
			if name != want || email != "anonymous-"+who+"@anonymous.invalid" || display != nil || phone != nil || avatar != nil ||
				password != nil || mustChange || disabled == nil || !disabled.Before(cutoff) {
				t.Errorf("%s holds %q %q %v %v %v %v %v %v", who, name, email, display, phone, avatar, password, mustChange, disabled)
			}
			if w.count(`SELECT count(*) FROM app.user_identities WHERE user_id = $1`, who) != 0 ||
				w.count(`SELECT count(*) FROM app.refresh_tokens WHERE user_id = $1`, who) != 0 {
				t.Errorf("%s keeps a sign-in", who)
			}
			if w.count(`SELECT count(*) FROM app.set_password_tokens WHERE user_id = $1 AND used_at IS NULL AND revoked_at IS NULL`, who) != 0 ||
				w.count(`SELECT count(*) FROM app.set_password_tokens WHERE user_id = $1`, who) != 2 {
				t.Errorf("%s: unused links are not revoked, or a link was deleted", who)
			}
			var diff map[string]any
			if err := w.q.QueryRow(w.ctx, `SELECT diff FROM app.audit_log WHERE action = 'user.anonymized' AND entity = 'users' AND entity_id = $1`, who).Scan(&diff); err != nil {
				t.Fatal(err)
			}
			if diff["reason"] != "retention" || diff["cutoff"] == nil || diff["databaseRole"] == nil || diff["structuredIdentityRemoved"] != true {
				t.Errorf("%s audit diff = %v", who, diff)
			}
		}
		if w.audits("user.anonymized") != 2 || w.audits("student.anonymized") != 0 {
			t.Errorf("%d user.anonymized entries, %d student.anonymized", w.audits("user.anonymized"), w.audits("student.anonymized"))
		}
		w.noActorOnAnyAudit()

		for name, user := range map[string]string{"active": f.active, "disabled after the cutoff": f.recent, "disabled at the cutoff": f.boundary, "owner": f.owner, "sitting": f.sitting} {
			if user == "" {
				continue
			}
			if w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND email NOT LIKE 'anonymous-%'`, user) != 1 {
				t.Errorf("the %s account was anonymised", name)
			}
		}
		if w.count(`SELECT count(*) FROM app.user_identities WHERE user_id = $1`, f.active) != 1 {
			t.Error("an active account lost its Google link")
		}
		if w.count(`SELECT count(*) FROM app.attempts WHERE student_id = $1 AND status = 'graded'`, f.pupil) != 1 || w.removed(f.attempt) {
			t.Error("an anonymised student's attempt or answers changed")
		}
		for id, want := range map[string]int{byName: 0, byTeacher: 0, nested: 0, other: 1, plain: 1} {
			if got := w.count(`SELECT count(*) FROM app.notifications WHERE id = $1`, id); got != want {
				t.Errorf("notification %s: %d rows, want %d", id, got, want)
			}
		}

		again := w.sweep(maintenance.SweepOptions{Apply: true})
		if again.Accounts.Anonymise != 0 || again.Accounts.SkippedOwners != 1 || again.Accounts.SkippedInProgress != 1 || w.audits("user.anonymized") != 2 {
			t.Errorf("a second run: %+v, %d entries", again.Accounts, w.audits("user.anonymized"))
		}
	})
}

func TestOneAccountThatCannotBeAnonymisedDoesNotStopTheOthersAndIsReported(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		at := w.cutoff(12).Add(-time.Hour)
		var users []string
		for range 5 {
			user := w.user("Học viên", "student")
			w.disable(user, at)
			users = append(users, user)
		}
		poisoned := users[2]
		w.exec(`CREATE FUNCTION app.refuse_user() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused'; END $$`)
		w.exec(fmt.Sprintf(`CREATE TRIGGER refuse_user BEFORE UPDATE ON app.users FOR EACH ROW
			WHEN (NEW.id = '%s') EXECUTE FUNCTION app.refuse_user()`, poisoned))

		report, err := maintenance.RetentionSweep(w.ctx, w.conn, maintenance.SweepOptions{Apply: true, Batch: 2, Budget: time.Minute})
		if err == nil || !strings.Contains(err.Error(), "1 accounts could not be anonymised") || !strings.Contains(err.Error(), "refused") {
			t.Fatalf("the sweep returned %v, want an error naming the one account it could not anonymise", err)
		}
		if report.Accounts.Anonymise != 4 || report.Accounts.Failed != 1 || report.Complete || len(report.Failed) != 1 || report.Failed[0].Step != "accounts" {
			t.Errorf("report = %+v", report)
		}
		for _, user := range users {
			want := 1
			if user == poisoned {
				want = 0
			}
			if got := w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND email LIKE 'anonymous-%'`, user); got != want {
				t.Errorf("user %s anonymised = %d, want %d", user, got, want)
			}
		}
		if got := w.audits("user.anonymized"); got != 4 {
			t.Errorf("%d user.anonymized entries, want 4", got)
		}

		w.exec(`DROP TRIGGER refuse_user ON app.users`)
		next := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 2})
		if next.Accounts.Anonymise != 1 || next.Accounts.Failed != 0 || !next.Complete {
			t.Errorf("the next run = %+v, want the one left", next.Accounts)
		}
	})
}

func TestAnAccountSittingATestIsAnonymisedOnceItsAttemptEnds(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		cutoff := w.cutoff(12)
		sitting := w.user("Vũ Thị Lan", "student")
		w.disable(sitting, cutoff.Add(-time.Hour))
		attempt := w.attempt(w.closedAt(cutoff.Add(-time.Hour)), sitting, "in_progress", cutoff.Add(-time.Hour))

		if report := w.sweep(maintenance.SweepOptions{Apply: true}); report.Accounts.SkippedInProgress != 1 || report.Accounts.Anonymise != 0 {
			t.Fatalf("accounts step = %+v", report.Accounts)
		}
		w.exec(`UPDATE app.attempts SET status = 'timed_out' WHERE id = $1`, attempt)
		if report := w.sweep(maintenance.SweepOptions{Apply: true}); report.Accounts.Anonymise != 1 || report.Accounts.SkippedInProgress != 0 {
			t.Fatalf("accounts step = %+v", report.Accounts)
		}
	})
}

func TestTheAccountsStepWorksInBatches(t *testing.T) {
	w := newSweepWorld(t)
	w.retention(nil, 13, months(12))
	at := w.cutoff(12).Add(-time.Hour)
	for i := range 5 {
		w.disable(w.user(fmt.Sprintf("Học viên %d", i), "student"), at)
	}
	report := w.sweep(maintenance.SweepOptions{Apply: true, Batch: 2})
	if report.Accounts.Anonymise != 5 || report.Accounts.Batches != 3 {
		t.Errorf("accounts step = %+v, want 5 accounts in 3 batches", report.Accounts)
	}
}

func TestAnAdminDisabledLongAgoIsAnonymisedAndTheLastActiveAdminIsNotTouched(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		at := w.cutoff(12).Add(-time.Hour)
		retired := w.user("Quản trị đã nghỉ", "admin")
		w.disable(retired, at)
		report := w.sweep(maintenance.SweepOptions{Apply: true})
		if report.Accounts.Anonymise != 1 {
			t.Fatalf("accounts step = %+v", report.Accounts)
		}
		var name string
		if err := w.q.QueryRow(w.ctx, `SELECT full_name FROM app.users WHERE id = $1`, retired).Scan(&name); err != nil || name != userPlaceholder {
			t.Errorf("the retired Admin is %q (%v)", name, err)
		}
		if w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND disabled_at IS NULL AND email NOT LIKE 'anonymous-%'`, w.teacher) != 1 {
			t.Error("the active Admin changed")
		}
	})
}

func TestEveryStepIsReadOnlyForTheDryRunAndItsReportCarriesTheRole(t *testing.T) {
	w := newSweepWorld(t)
	w.retention(months(24), 24, months(24))
	report := w.sweep(maintenance.SweepOptions{})
	if report.DatabaseRole == "" || report.Retention.KeepAnswersMonths == nil || *report.Retention.KeepAnswersMonths != 24 ||
		report.Retention.KeepFocusEventsMonths != 24 || *report.Retention.AnonymiseDisabledAfterMonths != 24 {
		t.Errorf("report = %+v", report)
	}
}

func TestSweepOptionsAreCheckedBeforeAnythingIsRead(t *testing.T) {
	ctx := context.Background()
	for name, opts := range map[string]maintenance.SweepOptions{
		"no batch":      {Budget: time.Minute},
		"batch too big": {Batch: 10001, Budget: time.Minute},
		"no budget":     {Batch: 10},
	} {
		if _, err := maintenance.RetentionSweep(ctx, nil, opts); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestAnAccountOwnerIsNeverAnonymisedBySweepOrRequest(t *testing.T) {
	w := newSweepWorld(t)
	w.retention(nil, 13, months(12))
	other := w.user("Quản trị khác", "admin")
	w.user("Quản trị còn lại", "admin")
	w.disable(w.teacher, w.cutoff(12).Add(-time.Hour))
	if report := w.sweep(maintenance.SweepOptions{Apply: true}); report.Accounts.SkippedOwners != 1 || report.Accounts.Anonymise != 0 {
		t.Errorf("accounts step = %+v", report.Accounts)
	}
	if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, w.teacher, true); err == nil {
		t.Error("anonymize-user accepted an owner")
	}
	if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, other, true); err != nil {
		t.Errorf("anonymize-user refused an Admin who owns nothing: %v", err)
	}
}

func TestAnonymizeUserTakesAnyRoleAndAnActiveAccount(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		for role, want := range map[string]string{"student": studentPlaceholder, "teacher": userPlaceholder, "assistant": userPlaceholder} {
			user := w.user("Họ tên thật", role)
			w.exec(`INSERT INTO app.refresh_tokens(user_id, family_id, token_hash, expires_at)
				VALUES ($1::uuid, gen_random_uuid(), sha256($1::uuid::text::bytea), now() + interval '1 day')`, user)
			w.notification(fmt.Sprintf(`{"studentName": %q}`, "Họ tên thật"))

			preview, err := maintenance.AnonymizeUser(w.ctx, w.conn, user, false)
			if err != nil || preview.Applied || preview.UserID != user {
				t.Fatalf("%s preview = %+v, %v", role, preview, err)
			}
			if w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND full_name = 'Họ tên thật' AND disabled_at IS NULL`, user) != 1 {
				t.Fatalf("%s: the dry run changed the account", role)
			}
			for range 2 {
				if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, user, true); err != nil {
					t.Fatalf("%s: %v", role, err)
				}
			}
			var name, email string
			var disabled *time.Time
			if err := w.q.QueryRow(w.ctx, `SELECT full_name, email, disabled_at FROM app.users WHERE id = $1`, user).Scan(&name, &email, &disabled); err != nil {
				t.Fatal(err)
			}
			if name != want || email != "anonymous-"+user+"@anonymous.invalid" || disabled == nil {
				t.Errorf("%s: %q %q %v", role, name, email, disabled)
			}
			if w.count(`SELECT count(*) FROM app.refresh_tokens WHERE user_id = $1`, user) != 0 ||
				w.count(`SELECT count(*) FROM app.notifications WHERE params ->> 'studentName' = 'Họ tên thật'`) != 0 {
				t.Errorf("%s: a session or a notice naming them survives", role)
			}
			var reason string
			if err := w.q.QueryRow(w.ctx, `SELECT diff ->> 'reason' FROM app.audit_log WHERE action = 'user.anonymized' AND entity_id = $1`, user).Scan(&reason); err != nil || reason != "request" {
				t.Errorf("%s: audit reason %q (%v)", role, reason, err)
			}
			if got := w.count(`SELECT count(*) FROM app.audit_log WHERE action = 'user.anonymized' AND entity_id = $1`, user); got != 1 {
				t.Errorf("%s: %d entries after two runs", role, got)
			}
		}
	})
}

func TestAnonymizeUserRefusesWhatItCannotFind(t *testing.T) {
	w := newSweepWorld(t)
	for name, id := range map[string]string{"not a UUID": "nam", "no such account": "00000000-0000-4000-8000-000000000000"} {
		if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, id, true); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	sitting := w.user("Học viên", "student")
	w.attempt(w.closedAt(time.Now().Add(time.Hour)), sitting, "in_progress", time.Now())
	if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, sitting, true); err == nil {
		t.Error("anonymize-user accepted a student sitting a test")
	}
}

func TestAnonymizeUserLeavesTheLastActiveAdminAlone(t *testing.T) {
	w := newSweepWorld(t)
	var id string
	if err := w.q.QueryRow(w.ctx, `SELECT id::text FROM app.users WHERE role_id = (SELECT id FROM app.roles WHERE builtin_key = 'admin') AND disabled_at IS NULL AND id <> $1`, w.teacher).Scan(&id); err == nil {
		t.Fatalf("the scratch database holds another active Admin %s", id)
	}
	spare := w.user("Quản trị không sở hữu", "admin")
	w.exec(`UPDATE app.tests SET owner_id = $2, created_by = $2 WHERE owner_id = $1`, w.teacher, spare)
	w.exec(`UPDATE app.test_versions SET published_by = $2 WHERE published_by = $1`, w.teacher, spare)
	if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, w.teacher, true); err != nil {
		t.Fatalf("with a second active Admin: %v", err)
	}
	if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, spare, true); err == nil {
		t.Error("anonymize-user disabled the last active Admin")
	}
}

// TestAnAccountThatOwnsOnlyOneKindOfContentIsSkippedLikeAnyOwner fails when the
// owner check leaves out question sets (T-R7.12), word lists or courses
// (T-R10.8a): the sweep would anonymise a teacher whose only content is one, and
// count them nowhere.
func TestAnAccountThatOwnsOnlyOneKindOfContentIsSkippedLikeAnyOwner(t *testing.T) {
	for what, insert := range map[string]string{
		"a question set": `INSERT INTO app.question_sets(owner_id, name, created_by) VALUES ($1, 'Bộ câu hỏi ôn tập', $1)`,
		"a word list":    `INSERT INTO app.word_lists(owner_id, name, created_by) VALUES ($1, 'Từ vựng ôn tập', $1)`,
		"a course":       `INSERT INTO app.courses(owner_id, title, created_by) VALUES ($1, 'Khoá ôn tập', $1)`,
	} {
		t.Run(what, func(t *testing.T) {
			eachWorld(t, func(t *testing.T, w *sweepWorld) {
				w.retention(nil, 13, months(12))
				owner := w.user("Đỗ Thị Thu", "teacher")
				w.exec(insert, owner)
				w.disable(owner, w.cutoff(12).Add(-w.margin))

				dry := w.sweep(maintenance.SweepOptions{})
				if dry.Accounts.Anonymise != 0 || dry.Accounts.SkippedOwners != 1 {
					t.Errorf("the dry run counts %+v, want the owner of %s among the skipped owners", dry.Accounts, what)
				}
				report := w.sweep(maintenance.SweepOptions{Apply: true})
				if report.Accounts.Anonymise != 0 || report.Accounts.SkippedOwners != 1 {
					t.Errorf("accounts step = %+v, want the owner of %s skipped and counted", report.Accounts, what)
				}
				if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, owner, true); err == nil {
					t.Errorf("anonymize-user accepted the owner of %s", what)
				}
				if w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND email NOT LIKE 'anonymous-%'`, owner) != 1 {
					t.Errorf("the owner of %s was anonymised", what)
				}
			})
		})
	}
}

type threadFixture struct {
	student, assistant, pupil, teacher string
	studentThread, assistantThread     string
	kept, channel                      string
	file, post                         string
}

// threads gives the disabled student a direct thread with the teacher, with
// a file the teacher sent, read pointers on both sides and both bells' items;
// the disabled assistant a post in the teacher's class channel and a direct
// thread with an active pupil; and the pupil a thread with the teacher, which
// nobody anonymised takes part in.
func (w *sweepWorld) threads(disabledAt time.Time) threadFixture {
	w.t.Helper()
	f := threadFixture{teacher: w.teacher}
	f.student = w.user("Nguyễn Thị Hằng", "student")
	f.assistant = w.user("Trợ giảng Minh", "assistant")
	f.pupil = w.user("Học viên Phúc", "student")
	w.disable(f.student, disabledAt)
	w.disable(f.assistant, disabledAt)
	class := w.id(`INSERT INTO app.classes(name, teacher_id) VALUES ('Lớp nhắn tin', $1) RETURNING id::text`, w.teacher)
	for _, s := range []string{f.student, f.pupil} {
		w.exec(`INSERT INTO app.class_members(class_id, user_id, joined_via) VALUES ($1, $2, 'admin')`, class, s)
	}
	w.exec(`INSERT INTO app.messaging_ties(staff_id, student_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, w.teacher, f.student)
	w.exec(`INSERT INTO app.messaging_ties(staff_id, student_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, w.teacher, f.pupil)
	w.exec(`INSERT INTO app.messaging_ties(staff_id, student_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, f.assistant, f.pupil)
	direct := func(staff, student string) string {
		return w.id(`INSERT INTO app.conversations(kind, staff_id, student_id, last_message_at) VALUES ('direct', $1, $2, now()) RETURNING id::text`, staff, student)
	}
	message := func(thread, sender, body string, file *string) string {
		return w.id(`INSERT INTO app.messages(conversation_id, sender_id, client_id, body, attachment_id)
			VALUES ($1, $2, gen_random_uuid(), $3, $4) RETURNING id::text`, thread, sender, body, file)
	}
	item := func(user, thread string) {
		w.exec(`INSERT INTO app.notifications(user_id, kind, params, dedupe_key)
			VALUES ($1, 'message.received', '{"senderName": "Ai đó", "count": 1, "excerpt": "Tin nhắn"}', 'msg:' || $2)`, user, thread)
	}
	f.studentThread = direct(w.teacher, f.student)
	f.file = w.id(`INSERT INTO app.message_attachments(uploaded_by, storage_key, mime_type, bytes, original_filename, checksum_sha256)
		VALUES ($1, 'messages/' || gen_random_uuid() || '.pdf', 'application/pdf', 10, 'bai-tap.pdf', decode(repeat('ab', 32), 'hex')) RETURNING id::text`, w.teacher)
	message(f.studentThread, w.teacher, "Em xem bài tập nhé", &f.file)
	last := message(f.studentThread, f.student, "Dạ em cảm ơn cô", nil)
	for _, u := range []string{w.teacher, f.student} {
		w.exec(`INSERT INTO app.conversation_reads(conversation_id, user_id, last_read_message_id) VALUES ($1, $2, $3)`, f.studentThread, u, last)
		item(u, f.studentThread)
	}
	f.assistantThread = direct(f.assistant, f.pupil)
	message(f.assistantThread, f.pupil, "Thầy ơi", nil)
	item(f.pupil, f.assistantThread)
	f.kept = direct(w.teacher, f.pupil)
	message(f.kept, f.pupil, "Em chào cô", nil)
	item(w.teacher, f.kept)
	f.channel = w.id(`INSERT INTO app.conversations(kind, class_id, last_message_at) VALUES ('class', $1, now()) RETURNING id::text`, class)
	f.post = message(f.channel, f.assistant, "Lớp nghỉ thứ Sáu", nil)
	return f
}

func (w *sweepWorld) threadsAreGone(f threadFixture) {
	w.t.Helper()
	gone := []string{f.studentThread, f.assistantThread}
	accounts := []string{f.student, f.assistant}
	for _, c := range []struct {
		what string
		sql  string
		arg  any
	}{
		{"direct threads", `SELECT count(*) FROM app.conversations WHERE id = ANY($1::uuid[])`, gone},
		{"their messages", `SELECT count(*) FROM app.messages WHERE conversation_id = ANY($1::uuid[])`, gone},
		{"their pointers", `SELECT count(*) FROM app.conversation_reads WHERE conversation_id = ANY($1::uuid[])`, gone},
		{"their bell items", `SELECT count(*) FROM app.notifications WHERE dedupe_key IN (SELECT 'msg:' || g FROM unnest($1::text[]) AS g)`, gone},
		{"their file's row", `SELECT count(*) FROM app.message_attachments WHERE id = $1::uuid`, f.file},
		{"the accounts' ties", `SELECT count(*) FROM app.messaging_ties WHERE staff_id = ANY($1::uuid[]) OR student_id = ANY($1::uuid[])`, accounts},
	} {
		if n := w.count(c.sql, c.arg); n != 0 {
			w.t.Errorf("%d rows of %s outlive the anonymisation", n, c.what)
		}
	}
	if n := w.count(`SELECT count(*) FROM app.messages WHERE conversation_id = $1`, f.kept); n != 1 {
		w.t.Errorf("the pupil's thread with the teacher holds %d messages, want 1: nobody anonymised takes part in it", n)
	}
	if n := w.count(`SELECT count(*) FROM app.notifications WHERE dedupe_key = 'msg:' || $1::text`, f.kept); n != 1 {
		w.t.Errorf("the pupil's thread with the teacher has %d bell items, want 1", n)
	}
	if n := w.count(`SELECT count(*) FROM app.messaging_ties WHERE staff_id = $1 AND student_id = $2`, w.teacher, f.pupil); n != 1 {
		w.t.Errorf("the teacher's tie to the pupil: %d rows, want 1", n)
	}
	var sender, name string
	if err := w.q.QueryRow(w.ctx, `SELECT m.sender_id::text, u.full_name FROM app.messages m JOIN app.users u ON u.id = m.sender_id WHERE m.id = $1`, f.post).Scan(&sender, &name); err != nil {
		w.t.Fatalf("the assistant's post in the class channel is gone: %v", err)
	}
	if sender != f.assistant || name != userPlaceholder {
		w.t.Errorf("the channel post is by %s, named %q, want the assistant under the placeholder", sender, name)
	}
}

// TestAnonymisationRemovesTheDirectThreadsAndKeepsTheChannelPosts fails when
// the accounts step leaves an anonymised account's direct threads, their
// messages, pointers, files' rows or bell items, or its ties, or deletes a
// class channel's post or a thread it took no part in (D16, D17, T-R7.12).
func TestAnonymisationRemovesTheDirectThreadsAndKeepsTheChannelPosts(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		f := w.threads(w.cutoff(12).Add(-w.margin))
		report := w.sweep(maintenance.SweepOptions{Apply: true})
		if report.Accounts.Anonymise != 2 {
			t.Fatalf("accounts step = %+v, want the student and the assistant anonymised", report.Accounts)
		}
		w.threadsAreGone(f)
	})
}

// TestAnonymizeUserRemovesTheDirectThreadsInItsTransaction fails when an
// explicit request leaves the account's threads, or a dry run removes them.
func TestAnonymizeUserRemovesTheDirectThreadsInItsTransaction(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		f := w.threads(time.Now().Add(-time.Hour))
		if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, f.student, false); err != nil {
			t.Fatal(err)
		}
		if n := w.count(`SELECT count(*) FROM app.messages WHERE conversation_id = $1`, f.studentThread); n != 2 {
			t.Errorf("a dry run left %d of the thread's 2 messages", n)
		}
		for _, who := range []string{f.student, f.assistant} {
			if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, who, true); err != nil {
				t.Fatal(err)
			}
		}
		w.threadsAreGone(f)
	})
}

type colleagueFixture struct {
	peer, owner, bystander        string
	gone, also, keptByOwner, kept string
	direct                        string
	file, reply                   string
}

// colleagues gives a disabled teacher who owns nothing (peer) a colleague
// thread with the Admin, carrying a file the Admin sent, both read pointers
// and both bells' items, one with an active teacher (bystander), the peer
// low in one pair and high in the other, and a direct thread with a
// student; a disabled
// teacher who owns a class (owner) a colleague thread with the Admin; and the
// Admin a colleague thread with an active teacher (bystander). Each pair is
// written low-first, as T-F2.4's first post writes it.
func (w *sweepWorld) colleagues(disabledAt time.Time) colleagueFixture {
	w.t.Helper()
	var f colleagueFixture
	f.peer = w.user("Cô Ngọc", "teacher")
	f.owner = w.user("Thầy Khang", "teacher")
	f.bystander = w.user("Cô Thảo", "teacher")
	w.disable(f.peer, disabledAt)
	w.disable(f.owner, disabledAt)
	w.id(`INSERT INTO app.classes(name, teacher_id) VALUES ('Lớp của thầy Khang', $1) RETURNING id::text`, f.owner)
	pair := func(a, b string) string {
		return w.id(`INSERT INTO app.conversations(kind, colleague_low_id, colleague_high_id, last_message_at)
			VALUES ('colleague', LEAST($1::uuid, $2::uuid), GREATEST($1::uuid, $2::uuid), now()) RETURNING id::text`, a, b)
	}
	message := func(thread, sender, body string, file *string) string {
		return w.id(`INSERT INTO app.messages(conversation_id, sender_id, client_id, body, attachment_id)
			VALUES ($1, $2, gen_random_uuid(), $3, $4) RETURNING id::text`, thread, sender, body, file)
	}
	item := func(user, thread string) {
		w.exec(`INSERT INTO app.notifications(user_id, kind, params, dedupe_key)
			VALUES ($1, 'message.received', '{"senderName": "Đồng nghiệp", "count": 1, "excerpt": "Tin nhắn"}', 'msg:' || $2)`, user, thread)
	}
	f.gone = pair(w.teacher, f.peer)
	f.file = w.id(`INSERT INTO app.message_attachments(uploaded_by, storage_key, mime_type, bytes, original_filename, checksum_sha256)
		VALUES ($1, 'messages/' || gen_random_uuid() || '.pdf', 'application/pdf', 10, 'lich-day.pdf', decode(repeat('ab', 32), 'hex')) RETURNING id::text`, w.teacher)
	message(f.gone, w.teacher, "Chị gửi lịch dạy tuần sau", &f.file)
	f.reply = message(f.gone, f.peer, "Em nhận rồi ạ", nil)
	for _, u := range []string{w.teacher, f.peer} {
		w.exec(`INSERT INTO app.conversation_reads(conversation_id, user_id, last_read_message_id) VALUES ($1, $2, $3)`, f.gone, u, f.reply)
		item(u, f.gone)
	}
	f.also = pair(f.peer, f.bystander)
	message(f.also, f.bystander, "Mai em dạy thay chị nhé", nil)
	item(f.peer, f.also)
	if w.count(`SELECT count(*) FROM app.conversations WHERE id = ANY($1::uuid[]) AND colleague_low_id = $2`, []string{f.gone, f.also}, f.peer) != 1 {
		w.t.Fatal("the peer is not low in exactly one of its two colleague threads: the fixture no longer covers both columns")
	}
	pupil := w.user("Học viên Quang", "student")
	f.direct = w.id(`INSERT INTO app.conversations(kind, staff_id, student_id, last_message_at) VALUES ('direct', $1, $2, now()) RETURNING id::text`, f.peer, pupil)
	message(f.direct, pupil, "Cô ơi", nil)
	f.keptByOwner = pair(w.teacher, f.owner)
	message(f.keptByOwner, f.owner, "Anh nghỉ phép tháng này", nil)
	item(w.teacher, f.keptByOwner)
	f.kept = pair(w.teacher, f.bystander)
	message(f.kept, f.bystander, "Chị ơi, phòng 3 trống không?", nil)
	item(w.teacher, f.kept)
	return f
}

func (w *sweepWorld) colleagueThreadsAreGone(f colleagueFixture) {
	w.t.Helper()
	gone := []string{f.gone, f.also, f.direct}
	for _, c := range []struct {
		what string
		sql  string
		arg  any
	}{
		{"the peer's threads, colleague and direct", `SELECT count(*) FROM app.conversations WHERE id = ANY($1::uuid[])`, gone},
		{"their messages", `SELECT count(*) FROM app.messages WHERE conversation_id = ANY($1::uuid[])`, gone},
		{"their pointers", `SELECT count(*) FROM app.conversation_reads WHERE conversation_id = ANY($1::uuid[])`, gone},
		{"their bell items", `SELECT count(*) FROM app.notifications WHERE dedupe_key IN (SELECT 'msg:' || g FROM unnest($1::text[]) AS g)`, gone},
		{"the file the Admin sent the peer", `SELECT count(*) FROM app.message_attachments WHERE id = $1::uuid`, f.file},
	} {
		if n := w.count(c.sql, c.arg); n != 0 {
			w.t.Errorf("%d rows of %s outlive the anonymisation", n, c.what)
		}
	}
	for _, c := range []struct {
		what, thread string
	}{
		{"the owner's thread with the Admin (an owner is never anonymised)", f.keptByOwner},
		{"the Admin's thread with an active teacher", f.kept},
	} {
		if n := w.count(`SELECT count(*) FROM app.messages WHERE conversation_id = $1`, c.thread); n != 1 {
			w.t.Errorf("%s holds %d messages, want 1", c.what, n)
		}
		if n := w.count(`SELECT count(*) FROM app.notifications WHERE dedupe_key = 'msg:' || $1::text`, c.thread); n != 1 {
			w.t.Errorf("%s has %d bell items, want 1", c.what, n)
		}
	}
	if n := w.count(`SELECT count(*) FROM app.users WHERE id = $1 AND email NOT LIKE 'anonymous-%'`, f.owner); n != 1 {
		w.t.Error("the disabled teacher who owns a class was anonymised")
	}
}

// TestAnonymisationRemovesAColleagueThreadWithTheDirectOnes fails when the
// accounts step leaves an anonymised teacher's colleague threads (F2), their
// messages, pointers, files' rows or bell items, removes them apart from its
// direct threads, or touches the thread of a teacher it skips for owning
// content or of two colleagues it does not anonymise (D16, D17, T-F2.5). The
// maintenance role's run shows its grants suffice.
func TestAnonymisationRemovesAColleagueThreadWithTheDirectOnes(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		w.retention(nil, 13, months(12))
		f := w.colleagues(w.cutoff(12).Add(-w.margin))
		report := w.sweep(maintenance.SweepOptions{Apply: true})
		if report.Accounts.Anonymise != 1 || report.Accounts.SkippedOwners != 1 {
			t.Fatalf("accounts step = %+v, want the peer anonymised and the owner skipped", report.Accounts)
		}
		w.colleagueThreadsAreGone(f)
	})
}

// TestAnonymizeUserRemovesTheColleagueThreadsInItsTransaction fails when an
// explicit request leaves the teacher's colleague threads, or a dry run, or a
// request refused for an owner, removes any.
func TestAnonymizeUserRemovesTheColleagueThreadsInItsTransaction(t *testing.T) {
	eachWorld(t, func(t *testing.T, w *sweepWorld) {
		f := w.colleagues(time.Now().Add(-time.Hour))
		if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, f.peer, false); err != nil {
			t.Fatal(err)
		}
		if n := w.count(`SELECT count(*) FROM app.messages WHERE conversation_id = ANY($1::uuid[])`, []string{f.gone, f.also}); n != 3 {
			t.Errorf("a dry run left %d of the colleague threads' 3 messages", n)
		}
		if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, f.owner, true); err == nil {
			t.Error("anonymize-user accepted a teacher who owns a class")
		}
		if _, err := maintenance.AnonymizeUser(w.ctx, w.conn, f.peer, true); err != nil {
			t.Fatal(err)
		}
		w.colleagueThreadsAreGone(f)
	})
}
