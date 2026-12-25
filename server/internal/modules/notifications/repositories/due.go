package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"quizzivy/internal/shared/answered"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/platform/email"
	"quizzivy/internal/shared/schedule"
	"quizzivy/internal/shared/visibility"
)

const (
	dueOpened  = "opened"
	dueSoon    = "due_soon"
	dueReady   = "ready"
	dueClosing = "closing"
)

const handedIn = `(at.status IN ('submitted','timed_out','graded')
	               OR (at.status = 'in_progress' AND at.deadline_at <= $2::timestamptz))`

// studentItems is the CTE mine and the reads of a student's items over it, up
// to $2 and after $3: the assignments that opened, the reminders of a close and
// the results an after-close release showed. student is the SQL expression of
// the student's id, from the FROM clause that yields them with their
// assignments aliased a, and where what narrows it. Due reads it for one
// student and the scheduler for every one, so that both write the same items.
func studentItems(student, from, where string) string {
	return `mine AS (
  SELECT a.id AS assignment_id, ` + student + ` AS student_id, t.title,
         greatest(a.opens_at, a.published_at) AS available_at,
         ` + schedule.CloseOf("o") + ` AS closes_at,
         a.max_attempts + coalesce(o.extra_attempts, 0) AS allowed,
         a.review_release, a.review_show_score,
         EXISTS (SELECT 1 FROM app.attempts at
                  WHERE at.assignment_id = a.id AND at.student_id = ` + student + `
                    AND ` + handedIn + `) AS handed_in,
         (SELECT count(*) FROM app.attempts at
           WHERE at.assignment_id = a.id AND at.student_id = ` + student + `
             AND at.status <> 'voided') AS spent
    FROM ` + from + `
    JOIN app.tests t ON t.id = a.test_id
    ` + schedule.OverrideJoin(student) + `
   WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
     AND ` + schedule.CloseOf("o") + ` > $3::timestamptz` + where + `
)
SELECT '` + dueOpened + `', m.student_id::text, m.assignment_id::text, NULL::text, m.title, m.closes_at, NULL::text, 0
  FROM mine m
 WHERE m.available_at > $3::timestamptz AND m.available_at <= $2::timestamptz
   AND $2::timestamptz < m.closes_at
UNION ALL
SELECT '` + dueSoon + `', m.student_id::text, m.assignment_id::text, NULL::text, m.title, m.closes_at, lead.label, 0
  FROM mine m
 CROSS JOIN (VALUES ('` + string(domain.LeadDay) + `', interval '24 hours'),
                    ('` + string(domain.LeadHour) + `', interval '1 hour')) AS lead(label, before)
 WHERE NOT m.handed_in AND m.spent < m.allowed
   AND (lead.label = '` + string(domain.LeadHour) + `' OR m.closes_at - interval '1 hour' > $2::timestamptz)
   AND m.closes_at - lead.before > $3::timestamptz AND m.closes_at - lead.before <= $2::timestamptz
   AND m.closes_at - lead.before > m.available_at
   AND $2::timestamptz < m.closes_at
UNION ALL
SELECT '` + dueReady + `', m.student_id::text, m.assignment_id::text, at.id::text, m.title, m.closes_at, NULL::text, 0
  FROM mine m
  JOIN app.attempts at ON at.assignment_id = m.assignment_id AND at.student_id = m.student_id
 WHERE m.review_release = 'after_close' AND m.review_show_score
   AND m.closes_at > $3::timestamptz AND m.closes_at <= $2::timestamptz
   AND at.status IN ('submitted','timed_out','graded')
   AND NOT EXISTS (SELECT 1 FROM app.attempt_answers ans
                    WHERE ans.attempt_id = at.id AND ` + answered.AwaitsGrade("ans") + `)
`
}

