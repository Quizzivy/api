package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
)

// ImportWords adds the sheet's words to the end of the list, for its owner or
// an edit grantee.
func (p *Postgres) ImportWords(ctx context.Context, w domain.Write, listID string, sheet []domain.SheetRow, preview bool) (done domain.Imported, err error) {
	done.ListID = listID
	err = p.InTx(ctx, "vocabulary: import words", func(tx pgx.Tx) error {
		if err := openForImport(ctx, tx, w, listID, preview); err != nil {
			return err
		}
		has, err := termsOf(ctx, tx, listID)
		if err != nil {
			return err
		}
		done.Import = domain.PlanImport(sheet, has)
		if err := domain.Capacity(len(has), len(done.Words)); err != nil {
			return err
		}
		if preview || len(done.Words) == 0 {
			return nil
		}
		if err := insertWords(ctx, tx, w, listID, done.Import); err != nil {
			return err
		}
		return touchList(ctx, tx, w, listID)
	})
	if err != nil {
		return domain.Imported{}, err
	}
	return done, nil
}

func openForImport(ctx context.Context, tx pgx.Tx, w domain.Write, listID string, preview bool) error {
	if !preview {
		return lockForEdit(ctx, tx, w.Scope, listID)
	}
	list, err := getList(ctx, tx, w.Scope, listID)
	if err != nil {
		return err
	}
	return list.Access.CanEdit()
}

func termsOf(ctx context.Context, tx pgx.Tx, listID string) (map[string]bool, error) {
	has := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT term FROM app.words WHERE list_id = $1::uuid`, listID)
	if err != nil {
		return nil, fmt.Errorf("vocabulary: terms: %w", err)
	}
	var term string
	if _, err := pgx.ForEachRow(rows, []any{&term}, func() error { has[domain.TermKey(term)] = true; return nil }); err != nil {
		return nil, fmt.Errorf("vocabulary: terms: %w", err)
	}
	return has, nil
}

// ImportNewList makes a list owned by the actor that holds the sheet's words.
func (p *Postgres) ImportNewList(ctx context.Context, w domain.Write, fields domain.ListFields, sheet []domain.SheetRow, preview bool) (domain.Imported, error) {
	done := domain.Imported{Import: domain.PlanImport(sheet, nil)}
	if preview || len(done.Words) == 0 {
		return done, nil
	}
	err := p.InTx(ctx, "vocabulary: import list", func(tx pgx.Tx) (err error) {
		if done.ListID, err = insertList(ctx, tx, w, fields); err != nil {
			return err
		}
		return insertWords(ctx, tx, w, done.ListID, done.Import)
	})
	if err != nil {
		return domain.Imported{}, err
	}
	return done, nil
}

func insertWords(ctx context.Context, tx pgx.Tx, w domain.Write, listID string, plan domain.Import) error {
	columns := make([][]string, 4)
	for _, word := range plan.Words {
		for i, text := range []string{word.Term, string(word.PartOfSpeech), word.Meaning, word.Example} {
			columns[i] = append(columns[i], text)
		}
	}
	if _, err := tx.Exec(ctx, `WITH added AS (
		  INSERT INTO app.words (list_id, ordinal, term, part_of_speech, meaning, example)
		  SELECT $5::uuid, (SELECT coalesce(max(o.ordinal), -1) FROM app.words o WHERE o.list_id = $5::uuid) + t.n,
		         t.term, nullif(t.part, ''), nullif(t.meaning, ''), nullif(t.example, '')
		    FROM unnest($6::text[], $7::text[], $8::text[], $9::text[]) WITH ORDINALITY t(term, part, meaning, example, n)
		) `+audited("word_list.imported", "word_list", "l",
		`jsonb_build_object('name', l.name, 'added', $10::int, 'skipped', $11::int, 'rejected', $12::int)`, "app.word_lists l WHERE l.id = $5::uuid"),
		writeArgs(w, listID, columns[0], columns[1], columns[2], columns[3], len(plan.Words), plan.Skipped, plan.Rejected)...); err != nil {
		return fmt.Errorf("vocabulary: insert words: %w", wordRefusal(err))
	}
	return nil
}
