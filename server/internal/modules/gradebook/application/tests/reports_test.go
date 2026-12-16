//go:build integration

package tests

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"quizzivy/internal/modules/gradebook/application/query"
	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/shared/access"
)

// reporting is a world with Lớp R and Lớp S, both Cô A's, for a report on
// Thursday 20 September 2091 (ISO week 38). The four-week range is 27
// August to 20 September; the previous period 30 July to 26 August.
type reporting struct {
	*world
	classR, classS         string
	ha, khoa, lan, minh    string
	nam, off               string
	p1, p2, c1, c2, c3, c4 string
	haC1, khoaC1           string
	reading, writing       string
}

const reportDay = "2091-09-20"

func newReporting(t *testing.T) *reporting {
	t.Helper()
	r := &reporting{world: newWorld(t, true)}
	r.ha, r.khoa, r.lan, r.minh = r.user(t, "student", "Hà"), r.user(t, "student", "Khoa"), r.user(t, "student", "Lan"), r.user(t, "student", "Minh")
	r.nam, r.off = r.user(t, "student", "Nam"), r.user(t, "student", "Ẩn")
	r.id(t, `UPDATE app.users SET disabled_at = now() WHERE id = $1 RETURNING id::text`, r.off)
	r.id(t, `WITH signed AS (UPDATE app.users SET last_sign_in_at = now() WHERE id = ANY($1::uuid[]) RETURNING id) SELECT count(*)::text FROM signed`, []string{r.ha, r.khoa, r.lan, r.nam})
	r.classR = r.class(t, "Lớp R", r.a, r.ha, r.khoa, r.lan, r.minh, r.off, r.tuan)
	r.classS = r.class(t, "Lớp S", r.a, r.nam)

	r.p1 = r.assignment(t, r.a, r.classR, "2091-08-05T10:00:00Z", "test", 10, true)
	r.p2 = r.assignment(t, r.a, r.classR, "2091-08-15T10:00:00Z", "test", 10, true)
	r.c1 = r.assignment(t, r.a, r.classR, "2091-09-01T10:00:00Z", "test", 10, true)
	r.c2 = r.assignment(t, r.a, r.classR, "2091-09-08T10:00:00Z", "test", 10, true)
	r.c3 = r.assignment(t, r.a, r.classR, "2091-09-15T10:00:00Z", "test", 10, true)
	r.c4 = r.assignment(t, r.a, r.classR, "2091-09-25T10:00:00Z", "test", 10, true)
	sc := r.assignment(t, r.a, r.classS, "2091-09-05T10:00:00Z", "test", 10, true)

	r.handIn(t, r.p1, r.ha, "2091-08-04T03:00:00Z", 9, false)
	r.handIn(t, r.p2, r.ha, "2091-08-14T03:00:00Z", 9, false)
	r.haC1 = r.handIn(t, r.c1, r.ha, "2091-08-31T03:00:00Z", 6, true)
	r.handIn(t, r.c2, r.ha, "2091-09-07T03:00:00Z", 6, true)
	r.handIn(t, r.p1, r.khoa, "2091-08-04T03:00:00Z", 10, false)
	r.khoaC1 = r.handIn(t, r.c1, r.khoa, "2091-08-31T03:00:00Z", 8, true)
	r.handIn(t, r.c2, r.khoa, "2091-09-07T03:00:00Z", 7, true)
	r.handIn(t, r.c1, r.minh, "2091-08-30T03:00:00Z", 7, false)
	// 17:30 UTC on 9 September is 00:30 on the 10th in Asia/Ho_Chi_Minh: week 37.
	r.handIn(t, r.c3, r.minh, "2091-09-09T17:30:00Z", 10, false)
	r.handIn(t, r.c1, r.off, "2091-08-31T03:00:00Z", 0, true)
	r.handIn(t, r.c1, r.off, "2091-08-31T04:00:00Z", 0, true)
	r.handIn(t, sc, r.nam, "2091-09-04T03:00:00Z", 5, false)

	for user, day := range map[string]string{r.ha: "2091-09-19", r.khoa: "2091-09-14", r.lan: "2091-09-10", r.off: "2091-09-19"} {
		r.id(t, `INSERT INTO app.user_activity_days (user_id, day) VALUES ($1, $2::date) RETURNING user_id::text`, user, day)
	}
	r.session(t, r.classR, "2091-09-02T01:00:00Z", false, map[string]string{r.ha: "present", r.khoa: "late", r.lan: "absent", r.off: "present"})
	r.session(t, r.classR, "2091-09-03T01:00:00Z", true, map[string]string{r.lan: "absent"})
	r.session(t, r.classR, "2091-08-10T01:00:00Z", false, map[string]string{r.ha: "present", r.khoa: "absent"})

	section := r.id(t, `INSERT INTO app.test_version_sections (test_version_id, ordinal, title) VALUES ($1, 0, 'Phần 1') RETURNING id::text`, r.version)
	r.reading = r.id(t, `INSERT INTO app.test_version_questions (test_version_section_id, ordinal, type, prompt, points, skill) VALUES ($1, 0, 'short_answer', 'Đọc', 6, 'reading') RETURNING id::text`, section)
	r.writing = r.id(t, `INSERT INTO app.test_version_questions (test_version_section_id, ordinal, type, prompt, points, skill) VALUES ($1, 1, 'short_answer', 'Viết', 4, 'writing') RETURNING id::text`, section)
	r.answer(t, r.haC1, r.reading, 4)
	r.answer(t, r.haC1, r.writing, 2)
	r.answer(t, r.khoaC1, r.reading, 6)
	return r
}

