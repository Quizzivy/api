package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

// AddClasses takes the list's lock, which a deletion takes too, so a list is
// never given while it is being deleted.
func (p *Postgres) AddClasses(ctx context.Context, w domain.Write, listID string, classIDs []string, settings domain.ClassSettings) (classes []domain.ClassProgress, err error) {
	err = p.InTx(ctx, "vocabulary: add classes", func(tx pgx.Tx) error {
		if _, err := lockList(ctx, tx, w.Scope, listID); err != nil {
			return err
		}
		if err := lockTaught(ctx, tx, w.Scope, classIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH given AS (
			  INSERT INTO app.flashcard_assignments (word_list_id, class_id, new_words_per_day, daily_reminder, assigned_by)
			  SELECT $5::uuid, c.id, $7::smallint, $8::boolean, $1::uuid FROM unnest($6::uuid[]) c(id)
			  ON CONFLICT (word_list_id, class_id) DO NOTHING
			  RETURNING word_list_id AS id, class_id, new_words_per_day, daily_reminder
			) `+audited("word_list.class_added", "word_list", "given",
			`jsonb_build_object('classId', given.class_id, 'newWordsPerDay', given.new_words_per_day, 'dailyReminder', given.daily_reminder)`, "given"),
			writeArgs(w, listID, classIDs, settings.NewWordsPerDay, settings.DailyReminder)...); err != nil {
			return fmt.Errorf("vocabulary: give list: %w", err)
		}
		classes, err = classesOf(ctx, tx, w.Scope, listID, classIDs, w.Now)
		return err
	})
	return classes, err
}

func lockTaught(ctx context.Context, tx pgx.Tx, scope access.Scope, ids []string) error {
	rows, err := tx.Query(ctx, `SELECT c.archived_at IS NOT NULL FROM app.classes c
		 WHERE c.id = ANY($1::uuid[]) AND c.id IN `+visibility.TaughtClassIDs(2)+` ORDER BY c.id FOR SHARE OF c`, ids, opt.String(scope.UserID))
	if err != nil {
		return fmt.Errorf("vocabulary: lock classes: %w", err)
	}
	archived, err := pgx.CollectRows(rows, pgx.RowTo[bool])
	if err != nil {
		return fmt.Errorf("vocabulary: lock classes: %w", err)
	}
	if len(archived) < len(ids) {
		return domain.ErrClassNotFound
	}
	for _, is := range archived {
		if is {
			return domain.ErrClassArchived
		}
	}
	return nil
}

// UpdateClass changes the settings of one of the caller's classes that practise
// the list, and audits each that changed.
func (p *Postgres) UpdateClass(ctx context.Context, w domain.Write, listID, classID string, settings domain.ClassSettings) (class domain.ClassProgress, err error) {
	err = p.InTx(ctx, "vocabulary: update class", func(tx pgx.Tx) error {
		if _, err := lockList(ctx, tx, w.Scope, listID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH changed AS (
			  UPDATE app.flashcard_assignments f
			     SET new_words_per_day = coalesce($8::smallint, f.new_words_per_day), daily_reminder = coalesce($9::boolean, f.daily_reminder)
			    FROM `+practisingClass(7)+`
			   WHERE f.word_list_id = $5::uuid AND f.class_id = $6::uuid AND f.class_id = c.id
			     AND (f.new_words_per_day, f.daily_reminder) IS DISTINCT FROM (coalesce($8::smallint, f.new_words_per_day), coalesce($9::boolean, f.daily_reminder))
			  RETURNING f.word_list_id AS id, f.class_id, old.new_words_per_day AS old_words, new.new_words_per_day AS new_words,
			            old.daily_reminder AS old_reminder, new.daily_reminder AS new_reminder
			) `+audited("word_list.class_updated", "word_list", "changed", `jsonb_build_object('classId', changed.class_id) || `+changedPairs(
			`('newWordsPerDay', to_jsonb(changed.old_words), to_jsonb(changed.new_words)), ('dailyReminder', to_jsonb(changed.old_reminder), to_jsonb(changed.new_reminder))`), "changed"),
			writeArgs(w, listID, classID, opt.String(w.Scope.UserID), settings.NewWordsPerDay, settings.DailyReminder)...); err != nil {
			return fmt.Errorf("vocabulary: update class: %w", err)
		}
		classes, err := classesOf(ctx, tx, w.Scope, listID, []string{classID}, w.Now)
		if err != nil {
			return err
		}
		if len(classes) == 0 {
			return domain.ErrClassNotFound
		}
		class = classes[0]
		return nil
	})
	return class, err
}

// RemoveClass takes the list away from one of the caller's classes that
// practise it.
func (p *Postgres) RemoveClass(ctx context.Context, w domain.Write, listID, classID string) error {
	return p.InTx(ctx, "vocabulary: remove class", func(tx pgx.Tx) error {
		if _, err := lockList(ctx, tx, w.Scope, listID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `WITH taken AS (
			  DELETE FROM app.flashcard_assignments f USING `+practisingClass(7)+`
			   WHERE f.word_list_id = $5::uuid AND f.class_id = $6::uuid AND f.class_id = c.id
			  RETURNING f.word_list_id AS id, f.class_id
			) `+audited("word_list.class_removed", "word_list", "taken", `jsonb_build_object('classId', taken.class_id)`, "taken"),
			writeArgs(w, listID, classID, opt.String(w.Scope.UserID))...)
		if err != nil {
			return fmt.Errorf("vocabulary: remove class: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return domain.ErrClassNotFound
		}
		return nil
	})
}

func practisingClass(user int) string {
	return `(SELECT t.id FROM app.classes t WHERE t.archived_at IS NULL AND t.id IN ` + visibility.TaughtClassIDs(user) + `) c`
}