var dueQuery = `
WITH me AS (
  SELECT u.id
    FROM app.users u
   WHERE u.id = $1::uuid AND u.disabled_at IS NULL
     AND u.role_id IN (SELECT r.id FROM app.student_like_roles r)
), ` + studentItems("me.id", `me
    JOIN (SELECT ast.assignment_id FROM app.assignment_students ast WHERE ast.user_id = $1::uuid
           UNION
          SELECT ac.assignment_id FROM app.class_members m
            JOIN app.assignment_classes ac ON ac.class_id = m.class_id
           WHERE m.user_id = $1::uuid) targeted ON true
    JOIN app.assignments a ON a.id = targeted.assignment_id`, "") + `
UNION ALL
SELECT '` + dueClosing + `', $1::uuid::text, a.id::text, NULL::text, t.title, ` + schedule.CloseOf("") + `, NULL::text, waiting.n::int
  FROM app.assignments a
  JOIN app.tests t ON t.id = a.test_id
  CROSS JOIN LATERAL (
       SELECT count(*) AS n
         FROM ` + visibility.Roster("a.id") + ` r
         JOIN app.users s ON s.id = r.user_id AND s.disabled_at IS NULL
                         AND s.role_id IN (SELECT k.id FROM app.student_like_roles k)
         LEFT JOIN app.assignment_student_overrides o ON o.assignment_id = a.id AND o.student_id = s.id
        WHERE ` + visibility.Papers(4, 1, "a.id", "s.id") + `
          AND ` + schedule.CloseOf("o") + ` = ` + schedule.CloseOf("") + `
          AND NOT EXISTS (SELECT 1 FROM app.attempts at
                           WHERE at.assignment_id = a.id AND at.student_id = s.id
                             AND ` + handedIn + `)) waiting
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL AND a.id IN ` + visibility.AssignmentIDs(1) + `
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' > $3::timestamptz
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' <= $2::timestamptz
   AND $2::timestamptz < ` + schedule.CloseOf("") + `
   AND waiting.n > 0`

// everyonesItems is studentItems over every enabled student at once, for the
// assignments with a moment in the window.
var everyonesItems = `
WITH ` + studentItems("s.id", `app.assignments a
   CROSS JOIN LATERAL `+visibility.Roster("a.id")+` AS r
    JOIN app.users s ON s.id = r.user_id AND s.disabled_at IS NULL AND `+visibility.StudentLike("s"), `
     AND (`+schedule.CloseOf("")+` > $3::timestamptz
          OR EXISTS (SELECT 1 FROM app.assignment_student_overrides x
                      WHERE x.assignment_id = a.id AND x.closes_at > $3::timestamptz))
     AND (greatest(a.opens_at, a.published_at) > $3::timestamptz AND greatest(a.opens_at, a.published_at) <= $1::timestamptz
          OR `+schedule.CloseOf("o")+` - interval '24 hours' <= $1::timestamptz)`)

type dueRow struct {
	what         string
	userID       string
	assignmentID string
	attemptID    *string
	title        string
	closesAt     time.Time
	lead         *string
	notSubmitted int
}

// Due reads, for userID as a student, the assignments that opened, the closes
// a day and an hour away (the day's reminder only while the hour's is not yet
// due, so a first read inside the last hour yields the hour's alone), the
// results an after-close release has made ready, and the tests that closed
// without their paper, from the morning after (missedQuery); and, for userID as a teacher, the assignments that close within the
// hour with a student they reach still to hand in. Every moment lies in
// (now - DueLookback, now]. A student's close is the one their override and an
// early close make it (schedule.CloseOf), and a teacher is counted only the
// students visibility.Papers lets them see, whose own close is the
// assignment's. A student who has handed an attempt in, or has none left, is
// not reminded, and neither is one whose window opened at that very moment: its
// opening names the same close.
func (p *Postgres) Due(ctx context.Context, userID string, now time.Time) ([]domain.Notice, error) {
	rows, err := db.QueryMany(ctx, p, dueQuery, []any{userID, now, now.Add(-domain.DueLookback), false}, scanDueRow)
	if err != nil {
		return nil, fmt.Errorf("notifications: read due items: %w", err)
	}
	unmet, err := missed(ctx, p, ownMissed, now.Add(-domain.DueLookback), now, userID)
	if err != nil {
		return nil, err
	}
	return noticesOf(rows, unmet), nil
}