func (r *reporting) handIn(t *testing.T, assignment, student, at string, earned float64, flagged bool) string {
	t.Helper()
	return r.id(t, `INSERT INTO app.attempts (assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
		        started_at, deadline_at, submitted_at, graded_at, score_earned, score_total, flagged)
		VALUES ($1, $2, $3, (SELECT count(*) + 1 FROM app.attempts WHERE assignment_id = $1 AND student_id = $3)::smallint, 'graded', gen_random_uuid(), 1, sha256('b'::bytea),
		        $4::timestamptz - interval '30 minutes', $4::timestamptz + interval '1 hour', $4::timestamptz, $4::timestamptz, $5::numeric, 10, $6)
		RETURNING id::text`, assignment, r.version, student, at, earned, flagged)
}

func (r *reporting) answer(t *testing.T, attempt, question string, score float64) {
	t.Helper()
	r.id(t, `INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual, auto_score) VALUES ($1, $2, '{"text":"x"}', false, $3) RETURNING attempt_id::text`, attempt, question, score)
}

func (r *reporting) session(t *testing.T, class, at string, cancelled bool, marks map[string]string) {
	t.Helper()
	s := r.id(t, `INSERT INTO app.class_sessions (class_id, starts_at, duration_minutes, created_by, cancelled_at)
		VALUES ($1, $2::timestamptz, 90, $3, CASE WHEN $4 THEN now() END) RETURNING id::text`, class, at, r.a, cancelled)
	for student, status := range marks {
		r.id(t, `INSERT INTO app.attendance_marks (session_id, student_id, status, marked_by, marked_at) VALUES ($1, $2, $3, $4, now()) RETURNING student_id::text`, s, student, status, r.a)
	}
}

func (w *world) report(t *testing.T, today string, q domain.ReportRequest) (domain.Report, error) {
	t.Helper()
	return w.app(today).Queries.Reports.Handle(context.Background(), query.Reports{ReportRequest: q})
}

