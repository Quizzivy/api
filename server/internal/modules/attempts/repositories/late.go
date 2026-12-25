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
	showsKey    bool
}

// takes says why the paper takes no late answer from session at now, and nil
// when it does: its time ran out, nobody had handed it in by then, and session
// is still its own.
func (p latePaper) takes(session string, now time.Time) error {
	switch {
	case p.status == domain.Voided:
		return domain.ErrAttemptVoided
	case p.session != session:
		return domain.ErrSessionSuperseded
	case p.status == domain.InProgress && !now.After(p.deadlineAt):
		return &domain.DeadlineNotReachedError{DeadlineAt: p.deadlineAt}
	case p.submittedAt != nil && p.submittedAt.Before(p.deadlineAt):
		return domain.ErrAttemptClosed
	}
	return nil
}

// TakeLate keeps answers that arrived after the paper's time ran out, apart from
// the ones that count, in one transaction that first closes a paper nothing has
// closed yet, as ExpireIfDue does. The first late answer to a question stands.
// The milestones say that the paper was handed in here, and how many answers
// were kept.
func (s *Postgres) TakeLate(ctx context.Context, in domain.LateInput, now time.Time) (domain.LateResult, domain.Milestones, error) {
	out := domain.LateResult{ReceivedAt: now}
	reached := domain.Milestones{AttemptID: in.AttemptID}
	err := s.InTx(ctx, "attempts: take late answers", func(tx pgx.Tx) error {
		paper, err := lockLatePaper(ctx, tx, in.AttemptID, in.StudentID, now)
		if err != nil {
			return err
		}
		if err := paper.takes(in.SessionID, now); err != nil {
			return err
		}
		reached.HandedIn = paper.status == domain.InProgress
		if reached.HandedIn {
			if _, err := gradeAndClose(ctx, tx, in.AttemptID, paper.versionID, domain.TimerExpired, paper.deadlineAt, now); err != nil {
				return err
			}
		}
		counted, err := submittedAnswers(ctx, tx, in.AttemptID)
		if err != nil {
			return err
		}
		kept, after := domain.Late.Keep(in.Answers, counted, paper.startedAt, paper.deadlineAt)
		if reached.LateAnswers, out.Dropped, err = insertLate(ctx, tx, in.AttemptID, paper, !reached.HandedIn && paper.showsKey, kept, now); err != nil {
			return err
		}
		out.TypedAfter = after
		out.Late, err = uncounted(ctx, tx, in)
		return err
	})
	if err != nil {
		return domain.LateResult{}, domain.Milestones{}, err
	}
	return out, reached, nil
}

var latePaperQuery = `
	SELECT at.session_id::text, at.status, at.test_version_id::text, at.started_at, at.deadline_at, at.submitted_at,
	       greatest(at.started_at,
	         CASE WHEN at.active_reported_at <= at.deadline_at THEN at.active_reported_at END,
	         (SELECT max(e.received_at) FROM app.attempt_events e
	           WHERE e.attempt_id = at.id AND e.received_at <= at.deadline_at)),
	       (a.review_show_correct_answers OR a.review_show_explanations)
	         AND (a.review_release = 'on_submit' OR $3::timestamptz >= ` + schedule.CloseOf("o") + `)
	  FROM app.attempts at
	  JOIN app.assignments a ON a.id = at.assignment_id
	  ` + schedule.OverrideJoin("at.student_id") + `
	 WHERE at.id = $1::uuid AND at.student_id = $2::uuid
	   FOR UPDATE OF at`

func lockLatePaper(ctx context.Context, tx pgx.Tx, attemptID, studentID string, now time.Time) (latePaper, error) {
	var p latePaper
	err := tx.QueryRow(ctx, latePaperQuery, attemptID, studentID, now).Scan(
		&p.session, &p.status, &p.versionID, &p.startedAt, &p.deadlineAt, &p.submittedAt, &p.lastHeardAt, &p.showsKey)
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
func insertLate(ctx context.Context, tx pgx.Tx, attemptID string, paper latePaper, keyReleased bool, answers []domain.LateSubmission, now time.Time) (int, []string, error) {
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
		         (attempt_id, question_id, payload, typed_at, received_at, last_heard_at, key_released)
		  SELECT $1::uuid, f.question_id, f.payload, f.typed_at, $6::timestamptz, $7::timestamptz, $8::boolean
		    FROM fitting f
		  ON CONFLICT (attempt_id, question_id) DO NOTHING
		  RETURNING question_id
		)
		SELECT (SELECT count(*) FROM kept),
		       coalesce((SELECT array_agg(given.id::text ORDER BY given.id)
		                   FROM unnest($2::uuid[]) AS given(id)
		                  WHERE given.id NOT IN (SELECT question_id FROM fitting)), '{}')`,
		attemptID, ids, payloads, paper.versionID, typed, now, paper.lastHeardAt, keyReleased).Scan(&inserted, &dropped)
	if err != nil {
		return 0, nil, fmt.Errorf("attempts: keep late answers: %w", err)
	}
	return inserted, dropped, nil
}

// uncounted names the questions of in whose late answer is kept and not accepted.
func uncounted(ctx context.Context, tx pgx.Tx, in domain.LateInput) ([]string, error) {
	ids := make([]string, len(in.Answers))
	for i, a := range in.Answers {
		ids[i] = a.QuestionID
	}
	rows, err := tx.Query(ctx, `
		SELECT question_id::text FROM app.attempt_late_answers
		 WHERE attempt_id = $1::uuid AND question_id = ANY($2::uuid[]) AND accepted_at IS NULL
		 ORDER BY question_id`, in.AttemptID, ids)
	if err != nil {
		return nil, fmt.Errorf("attempts: read late answers: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("attempts: read late answers: %w", err)
	}
	return out, nil
}

var lateAnswersQuery = `
	SELECT l.question_id::text, l.payload, l.typed_at, l.received_at, l.last_heard_at, l.key_released,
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
		if err := rows.Scan(&id, &l.Payload, &l.TypedAt, &l.ReceivedAt, &l.LastHeardAt, &l.KeyReleased,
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
