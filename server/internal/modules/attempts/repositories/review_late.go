package repositories

import (
	"context"
	"encoding/json"
	"fmt"
	"quizzivy/internal/modules/attempts/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/answered"
	"quizzivy/internal/shared/audit"
	"quizzivy/internal/shared/opt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// AcceptLate lets the late answers to questionIDs, of a closed attempt on an
// assignment the scope reaches, take the place of the ones that count. Each is
// marked as gradeAndClose would have marked it, the mark, band, criteria and
// comment given to the answer it replaces go, and what it replaces is kept
// beside it. One already accepted is left as it is.
//
// It refuses, saving nothing, a question with no late answer and one whose late
// or counted answer was removed under the retention policy. A graded paper that
// now holds an answer waiting for a mark is no longer graded: it is what it was
// when it closed. The audit entry names the questions and the score before and
// after, never an answer.
//
// Before is the score the paper had when no answer waited for a mark, before or
// after: the one its student could read as settled.
func (s *Reviews) AcceptLate(ctx context.Context, scope access.Scope, attemptID string, grader domain.Request, questionIDs []string) (domain.Marked, error) {
	var out domain.Marked
	err := s.InTx(ctx, "review: accept late answers", func(tx pgx.Tx) error {
		paper, err := lockGradable(ctx, tx, scope, attemptID)
		if err != nil {
			return err
		}
		due, err := lockLate(ctx, tx, attemptID, questionIDs)
		if err != nil {
			return err
		}
		if len(due) == 0 {
			out.Score, err = recomputeScore(ctx, tx, attemptID)
			return err
		}
		if out, err = countLate(ctx, tx, attemptID, paper, grader.ActorID, s.now(), due); err != nil {
			return err
		}
		return auditAcceptance(ctx, tx, attemptID, grader, s.now(), due, paper.earned, out.Earned)
	})
	if err != nil {
		return domain.Marked{}, err
	}
	return out, nil
}

// countLate puts the due answers in place and scores the paper again.
func countLate(ctx context.Context, tx pgx.Tx, attemptID string, paper lockedPaper, graderID string, now time.Time, due []lateRow) (domain.Marked, error) {
	var out domain.Marked
	waiting, err := awaitingGrade(ctx, tx, attemptID)
	if err != nil {
		return out, err
	}
	if err := takePlace(ctx, tx, attemptID, paper.versionID, graderID, now, due); err != nil {
		return out, err
	}
	if out.Score, err = recomputeScore(ctx, tx, attemptID); err != nil {
		return out, err
	}
	if out.PendingManual > 0 {
		return out, reopenGrading(ctx, tx, attemptID)
	}
	if !waiting {
		out.Before = paper.earned
	}
	return out, nil
}

// lateRow is one late answer and the counted one it would replace, nil when the
// question was left blank.
type lateRow struct {
	id       string
	payload  []byte
	counted  []byte
	accepted bool
}

type lateRows map[string]lateRow

// lockLate is the late answers to questionIDs still to accept. It locks them with
// the answers they would replace, so that the retention sweep removes neither
// meanwhile.
func lockLate(ctx context.Context, tx pgx.Tx, attemptID string, questionIDs []string) ([]lateRow, error) {
	counted, err := tx.Query(ctx, `
		SELECT question_id::text, payload FROM app.attempt_answers
		 WHERE attempt_id = $1::uuid AND question_id = ANY($2::uuid[])
		 ORDER BY question_id FOR UPDATE`, attemptID, questionIDs)
	if err != nil {
		return nil, fmt.Errorf("review: lock counted answers: %w", err)
	}
	payloads := map[string][]byte{}
	var id string
	var payload []byte
	if _, err := pgx.ForEachRow(counted, []any{&id, &payload}, func() error {
		payloads[id] = slices.Clone(payload)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("review: lock counted answers: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT question_id::text, payload, accepted_at IS NOT NULL FROM app.attempt_late_answers
		 WHERE attempt_id = $1::uuid AND question_id = ANY($2::uuid[])
		 ORDER BY question_id FOR UPDATE`, attemptID, questionIDs)
	if err != nil {
		return nil, fmt.Errorf("review: lock late answers: %w", err)
	}
	out := lateRows{}
	var row lateRow
	if _, err := pgx.ForEachRow(rows, []any{&row.id, &row.payload, &row.accepted}, func() error {
		out[row.id] = lateRow{id: row.id, payload: slices.Clone(row.payload), counted: payloads[row.id], accepted: row.accepted}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("review: lock late answers: %w", err)
	}
	return out.acceptable(questionIDs)
}

// acceptable is the late answers to questionIDs still to accept, in the order of
// their ids, or why none of them can be.
func (l lateRows) acceptable(questionIDs []string) ([]lateRow, error) {
	var due []lateRow
	var missing, removed []string
	for _, id := range slices.Compact(slices.Sorted(slices.Values(questionIDs))) {
		row, kept := l[id]
		switch {
		case !kept:
			missing = append(missing, id)
		case row.accepted:
		case domain.AnswerRemoved(row.payload) || domain.AnswerRemoved(row.counted):
			removed = append(removed, id)
		default:
			due = append(due, row)
		}
	}
	if len(missing) > 0 {
		return nil, &domain.LateAnswerMissingError{QuestionIDs: missing}
	}
	if len(removed) > 0 {
		return nil, &domain.AnswerRemovedError{QuestionIDs: removed}
	}
	return due, nil
}

// takePlace writes the late answers over the counted ones and marks them.
func takePlace(ctx context.Context, tx pgx.Tx, attemptID, versionID, graderID string, now time.Time, due []lateRow) error {
	key, err := gradingKey(ctx, tx, versionID)
	if err != nil {
		return err
	}
	questions := make(map[string]domain.GradableQuestion, len(key))
	for _, q := range key {
		questions[q.ID] = q
	}
	ids := make([]string, len(due))
	scores := make([]float64, len(due))
	manual := make([]bool, len(due))
	for i, row := range due {
		graded := domain.Grading.Grade(questions[row.id], row.payload)
		ids[i], scores[i], manual[i] = row.id, graded.Score, graded.RequiresManual
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app.attempt_late_answers l
		   SET accepted_at = $3::timestamptz, accepted_by = $4::uuid,
		       replaced_payload = (SELECT x.payload FROM app.attempt_answers x
		                            WHERE x.attempt_id = l.attempt_id AND x.question_id = l.question_id)
		 WHERE l.attempt_id = $1::uuid AND l.question_id = ANY($2::uuid[])`, attemptID, ids, now, graderID); err != nil {
		return fmt.Errorf("review: accept late answers: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM app.attempt_answer_criteria
		 WHERE attempt_id = $1::uuid AND question_id = ANY($2::uuid[])`, attemptID, ids); err != nil {
		return fmt.Errorf("review: clear replaced criteria: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual, auto_score)
		SELECT l.attempt_id, l.question_id, l.payload, graded.manual, graded.score
		  FROM unnest($2::uuid[], $3::numeric[], $4::boolean[]) AS graded(question_id, score, manual)
		  JOIN app.attempt_late_answers l ON l.attempt_id = $1::uuid AND l.question_id = graded.question_id
		ON CONFLICT (attempt_id, question_id) DO UPDATE
		   SET payload = EXCLUDED.payload, requires_manual = EXCLUDED.requires_manual, auto_score = EXCLUDED.auto_score,
		       manual_score = NULL, band = NULL, grader_comment = NULL, graded_by = NULL, graded_at = NULL`,
		attemptID, ids, scores, manual); err != nil {
		return fmt.Errorf("review: count late answers: %w", err)
	}
	return nil
}

func awaitingGrade(ctx context.Context, tx pgx.Tx, attemptID string) (bool, error) {
	var waiting bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM app.attempt_answers x WHERE x.attempt_id = $1::uuid AND `+answered.AwaitsGrade("x")+`)`,
		attemptID).Scan(&waiting); err != nil {
		return false, fmt.Errorf("review: read what waits for a mark: %w", err)
	}
	return waiting, nil
}

// reopenGrading takes a graded paper back to how it closed: out of time, or
// handed in after it.
func reopenGrading(ctx context.Context, tx pgx.Tx, attemptID string) error {
	if _, err := tx.Exec(ctx, `
		UPDATE app.attempts
		   SET status = CASE WHEN submitted_at > deadline_at THEN 'submitted' ELSE 'timed_out' END::app.attempt_status,
		       graded_at = NULL
		 WHERE id = $1::uuid AND status = 'graded'`, attemptID); err != nil {
		return fmt.Errorf("review: reopen grading: %w", err)
	}
	return nil
}

func auditAcceptance(ctx context.Context, tx pgx.Tx, attemptID string, grader domain.Request, now time.Time, due []lateRow, before *float64, after float64) error {
	ids := make([]string, len(due))
	for i, row := range due {
		ids[i] = row.id
	}
	diff, err := json.Marshal(map[string]any{
		"question_ids": ids,
		"score_earned": change[*float64]{Old: before, New: &after},
	})
	if err != nil {
		return fmt.Errorf("review: encode acceptance: %w", err)
	}
	if err := audit.Write(ctx, tx, audit.Entry{
		ActorUserID: opt.String(grader.ActorID), Action: "attempt.late_answers_accepted", Entity: "attempt", EntityID: &attemptID,
		OccurredAt: now, IP: opt.String(grader.IP), UserAgent: opt.String(grader.UserAgent), Diff: diff,
	}); err != nil {
		return fmt.Errorf("review: %w", err)
	}
	return nil
}