func (w *world) mustReport(t *testing.T, today string, q domain.ReportRequest) domain.Report {
	t.Helper()
	r, err := w.report(t, today, q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func teacherScope(id string) access.Scope { return access.Scope{UserID: id} }

func f(v *float64) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%.1f", *v)
}

func date(s string) time.Time {
	d, _ := time.Parse(time.DateOnly, s)
	return d
}

func TestEachKPIAndItsDeltaOverOneClass(t *testing.T) {
	r := newReporting(t)
	before := r.tracer.n.Load()
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: r.classR, Range: domain.Range4w})
	if n := r.tracer.n.Load() - before; n > 6 {
		t.Errorf("%d statements, want at most six", n)
	}
	if !got.Range.From.Equal(date("2091-08-27")) || !got.Range.To.Equal(date(reportDay)) || got.Previous == nil ||
		!got.Previous.From.Equal(date("2091-07-30")) || !got.Previous.To.Equal(date("2091-08-26")) {
		t.Errorf("range %+v, previous %+v", got.Range, got.Previous)
	}
	// Counted: Hà 60, 60; Khoa 80, 70; Minh 70, 100; the disabled Ẩn not at all.
	if f(got.AverageScore.Value) != "73.3" || f(got.AverageScore.Delta) != "-20.0" {
		t.Errorf("average %s, delta %s, want 73.3 and -20.0 (previous 93.3)", f(got.AverageScore.Value), f(got.AverageScore.Delta))
	}
	// Due: c1, c2, c3 for four students, six handed in by their close; c4 is still open.
	if f(got.CompletionRate.Value) != "50.0" || f(got.CompletionRate.Delta) != "12.5" {
		t.Errorf("completion %s, delta %s, want 50.0 and 12.5 (previous 3 of 8)", f(got.CompletionRate.Value), f(got.CompletionRate.Delta))
	}
	if got.Active != 2 || got.Total != 4 || got.ActiveDelta == nil || *got.ActiveDelta != 1 {
		t.Errorf("active %d of %d, delta %v, want 2 of 4, +1", got.Active, got.Total, got.ActiveDelta)
	}
	if a := got.Attendance; a == nil || a.Rate != 66.7 || a.Sessions != 1 || f(a.Delta) != "16.7" {
		t.Errorf("attendance %+v, want 66.7 over one session (the cancelled one and the disabled student left out), delta 16.7", a)
	}
}

func TestTheWeeklyAverageBucketsByTheTeachersWeek(t *testing.T) {
	r := newReporting(t)
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: r.classR, Range: domain.Range4w})
	want := []string{"2091-08-27 70.0", "2091-09-03 65.0", "2091-09-10 100.0", "2091-09-17 nil"}
	if len(got.Weekly) != len(want) {
		t.Fatalf("weeks %+v, want four", got.Weekly)
	}
	for i, w := range got.Weekly {
		if s := w.Monday.Format(time.DateOnly) + " " + f(w.Average); s != want[i] {
			t.Errorf("week %d: %s, want %s", i, s, want[i])
		}
	}
}

func TestSkillsAreEarnedOverPossibleWithTheirAnswers(t *testing.T) {
	r := newReporting(t)
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: r.classR, Range: domain.Range4w})
	// Six counted attempts: reading 10 of 36 over two answers, writing 2 of 24 over one.
	if len(got.Skills) != 2 || got.Skills[0] != (domain.ReportSkill{Skill: "reading", Percent: 27.8, Answers: 2}) ||
		got.Skills[1] != (domain.ReportSkill{Skill: "writing", Percent: 8.3, Answers: 1}) {
		t.Errorf("skills %+v", got.Skills)
	}
}

