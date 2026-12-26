package repositories

import (
	"context"
	"errors"
	"fmt"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/retention"
	"quizzivy/internal/shared/schedule"
	"time"

	"github.com/jackc/pgx/v5"
)

// latePaper is an attempt as a late answer finds it.
type latePaper struct {
	session     string
	status      domain.Status
	versionID   string
	startedAt   time.Time
	deadlineAt  time.Time
	submittedAt *time.Time
	lastHeardAt time.Time
	showsResult bool
}

// takes says why the paper takes no late answer from session at now, and nil
// when it does: its time ran out, nobody had handed it in by then, and session
// is still its own. A paper that is over is closed to a session it was taken
// from, whichever way it ended: that it went on elsewhere is said only while it
// goes on.
func (p latePaper) takes(session string, now time.Time) error {
	open := p.status == domain.InProgress && !now.After(p.deadlineAt)
	switch {
	case p.status == domain.Voided:
		return domain.ErrAttemptVoided
	case open && p.session != session:
		return domain.ErrSessionSuperseded
	case open:
		return &domain.DeadlineNotReachedError{DeadlineAt: p.deadlineAt, ServerTime: now}
	case p.session != session || p.submittedAt != nil && p.submittedAt.Before(p.deadlineAt):
		return domain.ErrAttemptClosed
	}
	return nil
}

// answerVersion is, as an SQL expression, which answer to a question counts on
// an attempt: the one the paper closed with, or the late one accepted in its
// place. Read it in the statement that reads the answer, so that they agree.
func answerVersion(attemptID, questionID string) string {
	return fmt.Sprintf(`CASE WHEN EXISTS (SELECT 1 FROM app.attempt_late_answers accepted
		 WHERE accepted.attempt_id = %s AND accepted.question_id = %s AND accepted.accepted_at IS NOT NULL)
		THEN %d ELSE %d END`, attemptID, questionID, domain.AnswerAccepted, domain.AnswerAsClosed)
}

// TakeLate keeps answers that arrived after the paper's time ran out, apart from
// the ones that count, in one transaction that first closes a paper nothing has
// closed yet, as ExpireIfDue does. The first late answer to a question stands.
// The milestones say that the paper was handed in here, and how many answers
// were kept.
func (s *Postgres) TakeLate(ctx context.Context, in domain.LateInput, now time.Time) (domain.LateResult, domain.Milestones, error) {
	var out domain.LateResult
	reached := domain.Milestones{AttemptID: in.AttemptID}
	err := s.InTx(ctx, "attempts: take late answers", func(tx pgx.Tx) error {
		paper, err := lockLatePaper(ctx, tx, in.AttemptID, in.StudentID, now)
		if err != nil {
			return err
		}
		err = paper.takes(in.SessionID, now)
		if errors.Is(err, domain.ErrAttemptClosed) {
			return refuseLate(ctx, tx, in)
		}
		if err != nil {
			return err
		}
		reached.HandedIn = paper.status == domain.InProgress
		if reached.HandedIn {
			if _, err := gradeAndClose(ctx, tx, in.AttemptID, paper.versionID, domain.TimerExpired, paper.deadlineAt, now); err != nil {
				return err
			}
		}
		out, reached.LateAnswers, err = keepLate(ctx, tx, in, paper, !reached.HandedIn && paper.showsResult, now)
		return err
	})
	if err != nil {
		return domain.LateResult{}, domain.Milestones{}, err
	}
	return out, reached, nil
}

// keepLate keeps the answers of in that a closed paper takes as late, and says
// what became of each and how many this call brought.
func keepLate(ctx context.Context, tx pgx.Tx, in domain.LateInput, paper latePaper, resultReleased bool, now time.Time) (domain.LateResult, int, error) {
	out := domain.LateResult{ReceivedAt: now}
	uncounted, err := uncountedOf(ctx, tx, in)
	if err != nil {
		return out, 0, err
	}
	due := domain.Late.Keep(uncounted, paper.startedAt, paper.deadlineAt)
	brought, dropped, err := insertLate(ctx, tx, in.AttemptID, paper, resultReleased, due, now)
	if err != nil {
		return out, 0, err
	}
	held, err := lateAnswers(ctx, tx, in.AttemptID)
	if err != nil {
		return out, 0, err
	}
	out.Dropped = dropped
	out.Late, out.NotKept = domain.Late.Settle(uncounted, held)
	return out, brought, nil
}

