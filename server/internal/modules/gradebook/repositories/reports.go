package repositories

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/gradebook/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/schedule"
	"quizzivy/internal/shared/visibility"
)

// Every CTE here is MATERIALIZED, so each is computed once whatever the
// planner believes about its size. Left to inline a CTE it sees once, the
// planner put the watch list's aggregates on the inner side of nested loops,
// recomputed per pupil: with fresh or missing statistics (a restore, a bulk
// load before autovacuum's ANALYZE) the statement ran for minutes instead of
// 50 ms (T-R9.11, docs/perf).
//
// The report statements share their first parameters: $1 the classes, $2
// the zone, $3 and $4 the range's days, $5 and $6 the previous period's days
// (NULL without one), $7 now and $8 today. Each takes the first n it uses
// (reportArgs) and numbers its own after those.

// reportScope is the CTEs the report statements share: pupils, the
// classes' current, enabled, student-like members, each with their first
// class by name; pairs, every published assignment targeting one of the
// classes with each member of that class.
func reportScope() string {
	return `
		WITH pupils AS MATERIALIZED (
		  SELECT DISTINCT ON (u.id) u.id, u.full_name, u.last_sign_in_at, c.id AS class_id, c.name AS class_name
		    FROM app.class_members m
		    JOIN app.users u ON u.id = m.user_id
		    JOIN app.classes c ON c.id = m.class_id
		   WHERE m.class_id = ANY($1::uuid[]) AND u.disabled_at IS NULL AND ` + visibility.StudentLike("u") + `
		   ORDER BY u.id, c.name, c.id
		), pairs AS MATERIALIZED (
		  SELECT DISTINCT m.user_id AS student_id, ac.assignment_id
		    FROM app.assignment_classes ac
		    JOIN app.assignments a ON a.id = ac.assignment_id AND a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
		    JOIN app.class_members m ON m.class_id = ac.class_id
		   WHERE ac.class_id = ANY($1::uuid[]) AND m.user_id IN (SELECT id FROM pupils)
		)`
}

// within is col's moment on one of the days from to to, read in zone $2.
func within(col, from, to string) string {
	return fmt.Sprintf(`(%[1]s >= (%[2]s::date)::timestamp AT TIME ZONE $2::text AND %[1]s < (%[3]s::date + 1)::timestamp AT TIME ZONE $2::text)`, col, from, to)
}

// counted is the CTE named name of the counted attempts handed in on the
// days from to to: the best graded per student and assignment, voided ones
// never.
func counted(name, from, to string) string {
	return `, ` + name + ` AS MATERIALIZED (
		  SELECT DISTINCT ON (at.student_id, at.assignment_id)
		         at.student_id, at.assignment_id, at.id, at.test_version_id, at.submitted_at,
		         100 * at.score_earned / nullif(at.score_total, 0) AS percent
		    FROM app.attempts at
		    JOIN pairs p ON p.student_id = at.student_id AND p.assignment_id = at.assignment_id
		   WHERE at.graded_at IS NOT NULL AND at.status <> 'voided' AND ` + within("at.submitted_at", from, to) + `
		   ORDER BY at.student_id, at.assignment_id, at.score_earned / nullif(at.score_total, 0) DESC NULLS LAST, at.submitted_at DESC, at.id
		)`
}

// due is the CTE named name of the pairs whose own close (the student's
// override included) fell on the days from to to and has passed, each with
// whether an attempt was handed in by then.
func due(name, from, to string) string {
	return `, ` + name + ` AS MATERIALIZED (
		  SELECT p.student_id, p.assignment_id,
		         EXISTS (SELECT 1 FROM app.attempts h
		                  WHERE h.assignment_id = p.assignment_id AND h.student_id = p.student_id
		                    AND h.status IN ('submitted', 'timed_out', 'graded')
		                    AND h.submitted_at <= ` + schedule.CloseOf("o") + `) AS handed
		    FROM pairs p
		    JOIN app.assignments a ON a.id = p.assignment_id
		    ` + schedule.OverrideJoin("p.student_id") + `
		   WHERE ` + within(schedule.CloseOf("o"), from, to) + ` AND ` + schedule.CloseOf("o") + ` <= $7::timestamptz
		)`
}

// roster is the attendance marks of pupils on the classes' sessions held on
// the days from to to. The pupils are an array the marks are filtered by,
// not a join: without statistics the planner drove the join from each pupil
// into every session's marks (T-R9.11).
func roster(from, to string) string {
	return `FROM app.attendance_marks am
		  JOIN app.class_sessions s ON s.id = am.session_id
		 WHERE s.class_id = ANY($1::uuid[]) AND s.cancelled_at IS NULL AND am.student_id = ANY (ARRAY(SELECT id FROM pupils))
		   AND ` + within("s.starts_at", from, to)
}

