package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/validation"
)

// BulkWords moves, resets or deletes the words the list holds, for its owner or
// an edit grantee, and answers the others as failures. A move needs the same
// of the target, which must have the same owner; a reset reaches only the
// students of the caller's classes that practise the list.
func (p *Postgres) BulkWords(ctx context.Context, w domain.Write, listID string, bulk domain.Bulk) (result domain.BulkResult, err error) {
	err = p.InTx(ctx, "vocabulary: bulk words", func(tx pgx.Tx) error {
		if bulk.Action == domain.BulkMove {
			result, err = moveWords(ctx, tx, w, listID, bulk)
			return err
		}
		if err := lockForEdit(ctx, tx, w.Scope, listID); err != nil {
			return err
		}
		var done []string
		if bulk.Action == domain.BulkDelete {
			if done, err = deleteWords(ctx, tx, w, listID, bulk.WordIDs); err == nil && len(done) > 0 {
				err = touchList(ctx, tx, w, listID)
			}
		} else {
			done, err = resetWords(ctx, tx, w, listID, bulk.WordIDs)
		}
		if err != nil {
			return err
		}
		result = resultOf(bulk.WordIDs, done)
		return nil
	})
	if err != nil {
		return domain.BulkResult{}, err
	}
	return result, nil
}

func resultOf(named, done []string) domain.BulkResult {
	changed := make(map[string]bool, len(done))
	for _, id := range done {
		changed[id] = true
	}
	result := domain.BulkResult{Done: len(done)}
	for _, id := range named {
		if !changed[id] {
			result.Failed = append(result.Failed, domain.BulkFailure{WordID: id, Fault: domain.NotInList})
		}
	}
	return result
}

func resetWords(ctx context.Context, tx pgx.Tx, w domain.Write, listID string, ids []string) ([]string, error) {
	return changedWords(ctx, tx, `WITH named AS (
		  SELECT id, list_id, term FROM app.words WHERE list_id = $5::uuid AND id = ANY($6::uuid[])
		), cleared AS (
		  DELETE FROM app.word_reviews r USING named
		   WHERE r.word_id = named.id AND r.student_id IN `+practisers("$5::uuid", 1)+`
		  RETURNING r.word_id
		), logged AS (`+audited("word.progress_reset", "word", "named", fmt.Sprintf(wordDiff, "named")+`
		    || jsonb_build_object('students', (SELECT count(*) FROM cleared WHERE cleared.word_id = named.id))`, "named")+`)
		SELECT id::text FROM named`, writeArgs(w, listID, ids)...)
}

func moveWords(ctx context.Context, tx pgx.Tx, w domain.Write, listID string, bulk domain.Bulk) (domain.BulkResult, error) {
	lists, err := lockLists(ctx, tx, w.Scope, listID, bulk.TargetListID)
	if err != nil {
		return domain.BulkResult{}, err
	}
	for _, list := range lists {
		if err := list.access.CanEdit(); err != nil {
			return domain.BulkResult{}, err
		}
	}
	if lists[listID].owner != lists[bulk.TargetListID].owner {
		return domain.BulkResult{}, validation.Refuse("targetListId", "Chỉ chuyển được sang danh sách của cùng một người.",
			"Words move only to another list of the same owner.")
	}
	var held []domain.Moved
	has := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT w.id::text, w.term, w.list_id = $1::uuid FROM app.words w
		 WHERE w.list_id = $1::uuid AND w.id = ANY($3::uuid[]) OR w.list_id = $2::uuid`, listID, bulk.TargetListID, bulk.WordIDs)
	if err != nil {
		return domain.BulkResult{}, fmt.Errorf("vocabulary: words to move: %w", err)
	}
	var word domain.Moved
	var source bool
	if _, err := pgx.ForEachRow(rows, []any{&word.ID, &word.Term, &source}, func() error {
		if source {
			held = append(held, word)
		} else {
			has[domain.TermKey(word.Term)] = true
		}
		return nil
	}); err != nil {
		return domain.BulkResult{}, fmt.Errorf("vocabulary: words to move: %w", err)
	}
	moving, failed := domain.PlanMove(bulk.WordIDs, held, has)
	if len(moving) == 0 {
		return domain.BulkResult{Failed: failed}, nil
	}
	if _, err := changedWords(ctx, tx, `WITH placed AS (
		  SELECT w.id, (SELECT coalesce(max(o.ordinal), -1) FROM app.words o WHERE o.list_id = $6::uuid) + row_number() OVER (ORDER BY w.ordinal) AS ordinal
		    FROM app.words w WHERE w.list_id = $5::uuid AND w.id = ANY($7::uuid[])
		), moved AS (
		  UPDATE app.words w SET list_id = $6::uuid, ordinal = placed.ordinal FROM placed WHERE w.id = placed.id
		  RETURNING w.id, w.term
		), logged AS (`+audited("word.moved", "word", "moved",
		`jsonb_build_object('term', moved.term, 'listId', jsonb_build_object('old', $5::uuid, 'new', $6::uuid))`, "moved")+`)
		SELECT id::text FROM moved`, writeArgs(w, listID, bulk.TargetListID, moving)...); err != nil {
		return domain.BulkResult{}, err
	}
	return domain.BulkResult{Done: len(moving), Failed: failed}, touchList(ctx, tx, w, listID, bulk.TargetListID)
}