func TestTheWatchListGivesEachStudentTheirMostUrgentReason(t *testing.T) {
	r := newReporting(t)
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: r.classR, Range: domain.Range4w})
	want := []string{
		r.ha + " average_dropped 30", // also two flagged attempts: listed once, under the first reason
		r.khoa + " flagged_attempts 2",
		r.lan + " missed_assignments 3",
		r.minh + " never_signed_in 0",
	}
	if len(got.WatchList) != len(want) {
		t.Fatalf("watch list %+v, want %d rows", got.WatchList, len(want))
	}
	for i, w := range got.WatchList {
		if s := fmt.Sprintf("%s %s %g", w.StudentID, w.Reason, w.Value); s != want[i] || w.Class.ID != r.classR {
			t.Errorf("row %d: %s in %s, want %s", i, s, w.Class.Name, want[i])
		}
	}
}

func TestTheWatchListIsCappedAtTen(t *testing.T) {
	r := newReporting(t)
	crowd := make([]string, 12)
	for i := range crowd {
		crowd[i] = r.user(t, "student", fmt.Sprintf("Học viên %02d", i))
	}
	class := r.class(t, "Lớp đông", r.a, crowd...)
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: class, Range: domain.Range4w})
	if len(got.WatchList) != domain.WatchCap || got.WatchList[0].FullName != "Học viên 00" || got.WatchList[9].FullName != "Học viên 09" {
		t.Errorf("watch list of %d from %q, want ten by name", len(got.WatchList), got.WatchList[0].FullName)
	}
}

func TestTheTermRangeComparesWithThePreviousTerm(t *testing.T) {
	r := newReporting(t)
	got := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), ClassID: r.classR, Range: domain.RangeTerm})
	if !got.Range.From.Equal(date("2091-06-01")) || !got.Range.To.Equal(date(reportDay)) || got.Previous == nil ||
		!got.Previous.From.Equal(date("2091-01-01")) || !got.Previous.To.Equal(date("2091-05-31")) {
		t.Errorf("term range %+v, previous %+v, want HK2 to today and HK1", got.Range, got.Previous)
	}
	// 1 June 2091 is a Friday: its week starts on 28 May; 20 September is in week 38.
	if len(got.Weekly) != 17 || !got.Weekly[0].Monday.Equal(date("2091-05-28")) {
		t.Errorf("%d weeks from %v, want 17 from 28 May", len(got.Weekly), got.Weekly[0].Monday)
	}
	if got.AverageScore.Delta != nil {
		t.Errorf("average delta %s, want none: HK1 holds no counted attempt of Lớp R", f(got.AverageScore.Delta))
	}
}

func TestTheTermRangeWithoutATermAnswersNoCurrentTerm(t *testing.T) {
	w := newWorld(t, false)
	if _, err := w.report(t, reportDay, domain.ReportRequest{Scope: teacherScope(w.a), Range: domain.RangeTerm}); !errors.Is(err, domain.ErrNoCurrentTerm) {
		t.Errorf("term with no term: %v, want ErrNoCurrentTerm", err)
	}
	if _, err := w.report(t, reportDay, domain.ReportRequest{Scope: teacherScope(w.a), Range: domain.Range8w}); err != nil {
		t.Errorf("eight weeks with no term: %v", err)
	}
}

func TestAnotherTeachersClassIsNeverInTheReport(t *testing.T) {
	r := newReporting(t)
	if _, err := r.report(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.b), ClassID: r.classR, Range: domain.Range4w}); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Cô B asking for Lớp R: %v, want ErrNotFound", err)
	}
	b := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.b), Range: domain.Range4w})
	if b.Total != 1 {
		t.Errorf("Cô B's classes hold %d students, want 1 (An, in Lớp B)", b.Total)
	}
	for _, w := range b.WatchList {
		if w.Class.ID != r.classB {
			t.Errorf("Cô B's watch list holds %s of %s", w.FullName, w.Class.Name)
		}
	}
	all := r.mustReport(t, reportDay, domain.ReportRequest{Scope: teacherScope(r.a), Range: domain.Range4w})
	// Lớp A: An, Bình; Lớp R: four; Lớp S: Nam. The archived class is not a tab.
	if all.Total != 7 {
		t.Errorf("all of Cô A's classes hold %d students, want 7", all.Total)
	}
}