// reportArgs is the first n shared parameters, then more, behind
// db.CustomPlan: a generic plan of these statements, which cannot see how
// many classes $1 holds, ran several times slower at volume (T-R9.11).
func reportArgs(q domain.ReportQuery, n int, more ...any) []any {
	var prevFrom, prevTo *time.Time
	if q.Previous != nil {
		prevFrom, prevTo = &q.Previous.From, &q.Previous.To
	}
	shared := []any{q.ClassIDs, q.Zone, q.Range.From, q.Range.To, prevFrom, prevTo, q.Now, q.Today}
	return append(append([]any{db.CustomPlan}, shared[:n]...), more...)
}

// Figures reads the four KPIs and what their deltas compare with.
func (p *Postgres) Figures(ctx context.Context, q domain.ReportQuery) (domain.Figures, error) {
	var f domain.Figures
	err := p.QueryRow(ctx, reportScope()+counted("cur", "$3", "$4")+counted("prev", "$5", "$6")+due("due_cur", "$3", "$4")+due("due_prev", "$5", "$6")+`
		SELECT (SELECT round(avg(percent), 1)::float8 FROM cur),
		       (SELECT round(avg(percent), 1)::float8 FROM prev),
		       (SELECT round(100.0 * count(*) FILTER (WHERE handed) / nullif(count(*), 0), 1)::float8 FROM due_cur),
		       (SELECT round(100.0 * count(*) FILTER (WHERE handed) / nullif(count(*), 0), 1)::float8 FROM due_prev),
		       (SELECT count(*)::int FROM pupils x WHERE EXISTS (SELECT 1 FROM app.user_activity_days d
		                 WHERE d.user_id = x.id AND d.day BETWEEN $8::date - 6 AND $8::date)),
		       (SELECT count(*)::int FROM pupils x WHERE EXISTS (SELECT 1 FROM app.user_activity_days d
		                 WHERE d.user_id = x.id AND d.day BETWEEN $8::date - 13 AND $8::date - 7)),
		       (SELECT count(*)::int FROM pupils),
		       (SELECT round(100.0 * count(*) FILTER (WHERE am.status IN ('present', 'late')) / nullif(count(*), 0), 1)::float8 `+roster("$3", "$4")+`),
		       (SELECT round(100.0 * count(*) FILTER (WHERE am.status IN ('present', 'late')) / nullif(count(*), 0), 1)::float8 `+roster("$5", "$6")+`),
		       (SELECT count(DISTINCT am.session_id)::int `+roster("$3", "$4")+`)`,
		reportArgs(q, 8)...).Scan(&f.Average, &f.PreviousAverage, &f.Completion, &f.PreviousCompletion,
		&f.Active, &f.ActiveBefore, &f.Total, &f.Attendance, &f.PreviousAttendance, &f.Sessions)
	if err != nil {
		return f, fmt.Errorf("gradebook: report figures: %w", err)
	}
	return f, nil
}

