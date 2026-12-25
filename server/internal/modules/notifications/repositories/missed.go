package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/schedule"
	"quizzivy/internal/shared/visibility"
)

// missedQuery reads the tests that closed for a student after $1 and up to $2
// without a paper of theirs, over the students s and their assignments a that
// from yields. A paper a teacher voided was handed in, and a student who joined
// the class after the close had no test to miss.
func missedQuery(from string) string {
	return `
SELECT a.id::text, s.id::text, t.title, ` + schedule.CloseOf("o") + `, coalesce(nullif(g.display_name, ''), g.full_name), coalesce(s.time_zone, '')
  FROM ` + from + `
  JOIN app.tests t ON t.id = a.test_id
  JOIN app.users g ON g.id = a.created_by
  ` + schedule.OverrideJoin("s.id") + `
 WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL
   AND s.disabled_at IS NULL AND ` + visibility.StudentLike("s") + `
   AND ` + schedule.CloseOf("o") + ` > $1::timestamptz AND ` + schedule.CloseOf("o") + ` <= $2::timestamptz
   AND NOT EXISTS (SELECT 1 FROM app.attempts at
                    WHERE at.assignment_id = a.id AND at.student_id = s.id AND (at.submitted_at IS NOT NULL OR ` + handedIn + `))
   AND (EXISTS (SELECT 1 FROM app.assignment_students ast WHERE ast.assignment_id = a.id AND ast.user_id = s.id)
        OR EXISTS (SELECT 1 FROM app.assignment_classes ac JOIN app.class_members m ON m.class_id = ac.class_id
                    WHERE ac.assignment_id = a.id AND m.user_id = s.id AND m.joined_at < ` + schedule.CloseOf("o") + `))
 ORDER BY 1, 2`
}

var ownMissed = missedQuery(`app.users s
  JOIN (SELECT ast.assignment_id FROM app.assignment_students ast WHERE ast.user_id = $3::uuid
         UNION
        SELECT ac.assignment_id FROM app.class_members m
          JOIN app.assignment_classes ac ON ac.class_id = m.class_id
         WHERE m.user_id = $3::uuid) targeted ON s.id = $3::uuid
  JOIN app.assignments a ON a.id = targeted.assignment_id`)

var everyonesMissed = missedQuery(`(SELECT a.* FROM app.assignments a
         WHERE ` + schedule.CloseOf("") + ` > $1::timestamptz AND ` + schedule.CloseOf("") + ` <= $2::timestamptz
            OR EXISTS (SELECT 1 FROM app.assignment_student_overrides x
                        WHERE x.assignment_id = a.id AND x.closes_at > $1::timestamptz AND x.closes_at <= $2::timestamptz)) a
 CROSS JOIN LATERAL ` + visibility.Roster("a.id") + ` AS r
  JOIN app.users s ON s.id = r.user_id`)

type missedRow struct {
	assignmentID, userID, title, teacher string
	closes                               time.Time
}

// missed runs query, one of the two above, for the closes whose moment
// (domain.MissedMoment, in each student's own zone) lies in (since, now].
func missed(ctx context.Context, q db.Querier, query string, since, now time.Time, args ...any) ([]missedRow, error) {
	var out []missedRow
	_, err := db.QueryMany(ctx, q, query, append([]any{since.Add(-missedAfter), now}, args...), func(rows pgx.Rows) (struct{}, error) {
		var row missedRow
		var zone string
		if err := rows.Scan(&row.assignmentID, &row.userID, &row.title, &row.closes, &row.teacher, &zone); err != nil {
			return struct{}{}, err
		}
		if at := domain.MissedMoment(row.closes, zoneOf(zone)); at.After(since) && !at.After(now) {
			out = append(out, row)
		}
		return struct{}{}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("notifications: read missed tests: %w", err)
	}
	return out, nil
}

// missedAfter is the longest a student waits after a close to be told of it: a
// day, and the hour more that the clocks going back adds to one.
const missedAfter = 25 * time.Hour

// zoneOf is the zone name names, or the centre's for one this host cannot load.
func zoneOf(name string) *time.Location {
	if zone, ok := domain.Zone(name); ok {
		return zone
	}
	if zone, ok := domain.Zone(domain.DefaultZone); ok {
		return zone
	}
	return time.UTC
}

func (r missedRow) notice() domain.Notice {
	return domain.Notice{
		UserID: r.userID, Kind: domain.AssignmentMissed, Merge: domain.Replace,
		Params:    domain.Missed{Title: r.title, ClosesAt: r.closes, TeacherName: r.teacher},
		Target:    &domain.Target{Route: domain.RouteStudentAssignment, AssignmentID: r.assignmentID},
		DedupeKey: domain.MissedKey(r.assignmentID, r.closes),
	}
}

// nextMissed is the earliest moment after now at which a student may have to be
// told of a test they missed: the morning after each close of the last day, and
// after the next one to come, in each zone a student lives in.
func nextMissed(ctx context.Context, q db.Querier, now time.Time) (time.Time, error) {
	closes, err := db.QueryMany(ctx, q, `
		WITH closes AS (
		  SELECT `+schedule.CloseOf("")+` AS at FROM app.assignments a
		   WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL AND `+schedule.CloseOf("")+` > $1::timestamptz
		  UNION
		  SELECT o.closes_at FROM app.assignment_student_overrides o JOIN app.assignments a ON a.id = o.assignment_id
		   WHERE a.published_at IS NOT NULL AND a.course_lesson_id IS NULL AND o.closes_at > $1::timestamptz)
		SELECT at FROM closes WHERE at <= $2::timestamptz
		UNION ALL
		SELECT min(at) FROM closes WHERE at > $2::timestamptz HAVING min(at) IS NOT NULL`,
		[]any{now.Add(-missedAfter), now}, func(rows pgx.Rows) (time.Time, error) {
			var at time.Time
			err := rows.Scan(&at)
			return at, err
		})
	if err != nil || len(closes) == 0 {
		return time.Time{}, wrapped(err)
	}
	zones, err := db.QueryMany(ctx, q, `
		SELECT DISTINCT coalesce(s.time_zone, '') FROM app.users s WHERE s.disabled_at IS NULL AND `+visibility.StudentLike("s"), nil,
		func(rows pgx.Rows) (string, error) {
			var zone string
			err := rows.Scan(&zone)
			return zone, err
		})
	if err != nil {
		return time.Time{}, wrapped(err)
	}
	var next time.Time
	for _, zone := range zones {
		for _, at := range closes {
			if moment := domain.MissedMoment(at, zoneOf(zone)); moment.After(now) && (next.IsZero() || moment.Before(next)) {
				next = moment
			}
		}
	}
	return next, nil
}

func wrapped(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("notifications: the next missed test: %w", err)
}
