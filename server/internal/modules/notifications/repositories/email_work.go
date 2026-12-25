package repositories

import (
	"context"
	"fmt"
	"time"

	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/email"
	"quizzivy/internal/shared/schedule"
)

// The reads of the emails about one student's own work (T-V11.14). What such an
// email says of the moment it was written, who did it and the mark before, is
// read from the student's own notification of it; the rest as it stands now.

// saidBy is who the notification userID ($1) holds under the key parameter
// names, or, where it names nobody, whoever gave the assignment a.
func saidBy(key string) string {
	return `coalesce((SELECT nullif(n.params->>'teacherName', '') FROM app.notifications n WHERE n.user_id = $1::uuid AND n.dedupe_key = ` + key + `),
	                 (SELECT coalesce(nullif(g.display_name, ''), g.full_name) FROM app.users g WHERE g.id = a.created_by))`
}

// notHandedIn is a student ($1) with no paper on the assignment a at $3.
const notHandedIn = `NOT EXISTS (SELECT 1 FROM app.attempts at
	                    WHERE at.assignment_id = a.id AND at.student_id = $1::uuid
	                      AND (at.status IN ('submitted','timed_out','graded')
	                           OR (at.status = 'in_progress' AND at.deadline_at <= $3::timestamptz)))`

// ownWindow is an assignment as an email about its window says it.
type ownWindow struct {
	title, teacher string
	opens, closes  time.Time
	handedIn       bool
}

// window reads assignmentID as userID has it, with who told them of it under
// key, while it is published, addressed to them and still open.
func (m *Mail) window(ctx context.Context, userID, assignmentID, key string, now time.Time, what string) (ownWindow, bool, error) {
	var w ownWindow
	ok, err := one(m.QueryRow(ctx, `
		SELECT own.title, own.closes_at, greatest(a.opens_at, a.published_at), `+saidBy("$4")+`, NOT (`+notHandedIn+`)
		  FROM (`+ownClose+`) AS own(title, closes_at)
		  JOIN app.assignments a ON a.id = $2::uuid`,
		userID, assignmentID, now, key).Scan(&w.title, &w.closes, &w.opens, &w.teacher, &w.handedIn), what)
	return w, ok, err
}

// Rescheduled reads the test's title, the window userID now has and who moved
// it, while it is still open to them, or still to open, and not handed in.
// OpensAt is set only while it is ahead.
func (m *Mail) Rescheduled(ctx context.Context, userID string, p email.AssignmentRescheduledParams, now time.Time) (email.AssignmentRescheduledParams, bool, error) {
	w, ok, err := m.window(ctx, userID, p.AssignmentID, domain.RescheduledKey(p.AssignmentID), now, "moved window")
	p.Title, p.ClosesAt, p.TeacherName = w.title, w.closes, w.teacher
	if w.opens.After(now) {
		p.OpensAt = w.opens
	}
	return p, ok && !w.handedIn, err
}

// Reopened reads the test's title, userID's own close and who opened it again,
// while it is open and not handed in.
func (m *Mail) Reopened(ctx context.Context, userID string, p email.AssignmentReopenedParams, now time.Time) (email.AssignmentReopenedParams, bool, error) {
	w, ok, err := m.window(ctx, userID, p.AssignmentID, domain.ReopenedKey(p.AssignmentID), now, "reopening")
	p.Title, p.ClosesAt, p.TeacherName = w.title, w.closes, w.teacher
	return p, ok && !w.handedIn, err
}

// Deleted reads from userID's own notification the test's title and who
// deleted the assignment, of which nothing else is left.
func (m *Mail) Deleted(ctx context.Context, userID string, p email.AssignmentDeletedParams, _ time.Time) (email.AssignmentDeletedParams, bool, error) {
	ok, err := one(m.QueryRow(ctx, `
		SELECT n.params->>'title', n.params->>'teacherName' FROM app.notifications n
		 WHERE n.user_id = $1::uuid AND n.dedupe_key = $2`,
		userID, domain.DeletedKey(p.AssignmentID)).Scan(&p.Title, &p.TeacherName), "deletion")
	return p, ok, err
}

// Missed reads the test's title, when it closed for userID and whose assignment
// it is, while it is still closed and not handed in.
func (m *Mail) Missed(ctx context.Context, userID string, p email.AssignmentMissedParams, now time.Time) (email.AssignmentMissedParams, bool, error) {
	ok, err := one(m.QueryRow(ctx, `
		SELECT t.title, `+schedule.CloseOf("o")+`, coalesce(nullif(g.display_name, ''), g.full_name)
		  FROM app.assignments a
		  JOIN app.tests t ON t.id = a.test_id
		  JOIN app.users g ON g.id = a.created_by
		  `+schedule.OverrideJoin("$1::uuid")+`
		 WHERE a.id = $2::uuid AND `+schedule.CloseOf("o")+` <= $3::timestamptz AND `+notHandedIn,
		userID, p.AssignmentID, now).Scan(&p.Title, &p.ClosesAt, &p.TeacherName), "missed test")
	return p, ok, err
}