// Weekly reads the mean percentage of each week's counted attempts, a week
// by its Monday in $2, for the Mondays $5.
func (p *Postgres) Weekly(ctx context.Context, q domain.ReportQuery) ([]domain.Week, error) {
	weeks := q.Range.Weeks()
	rows, err := p.Query(ctx, reportScope()+counted("cur", "$3", "$4")+`
		SELECT w.monday, (SELECT round(avg(c.percent), 1)::float8 FROM cur c
		                   WHERE date_trunc('week', c.submitted_at AT TIME ZONE $2::text)::date = w.monday)
		  FROM unnest($5::date[]) AS w(monday)
		 ORDER BY w.monday`,
		reportArgs(q, 4, weeks)...)
	if err != nil {
		return nil, fmt.Errorf("gradebook: report weeks: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Week, 0, len(weeks))
	for rows.Next() {
		var w domain.Week
		if err := rows.Scan(&w.Monday, &w.Average); err != nil {
			return nil, fmt.Errorf("gradebook: report weeks: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Skills reads, per skill frozen on the counted attempts' questions, earned
// over possible and how many answers there were; a skill without answers is
// left out.
func (p *Postgres) Skills(ctx context.Context, q domain.ReportQuery) ([]domain.ReportSkill, error) {
	rows, err := p.Query(ctx, reportScope()+counted("cur", "$3", "$4")+`
		SELECT x.skill, round(100 * x.earned / x.possible, 1)::float8, x.answers
		  FROM (
		    SELECT tq.skill, sum(coalesce(ans.final_score, 0)) AS earned, sum(tq.points) AS possible,
		           count(ans.question_id)::int AS answers
		      FROM cur c
		      JOIN app.test_version_sections ts ON ts.test_version_id = c.test_version_id
		      JOIN app.test_version_questions tq ON tq.test_version_section_id = ts.id
		      LEFT JOIN app.attempt_answers ans ON ans.attempt_id = c.id AND ans.question_id = tq.id
		     WHERE tq.skill IS NOT NULL AND tq.points > 0
		     GROUP BY tq.skill
		  ) x
		 WHERE x.answers > 0
		 ORDER BY x.skill`,
		reportArgs(q, 4)...)
	if err != nil {
		return nil, fmt.Errorf("gradebook: report skills: %w", err)
	}
	defer rows.Close()
	out := []domain.ReportSkill{}
	for rows.Next() {
		var s domain.ReportSkill
		if err := rows.Scan(&s.Skill, &s.Percent, &s.Answers); err != nil {
			return nil, fmt.Errorf("gradebook: report skills: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// WatchList reads each pupil's most urgent reason, most urgent first, then
// by value and name, capped. dropped aggregates each period per student
// before it joins them: joined first, the previous period's aggregate was
// rescanned once per counted attempt.
func (p *Postgres) WatchList(ctx context.Context, q domain.ReportQuery) ([]domain.Watch, error) {
	rows, err := p.Query(ctx, reportScope()+counted("cur", "$3", "$4")+counted("prev", "$5", "$6")+due("due_cur", "$3", "$4")+`
		, dropped AS MATERIALIZED (
		  SELECT c.student_id, pv.percent - c.percent AS points
		    FROM (SELECT student_id, avg(percent) AS percent, count(*) AS n FROM cur GROUP BY student_id) c
		    JOIN (SELECT student_id, avg(percent) AS percent, count(*) AS n FROM prev GROUP BY student_id) pv ON pv.student_id = c.student_id
		   WHERE c.n >= $8 AND pv.n >= $8 AND pv.percent - c.percent >= $9
		), flagged AS MATERIALIZED (
		  SELECT at.student_id, count(*) AS n
		    FROM app.attempts at
		    JOIN pairs p ON p.student_id = at.student_id AND p.assignment_id = at.assignment_id
		   WHERE at.flagged AND at.status <> 'voided' AND `+within("at.submitted_at", "$3", "$4")+`
		   GROUP BY at.student_id HAVING count(*) >= $10
		), missed AS MATERIALIZED (
		  SELECT student_id, count(*) AS n FROM due_cur WHERE NOT handed GROUP BY student_id HAVING count(*) >= $11
		), reasons AS (
		  SELECT x.id, x.full_name, x.class_id, x.class_name,
		         CASE WHEN d.student_id IS NOT NULL THEN 1 WHEN f.student_id IS NOT NULL THEN 2
		              WHEN m.student_id IS NOT NULL THEN 3 WHEN x.last_sign_in_at IS NULL THEN 4 END AS urgency,
		         CASE WHEN d.student_id IS NOT NULL THEN round(d.points, 1) WHEN f.student_id IS NOT NULL THEN f.n
		              WHEN m.student_id IS NOT NULL THEN m.n ELSE 0 END::float8 AS value
		    FROM pupils x
		    LEFT JOIN dropped d ON d.student_id = x.id
		    LEFT JOIN flagged f ON f.student_id = x.id
		    LEFT JOIN missed m ON m.student_id = x.id
		)
		SELECT r.id::text, r.full_name, r.class_id::text, r.class_name, r.urgency, r.value
		  FROM reasons r
		 WHERE r.urgency IS NOT NULL
		 ORDER BY r.urgency, r.value DESC, r.full_name, r.id
		 LIMIT $12`,
		reportArgs(q, 7, domain.WatchMinAttempts, domain.WatchDropPoints, domain.WatchMinFlagged, domain.WatchMinMissed, domain.WatchCap)...)
	if err != nil {
		return nil, fmt.Errorf("gradebook: watch list: %w", err)
	}
	defer rows.Close()
	reasons := [...]domain.WatchReason{1: domain.WatchAverageDropped, 2: domain.WatchFlaggedAttempts, 3: domain.WatchMissedAssignments, 4: domain.WatchNeverSignedIn}
	out := []domain.Watch{}
	for rows.Next() {
		var w domain.Watch
		var urgency int
		if err := rows.Scan(&w.StudentID, &w.FullName, &w.Class.ID, &w.Class.Name, &urgency, &w.Value); err != nil {
			return nil, fmt.Errorf("gradebook: watch list: %w", err)
		}
		w.Reason = reasons[urgency]
		out = append(out, w)
	}
	return out, rows.Err()
}