// uncountedOf is the answers of in that differ from the ones that count.
func uncountedOf(ctx context.Context, tx pgx.Tx, in domain.LateInput) ([]domain.LateSubmission, error) {
	counted, err := submittedAnswers(ctx, tx, in.AttemptID)
	if err != nil {
		return nil, err
	}
	return domain.Late.Uncounted(in.Answers, counted), nil
}

// refuseLate is the refusal of a paper that is over for the session. It names
// the answers that differ from the ones that count: a save whose reply never
// reached the tab may have stored the others.
func refuseLate(ctx context.Context, tx pgx.Tx, in domain.LateInput) error {
	uncounted, err := uncountedOf(ctx, tx, in)
	if err != nil {
		return err
	}
	_, lost := domain.Late.Settle(uncounted, nil)
	return &domain.LateRefusedError{QuestionIDs: lost}
}

// latePaperQuery reads the last sign of the paper from what the server keeps of
// one: the time reported on it, its events and its answers. Its result shows
// the student something once the paper is closed: transcripts at once, the score
// of each question and the key when the review policy releases them. A release
// after the close has happened, too, when the assignment closed for the student
// after the paper ended and was then opened again, for all or for them.
var latePaperQuery = `
	SELECT at.session_id::text, at.status, at.test_version_id::text, at.started_at, at.deadline_at, at.submitted_at,
	       greatest(at.started_at,
	         CASE WHEN at.active_reported_at <= at.deadline_at THEN at.active_reported_at END,
	         (SELECT max(e.received_at) FROM app.attempt_events e
	           WHERE e.attempt_id = at.id AND e.received_at <= at.deadline_at),
	         (SELECT max(x.updated_at) FROM app.attempt_answers x
	           WHERE x.attempt_id = at.id AND x.updated_at <= at.deadline_at)),
	       (a.review_show_score OR a.review_show_correct_answers OR a.review_show_explanations)
	         AND (a.review_release = 'on_submit' OR $3::timestamptz >= ` + schedule.CloseOf("o") + `
	           OR EXISTS (SELECT 1 FROM app.audit_log l
	                       WHERE l.entity = 'assignment' AND l.entity_id = a.id AND l.occurred_at > at.submitted_at
	                         AND (l.action = 'assignment.reopened' AND (o.closes_at IS NULL OR o.closes_at <= l.occurred_at)
	                           OR l.action = 'assignment.override_set' AND l.diff->>'studentId' = at.student_id::text
	                             AND l.occurred_at >= greatest(` + schedule.CloseOf("") + `, (l.diff #>> '{closes_at,old}')::timestamptz))))
	       OR EXISTS (SELECT 1 FROM app.test_version_questions q
	                    JOIN app.test_version_sections s ON s.id = q.test_version_section_id
	                   WHERE s.test_version_id = at.test_version_id
	                     AND q.audio_show_transcript_after AND q.transcript <> '')
	       OR EXISTS (SELECT 1 FROM app.test_version_group_recordings r
	                    JOIN app.test_version_groups g ON g.id = r.group_id
	                    JOIN app.test_version_sections s ON s.id = g.test_version_section_id
	                   WHERE s.test_version_id = at.test_version_id
	                     AND r.show_transcript_after_submit AND r.transcript <> '')
	  FROM app.attempts at
	  JOIN app.assignments a ON a.id = at.assignment_id
	  ` + schedule.OverrideJoin("at.student_id") + `
	 WHERE at.id = $1::uuid AND at.student_id = $2::uuid
	   FOR UPDATE OF at`