func noticesOf(rows []dueRow, unmet []missedRow) []domain.Notice {
	notices := make([]domain.Notice, 0, len(rows)+len(unmet))
	for _, row := range rows {
		notices = append(notices, row.notice())
	}
	for _, row := range unmet {
		notices = append(notices, row.notice())
	}
	return notices
}

// DueItems reads what Due reads, for every enabled account at once and from
// domain.ScheduleLookback before now. A teacher is counted the students Closing
// counts, and one who already holds the warning is not counted again.
func (r *scheduledRun) DueItems(ctx context.Context, now time.Time) ([]domain.Notice, error) {
	since := now.Add(-domain.ScheduleLookback)
	rows, err := db.QueryMany(ctx, r.tx, everyonesItems, []any{now, now, since}, scanDueRow)
	if err != nil {
		return nil, fmt.Errorf("notifications: read everyone's due items: %w", err)
	}
	warnings, err := r.closings(ctx, now, since)
	if err != nil {
		return nil, err
	}
	unmet, err := missed(ctx, r.tx, everyonesMissed, since, now)
	if err != nil {
		return nil, err
	}
	return noticesOf(append(rows, warnings...), unmet), nil
}

// closings reads the warnings of an assignment that closes within the hour,
// one for each of its teachers who does not hold it.
func (r *scheduledRun) closings(ctx context.Context, now, since time.Time) ([]dueRow, error) {
	teachers, err := db.QueryMany(ctx, r.tx, closingTeachers, []any{now, since}, func(rows pgx.Rows) (dueRow, error) {
		row := dueRow{what: dueClosing}
		err := rows.Scan(&row.assignmentID, &row.userID, &row.closesAt)
		return row, err
	})
	if err != nil {
		return nil, fmt.Errorf("notifications: read closing assignments: %w", err)
	}
	out := teachers[:0]
	for _, row := range teachers {
		var held bool
		if err := r.tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.notifications WHERE user_id = $1::uuid AND dedupe_key = $2)`,
			row.userID, domain.ClosingKey(row.assignmentID, row.closesAt)).Scan(&held); err != nil {
			return nil, fmt.Errorf("notifications: a closing warning already written: %w", err)
		}
		if held {
			continue
		}
		warning, waiting, err := r.mail.Closing(ctx, row.userID, email.AssignmentClosingParams{AssignmentID: row.assignmentID}, now)
		if err != nil {
			return nil, err
		}
		if waiting {
			row.title, row.notSubmitted = warning.Title, warning.NotSubmitted
			out = append(out, row)
		}
	}
	return out, nil
}

// closingTeachers is each assignment whose own close is within the hour after
// $1, its warning falling due after $2, with each teacher it concerns: who
// created it, and who teaches a class it is given to.
var closingTeachers = `
SELECT a.id::text, k.teacher_id::text, ` + schedule.CloseOf("") + `
  FROM app.assignments a
 CROSS JOIN LATERAL (SELECT a.created_by AS teacher_id
                      UNION
                     SELECT c.teacher_id FROM app.assignment_classes ac
                       JOIN app.classes c ON c.id = ac.class_id
                      WHERE ac.assignment_id = a.id) AS k
  JOIN app.users u ON u.id = k.teacher_id AND u.disabled_at IS NULL
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' > $2::timestamptz
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' <= $1::timestamptz
   AND $1::timestamptz < ` + schedule.CloseOf("") + `
 ORDER BY 1, 2`

func scanDueRow(rows pgx.Rows) (dueRow, error) {
	var r dueRow
	err := rows.Scan(&r.what, &r.userID, &r.assignmentID, &r.attemptID, &r.title, &r.closesAt, &r.lead, &r.notSubmitted)
	return r, err
}

func (r dueRow) notice() domain.Notice {
	n := domain.Notice{UserID: r.userID, Merge: domain.Replace}
	assignment := &domain.Target{Route: domain.RouteAssignment, AssignmentID: r.assignmentID}
	student := &domain.Target{Route: domain.RouteStudentAssignment, AssignmentID: r.assignmentID}
	switch r.what {
	case dueOpened:
		n.Kind, n.Params, n.Target = domain.AssignmentOpened, domain.Opened{Title: r.title, ClosesAt: r.closesAt}, student
		n.DedupeKey = domain.OpenedKey(r.assignmentID)
	case dueSoon:
		n.Kind, n.Params, n.Target = domain.AssignmentDueSoon, domain.DueSoon{Title: r.title, ClosesAt: r.closesAt}, student
		n.DedupeKey = domain.DueSoonKey(r.assignmentID, r.closesAt, domain.Lead(*r.lead))
	case dueReady:
		n.Kind, n.Params = domain.ResultReady, domain.Ready{Title: r.title}
		n.Target = &domain.Target{Route: domain.RouteResult, AssignmentID: r.assignmentID, AttemptID: *r.attemptID}
		n.DedupeKey = domain.ReadyKey(*r.attemptID)
	case dueClosing:
		n.Kind, n.Params, n.Target = domain.AssignmentClosing, domain.Closing{Title: r.title, NotSubmitted: r.notSubmitted}, assignment
		n.DedupeKey = domain.ClosingKey(r.assignmentID, r.closesAt)
	}
	return n
}

const insertAbsent = `
	INSERT INTO app.notifications (user_id, kind, params, target, dedupe_key)
	SELECT n.user_id, n.kind, n.params::jsonb, n.target::jsonb, n.dedupe_key
	  FROM unnest($1::uuid[], $2::text[], $3::text[], $4::text[], $5::text[], $6::text[])
	         AS n(user_id, kind, params, target, dedupe_key, event)
	 WHERE NOT EXISTS (
	       SELECT 1 FROM app.notification_preferences p
	        WHERE p.user_id = n.user_id AND p.event = n.event AND NOT p.in_app)
	ON CONFLICT (user_id, dedupe_key) DO NOTHING`

// InsertAbsent writes the notices in one statement, each under the same
// switch Upsert applies, and leaves any row the user already holds under a
// notice's dedupe key as it is: unlike Upsert it never merges and never makes
// a read notification unread.
func (p *Postgres) InsertAbsent(ctx context.Context, userID string, notices []domain.Notice) (int, error) {
	own := make([]domain.Notice, len(notices))
	for i, n := range notices {
		n.UserID = userID
		own[i] = n
	}
	return writeAbsent(ctx, p, own)
}

// WriteItems is InsertAbsent for the notices of many readers at once.
func (r *scheduledRun) WriteItems(ctx context.Context, notices []domain.Notice) (int, error) {
	return writeAbsent(ctx, r.tx, notices)
}

func writeAbsent(ctx context.Context, q db.Querier, notices []domain.Notice) (int, error) {
	if len(notices) == 0 {
		return 0, nil
	}
	readers := make([]string, len(notices))
	kinds := make([]string, len(notices))
	params := make([]string, len(notices))
	targets := make([]*string, len(notices))
	keys := make([]string, len(notices))
	events := make([]*string, len(notices))
	for i, n := range notices {
		encoded, err := domain.Encode(n.Params)
		if err != nil {
			return 0, err
		}
		readers[i], kinds[i], params[i], keys[i] = n.UserID, string(n.Kind), string(encoded), n.DedupeKey
		if n.Target != nil {
			target, err := json.Marshal(n.Target)
			if err != nil {
				return 0, fmt.Errorf("notifications: target: %w", err)
			}
			targets[i] = new(string(target))
		}
		if event, ok := n.Kind.Event(); ok {
			events[i] = new(string(event))
		}
	}
	tag, err := q.Exec(ctx, insertAbsent, readers, kinds, params, targets, keys, events)
	if err != nil {
		return 0, fmt.Errorf("notifications: insert due items: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

const (
	scheduledOpened  = "opened"
	scheduledDue     = "due"
	scheduledClosing = "closing"
	scheduledRelease = "release"
)

var dueEmailsQuery = `
WITH due AS (
  SELECT a.id AS assignment_id, s.id AS student_id, ` + schedule.CloseOf("o") + ` AS closes_at,
         greatest(a.opens_at, a.published_at) AS available_at
    FROM app.assignments a
   CROSS JOIN LATERAL ` + visibility.Roster("a.id") + ` AS r
    JOIN app.users s ON s.id = r.user_id AND s.disabled_at IS NULL AND ` + visibility.StudentLike("s") + `
    ` + schedule.OverrideJoin("s.id") + `
   WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
     AND (` + schedule.CloseOf("") + ` > $1::timestamptz
          OR EXISTS (SELECT 1 FROM app.assignment_student_overrides x
                      WHERE x.assignment_id = a.id AND x.closes_at > $1::timestamptz))
     AND ` + schedule.CloseOf("o") + ` > $1::timestamptz
     AND ` + schedule.CloseOf("o") + ` - interval '24 hours' <= $1::timestamptz
     AND NOT EXISTS (SELECT 1 FROM app.attempts at
                      WHERE at.assignment_id = a.id AND at.student_id = s.id AND ` + handedIn + `)
     AND (SELECT count(*) FROM app.attempts at
           WHERE at.assignment_id = a.id AND at.student_id = s.id AND at.status <> 'voided')
         < a.max_attempts + coalesce(o.extra_attempts, 0)
)
SELECT '` + scheduledDue + `', d.assignment_id::text, d.student_id::text, lead.label, d.closes_at
  FROM due d
 CROSS JOIN (VALUES ('` + string(domain.LeadDay) + `', interval '24 hours'),
                    ('` + string(domain.LeadHour) + `', interval '1 hour')) AS lead(label, before)
 WHERE d.closes_at - lead.before > $3::timestamptz AND d.closes_at - lead.before <= $1::timestamptz
   AND (lead.label = '` + string(domain.LeadHour) + `' OR d.closes_at - interval '1 hour' > $1::timestamptz)
   AND d.closes_at - lead.before > d.available_at
UNION ALL
SELECT '` + scheduledOpened + `', a.id::text, s.id::text, NULL::text, ` + schedule.CloseOf("o") + `
  FROM app.assignments a
 CROSS JOIN LATERAL ` + visibility.Roster("a.id") + ` AS r
  JOIN app.users s ON s.id = r.user_id AND s.disabled_at IS NULL AND ` + visibility.StudentLike("s") + `
  ` + schedule.OverrideJoin("s.id") + `
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
   AND greatest(a.opens_at, a.published_at) > $3::timestamptz AND greatest(a.opens_at, a.published_at) <= $1::timestamptz
   AND ` + schedule.CloseOf("o") + ` > $1::timestamptz
   AND NOT EXISTS (SELECT 1 FROM app.attempts at
                    WHERE at.assignment_id = a.id AND at.student_id = s.id AND at.status <> 'voided')
UNION ALL
SELECT '` + scheduledClosing + `', a.id::text, k.teacher_id::text, NULL::text, ` + schedule.CloseOf("") + `
  FROM app.assignments a
 CROSS JOIN LATERAL (SELECT a.created_by AS teacher_id
                      UNION
                     SELECT c.teacher_id FROM app.assignment_classes ac
                       JOIN app.classes c ON c.id = ac.class_id
                      WHERE ac.assignment_id = a.id) AS k
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' > $3::timestamptz
   AND ` + schedule.CloseOf("") + ` - interval '1 hour' <= $1::timestamptz
   AND $1::timestamptz < ` + schedule.CloseOf("") + `
UNION ALL
SELECT '` + scheduledRelease + `', at.id::text, at.student_id::text, NULL::text, ` + schedule.CloseOf("o") + `
  FROM app.assignments a
  JOIN app.attempts at ON at.assignment_id = a.id AND at.status = 'graded'
  ` + schedule.OverrideJoin("at.student_id") + `
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL AND a.review_release = 'after_close' AND a.review_show_score
   AND ` + schedule.CloseOf("o") + ` > $3::timestamptz AND ` + schedule.CloseOf("o") + ` <= $1::timestamptz
   AND at.student_id IN ` + visibility.Roster("a.id") + `
   AND NOT EXISTS (SELECT 1 FROM app.attempt_answers ans
                    WHERE ans.attempt_id = at.id AND ` + answered.AwaitsGrade("ans") + `)`

type scheduledRow struct {
	what   string
	about  string
	userID string
	lead   *string
	closes time.Time
}

// DueEmails reads the openings, reminders, missed tests, closing warnings and
// released results whose moment lies in (now - domain.ScheduleLookback, now]: the reads
// of Due's student and teacher items, over every account at once. A student who
// has begun a test is not emailed that it opened. A teacher is
// warned only while a student they reach, whose close the assignment's is,
// has not handed in (Mail.Closing). A released result is emailed only for a
// paper whose status is graded, the rule Mail.Ready applies at send time:
// this is narrower than Due's ready item, which also counts a paper handed
// in with no answer awaiting a mark, so an auto-marked paper nobody declared
// graded gets the item at its close but no email. An email the outbox
// already holds is left out.
func (r *scheduledRun) DueEmails(ctx context.Context, now time.Time) ([]domain.Email, error) {
	rows, err := db.QueryMany(ctx, r.tx, dueEmailsQuery, []any{now, now, now.Add(-domain.ScheduleLookback)}, func(rows pgx.Rows) (scheduledRow, error) {
		var row scheduledRow
		err := rows.Scan(&row.what, &row.about, &row.userID, &row.lead, &row.closes)
		return row, err
	})
	if err != nil {
		return nil, fmt.Errorf("notifications: read due emails: %w", err)
	}
	emails := make([]domain.Email, 0, len(rows))
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		var e domain.Email
		switch row.what {
		case scheduledOpened:
			e = domain.OpenedEmail(row.about, row.userID)
		case scheduledDue:
			e = domain.DueEmail(row.about, row.userID, domain.Lead(*row.lead), row.closes)
		case scheduledClosing:
			e = domain.ClosingEmail(row.about, row.userID, row.closes)
		case scheduledRelease:
			e = domain.ReleasedEmail(row.about, row.userID)
		}
		emails, keys = append(emails, e), append(keys, e.DedupeKey)
	}
	unmet, err := missed(ctx, r.tx, everyonesMissed, now.Add(-domain.ScheduleLookback), now)
	if err != nil {
		return nil, err
	}
	for _, row := range unmet {
		e := domain.MissedEmail(row.assignmentID, row.userID, row.closes)
		emails, keys = append(emails, e), append(keys, e.DedupeKey)
	}
	queued, err := held(ctx, r.tx, keys)
	if err != nil {
		return nil, err
	}
	out := emails[:0]
	for _, e := range emails {
		if queued[e.DedupeKey] {
			continue
		}
		waiting, err := r.waiting(ctx, e, now)
		if err != nil {
			return nil, err
		}
		if waiting {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *scheduledRun) waiting(ctx context.Context, e domain.Email, now time.Time) (bool, error) {
	if e.Template != domain.EmailAssignmentClosing {
		return true, nil
	}
	_, waiting, err := r.mail.Closing(ctx, e.UserID, email.AssignmentClosingParams{AssignmentID: e.IDs.AssignmentID}, now)
	return waiting, err
}