// ownAttempt reads the attempt $2 as its student $1 holds it, with who told
// them of it under the key $3.
var ownAttempt = `
	SELECT a.id::text, t.title, ` + saidBy("$3") + `, at.status::text, at.deadline_at, ` + schedule.CloseOf("o") + `,
	       EXISTS (SELECT 1 FROM app.attempts later
	                WHERE later.assignment_id = a.id AND later.student_id = $1::uuid AND later.attempt_no > at.attempt_no AND later.status <> 'voided')
	  FROM app.attempts at
	  JOIN app.assignments a ON a.id = at.assignment_id
	  JOIN app.tests t ON t.id = a.test_id
	  ` + schedule.OverrideJoin("$1::uuid") + `
	 WHERE at.id = $2::uuid AND at.student_id = $1::uuid`

type attemptFacts struct {
	assignmentID, title, teacher, status string
	deadline, closes                     time.Time
	again                                bool
}

func (m *Mail) attempt(ctx context.Context, userID, attemptID, key string) (attemptFacts, bool, error) {
	var f attemptFacts
	ok, err := one(m.QueryRow(ctx, ownAttempt, userID, attemptID, key).
		Scan(&f.assignmentID, &f.title, &f.teacher, &f.status, &f.deadline, &f.closes, &f.again), "attempt")
	return f, ok, err
}

const (
	statusInProgress = "in_progress"
	statusVoided     = "voided"
)

// MoreTime reads the test, when userID's attempt now ends and who gave it more
// time, while they are still taking it.
func (m *Mail) MoreTime(ctx context.Context, userID string, p email.AttemptExtendedParams, now time.Time) (email.AttemptExtendedParams, bool, error) {
	f, ok, err := m.attempt(ctx, userID, p.AttemptID, domain.MoreTimeKey(p.AttemptID))
	p.AssignmentID, p.Title, p.TeacherName, p.Deadline = f.assignmentID, f.title, f.teacher, f.deadline
	return p, ok && f.status == statusInProgress && f.deadline.After(now), err
}

// Reset reads the test userID may take again, until when and who let them,
// while it is open and they have not begun it again.
func (m *Mail) Reset(ctx context.Context, userID string, p email.AttemptResetParams, now time.Time) (email.AttemptResetParams, bool, error) {
	f, ok, err := m.attempt(ctx, userID, p.AttemptID, domain.ResetKey(p.AttemptID))
	p.AssignmentID, p.Title, p.TeacherName, p.ClosesAt = f.assignmentID, f.title, f.teacher, f.closes
	return p, ok && f.closes.After(now) && !f.again, err
}

// Voided reads the test whose attempt of userID's no longer counts, and who
// voided it.
func (m *Mail) Voided(ctx context.Context, userID string, p email.AttemptVoidedParams, _ time.Time) (email.AttemptVoidedParams, bool, error) {
	f, ok, err := m.attempt(ctx, userID, p.AttemptID, domain.VoidedKey(p.AttemptID))
	p.AssignmentID, p.Title, p.TeacherName = f.assignmentID, f.title, f.teacher
	return p, ok && f.status == statusVoided, err
}

// MarkChanged reads the mark userID had been shown, from their notification of
// the change, and the one they have now, while the paper is graded and its
// review policy shows the score. A change that was taken back has no
// notification left, and is not told.
func (m *Mail) MarkChanged(ctx context.Context, userID string, p email.ResultChangedParams, now time.Time) (email.ResultChangedParams, bool, error) {
	ok, err := one(m.QueryRow(ctx, `
		SELECT t.title, n.params->>'teacherName', (n.params->>'previousScore')::float8, at.score_earned::float8, at.score_total::float8
		  FROM app.attempts at
		  JOIN app.assignments a ON a.id = at.assignment_id
		  JOIN app.tests t ON t.id = a.test_id
		  JOIN app.notifications n ON n.user_id = at.student_id AND n.dedupe_key = $4
		  `+schedule.OverrideJoin("at.student_id")+`
		 WHERE at.id = $2::uuid AND at.student_id = $1::uuid AND at.status = 'graded' AND at.score_earned IS NOT NULL AND at.score_total IS NOT NULL
		   AND a.review_show_score AND (a.review_release = 'on_submit' OR $3::timestamptz >= `+schedule.CloseOf("o")+`)
		   AND (n.params->>'previousScore')::numeric <> at.score_earned`,
		userID, p.AttemptID, now, domain.MarkChangedKey(p.AttemptID)).
		Scan(&p.Title, &p.TeacherName, &p.PreviousScore, &p.Score, &p.MaxScore), "changed mark")
	if err != nil {
		return p, false, fmt.Errorf("notifications: %w", err)
	}
	return p, ok, nil
}