func lockLatePaper(ctx context.Context, tx pgx.Tx, attemptID, studentID string, now time.Time) (latePaper, error) {
	var p latePaper
	err := tx.QueryRow(ctx, latePaperQuery, attemptID, studentID, now).Scan(
		&p.session, &p.status, &p.versionID, &p.startedAt, &p.deadlineAt, &p.submittedAt, &p.lastHeardAt, &p.showsResult)
	if errors.Is(err, pgx.ErrNoRows) {
		return latePaper{}, domain.ErrForbidden
	}
	if err != nil {
		return latePaper{}, fmt.Errorf("attempts: lock attempt for late answers: %w", err)
	}
	return p, nil
}

// insertLate writes the answers a first arrival brings, and answers how many
// there were and which of answers do not fit the paper.
func insertLate(ctx context.Context, tx pgx.Tx, attemptID string, paper latePaper, resultReleased bool, answers []domain.LateSubmission, now time.Time) (int, []string, error) {
	if len(answers) == 0 {
		return 0, nil, nil
	}
	ids := make([]string, len(answers))
	payloads := make([]string, len(answers))
	typed := make([]*time.Time, len(answers))
	for i, a := range answers {
		ids[i], payloads[i], typed[i] = a.QuestionID, string(a.Payload), a.TypedAt
	}
	var inserted int
	var dropped []string
	err := tx.QueryRow(ctx, `
		WITH fitting AS (
		  SELECT q.id AS question_id, submitted.payload::jsonb AS payload, submitted.typed_at
		    FROM unnest($2::uuid[], $3::text[], $5::timestamptz[]) AS submitted(question_id, payload, typed_at)`+fitsPaper+`
		), kept AS (
		  INSERT INTO app.attempt_late_answers
		         (attempt_id, question_id, payload, typed_at, received_at, last_heard_at, result_released)
		  SELECT $1::uuid, f.question_id, f.payload, f.typed_at, $6::timestamptz, $7::timestamptz, $8::boolean
		    FROM fitting f
		  ON CONFLICT (attempt_id, question_id) DO NOTHING
		  RETURNING question_id
		)
		SELECT (SELECT count(*) FROM kept),
		       coalesce((SELECT array_agg(given.id::text ORDER BY given.id)
		                   FROM unnest($2::uuid[]) AS given(id)
		                  WHERE given.id NOT IN (SELECT question_id FROM fitting)), '{}')`,
		attemptID, ids, payloads, paper.versionID, typed, now, paper.lastHeardAt, resultReleased).Scan(&inserted, &dropped)
	if err != nil {
		return 0, nil, fmt.Errorf("attempts: keep late answers: %w", err)
	}
	return inserted, dropped, nil
}

var lateAnswersQuery = `
	SELECT l.question_id::text, l.payload, l.typed_at, l.received_at, l.last_heard_at, l.result_released,
	       l.accepted_at, CASE WHEN ` + retention.NotAnonymousOf("u") + ` THEN coalesce(u.display_name, u.full_name) END,
	       l.replaced_payload
	  FROM app.attempt_late_answers l
	  LEFT JOIN app.users u ON u.id = l.accepted_by
	 WHERE l.attempt_id = $1::uuid`

// lateAnswers reads an attempt's late answers, by question.
func lateAnswers(ctx context.Context, q db.Querier, attemptID string) (map[string]domain.LateAnswer, error) {
	rows, err := q.Query(ctx, lateAnswersQuery, attemptID)
	if err != nil {
		return nil, fmt.Errorf("attempts: read late answers: %w", err)
	}
	defer rows.Close()
	out := map[string]domain.LateAnswer{}
	for rows.Next() {
		var id string
		var l domain.LateAnswer
		if err := rows.Scan(&id, &l.Payload, &l.TypedAt, &l.ReceivedAt, &l.LastHeardAt, &l.ResultReleased,
			&l.AcceptedAt, &l.AcceptedBy, &l.Replaced); err != nil {
			return nil, fmt.Errorf("attempts: scan late answer: %w", err)
		}
		out[id] = l
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("attempts: read late answers: %w", err)
	}
	return out, nil
}
