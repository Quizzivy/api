package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/paging"
	"quizzivy/internal/shared/visibility"
)

const (
	defaultWords = 10
	wordColumns  = `w.id::text, w.term, coalesce(w.part_of_speech, ''), coalesce(w.meaning, ''), coalesce(w.example, ''), coalesce(w.audio_asset_id::text, '')`
	wordDiff     = `jsonb_build_object('listId', %[1]s.list_id, 'term', %[1]s.term)`
)

func scanWord(row pgx.Row) (domain.Word, error) {
	var word domain.Word
	return word, row.Scan(&word.ID, &word.Term, &word.PartOfSpeech, &word.Meaning, &word.Example, &word.AudioAssetID)
}

// Words returns a page of the list's words in its order. domain.WordTally alone
// decides a word's band, so a band's page and its count read the tallies of the
// whole list.
func (p *Postgres) Words(ctx context.Context, scope access.Scope, filter domain.WordFilter) ([]domain.WordRow, paging.Page, error) {
	number, size, offset := paging.Clamp(filter.Page, filter.Limit, defaultWords, maxPageSize)
	page := paging.Page{Number: number, Size: size}
	if _, err := getList(ctx, p, scope, filter.ListID); err != nil {
		return nil, page, err
	}
	viewer := ""
	if filter.Figures {
		viewer = scope.UserID
	}
	tallies, err := p.tallies(ctx, practice{listID: filter.ListID, viewer: viewer, query: filter.Query})
	if err != nil {
		return nil, page, err
	}
	matching := tallies[:0]
	for _, word := range tallies {
		if filter.Band == "" || word.tally != nil && word.tally.Band() == filter.Band {
			matching = append(matching, word)
		}
	}
	page.Total = len(matching)
	shown := matching[min(offset, page.Total):min(offset+size, page.Total)]
	rows := make([]domain.WordRow, 0, len(shown))
	ids := make([]string, len(shown))
	for i, word := range shown {
		ids[i] = word.id
	}
	words, err := db.QueryMany(ctx, p, `SELECT `+wordColumns+` FROM app.words w WHERE w.id = ANY($1::uuid[])`, []any{ids},
		func(rows pgx.Rows) (domain.Word, error) { return scanWord(rows) })
	if err != nil {
		return nil, page, fmt.Errorf("vocabulary: words: %w", err)
	}
	byID := make(map[string]domain.Word, len(words))
	for _, word := range words {
		byID[word.ID] = word
	}
	for _, word := range shown {
		if found, ok := byID[word.id]; ok {
			rows = append(rows, domain.WordRow{Word: found, Tally: word.tally})
		}
	}
	return rows, page, nil
}

func roomForOne(ctx context.Context, tx pgx.Tx, listID string) error {
	held, err := db.Count(ctx, tx, `SELECT count(*) FROM app.words WHERE list_id = $1::uuid`, listID)
	if err != nil {
		return fmt.Errorf("vocabulary: count words: %w", err)
	}
	return domain.Capacity(held, 1)
}

// AddWord puts a word at the end of the list, for its owner or an edit grantee.
func (p *Postgres) AddWord(ctx context.Context, w domain.Write, listID string, fields domain.WordFields) (word domain.Word, err error) {
	err = p.InTx(ctx, "vocabulary: add word", func(tx pgx.Tx) error {
		if err := lockForEdit(ctx, tx, w.Scope, listID); err != nil {
			return err
		}
		if err := roomForOne(ctx, tx, listID); err != nil {
			return err
		}
		if err := p.lockRecording(ctx, tx, fields); err != nil {
			return err
		}
		word = domain.Word{WordText: domain.WordText{Term: *fields.Term}}
		for _, set := range []struct{ to, from *string }{
			{(*string)(&word.PartOfSpeech), fields.PartOfSpeech}, {&word.Meaning, fields.Meaning},
			{&word.Example, fields.Example}, {&word.AudioAssetID, fields.AudioAssetID},
		} {
			if set.from != nil {
				*set.to = *set.from
			}
		}
		err = tx.QueryRow(ctx, `WITH added AS (
			  INSERT INTO app.words (list_id, ordinal, term, part_of_speech, meaning, example, audio_asset_id, audio_asset_kind)
			  SELECT $5::uuid, (SELECT coalesce(max(o.ordinal), -1) + 1 FROM app.words o WHERE o.list_id = $5::uuid),
			         $6, nullif($7, ''), nullif($8, ''), nullif($9, ''), nullif($10, '')::uuid, CASE WHEN $10 <> '' THEN 'audio'::app.media_kind END
			  RETURNING id, list_id, term
			), logged AS (`+audited("word.created", "word", "added", fmt.Sprintf(wordDiff, "added"), "added")+`)
			SELECT id::text FROM added`,
			writeArgs(w, listID, word.Term, string(word.PartOfSpeech), word.Meaning, word.Example, word.AudioAssetID)...).Scan(&word.ID)
		if err != nil {
			return fmt.Errorf("vocabulary: add word: %w", wordRefusal(err))
		}
		return touchList(ctx, tx, w, listID)
	})
	if err != nil {
		return domain.Word{}, err
	}
	return word, nil
}

func lockWord(ctx context.Context, tx pgx.Tx, w domain.Write, id string) (listID string, err error) {
	var granted domain.Access
	err = tx.QueryRow(ctx, `SELECT l.id::text, `+visibility.WordListAccess("l", 2, 3)+`
		  FROM app.words w JOIN app.word_lists l ON l.id = w.list_id AND l.deleted_at IS NULL
		 WHERE w.id = $1::uuid AND `+visibility.WordListAccess("l", 2, 3)+` IS NOT NULL
		   FOR UPDATE OF l, w`, id, w.Scope.All, opt.String(w.Scope.UserID)).Scan(&listID, &granted)
	if err != nil {
		return "", fmt.Errorf("vocabulary: lock word: %w", notFoundAs(err, domain.ErrWordNotFound))
	}
	return listID, granted.CanEdit()
}

// UpdateWord changes the word for its list's owner or an edit grantee, and
// audits each field that changed. A change that leaves it as it is writes
// nothing.
func (p *Postgres) UpdateWord(ctx context.Context, w domain.Write, id string, fields domain.WordFields) (word domain.Word, err error) {
	err = p.InTx(ctx, "vocabulary: update word", func(tx pgx.Tx) error {
		listID, err := lockWord(ctx, tx, w, id)
		if err != nil {
			return err
		}
		if err := p.lockRecording(ctx, tx, fields); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `WITH wanted AS (
			  SELECT w.id, coalesce($6, w.term) AS term,
			         CASE WHEN $7::text IS NULL THEN w.part_of_speech ELSE nullif($7, '') END AS part,
			         CASE WHEN $8::text IS NULL THEN w.meaning ELSE nullif($8, '') END AS meaning,
			         CASE WHEN $9::text IS NULL THEN w.example ELSE nullif($9, '') END AS example,
			         CASE WHEN $10::text IS NULL THEN w.audio_asset_id ELSE nullif($10, '')::uuid END AS audio
			    FROM app.words w WHERE w.id = $5::uuid
			), changed AS (
			  UPDATE app.words w
			     SET term = wanted.term, part_of_speech = wanted.part, meaning = wanted.meaning, example = wanted.example,
			         audio_asset_id = wanted.audio, audio_asset_kind = CASE WHEN wanted.audio IS NOT NULL THEN 'audio'::app.media_kind END
			    FROM wanted
			   WHERE w.id = wanted.id AND (w.term, w.part_of_speech, w.meaning, w.example, w.audio_asset_id)
			         IS DISTINCT FROM (wanted.term, wanted.part, wanted.meaning, wanted.example, wanted.audio)
			  RETURNING w.id, w.list_id, old.term AS old_term, new.term AS new_term, old.part_of_speech AS old_part, new.part_of_speech AS new_part,
			            old.meaning AS old_meaning, new.meaning AS new_meaning, old.example AS old_example, new.example AS new_example,
			            old.audio_asset_id::text AS old_audio, new.audio_asset_id::text AS new_audio
			) `+audited("word.updated", "word", "changed", `jsonb_build_object('listId', changed.list_id) || `+changedPairs(
			`('term', changed.old_term, changed.new_term), ('partOfSpeech', changed.old_part, changed.new_part),
			   ('meaning', changed.old_meaning, changed.new_meaning), ('example', changed.old_example, changed.new_example),
			   ('audioAssetId', changed.old_audio, changed.new_audio)`), "changed"),
			writeArgs(w, id, fields.Term, fields.PartOfSpeech, fields.Meaning, fields.Example, fields.AudioAssetID)...)
		if err != nil {
			return fmt.Errorf("vocabulary: update word: %w", wordRefusal(err))
		}
		if tag.RowsAffected() > 0 {
			if err := touchList(ctx, tx, w, listID); err != nil {
				return err
			}
		}
		if word, err = scanWord(tx.QueryRow(ctx, `SELECT `+wordColumns+` FROM app.words w WHERE w.id = $1::uuid`, id)); err != nil {
			return fmt.Errorf("vocabulary: updated word: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Word{}, err
	}
	return word, nil
}

// DeleteWord removes the word, and what students know of it, for its list's
// owner or an edit grantee.
func (p *Postgres) DeleteWord(ctx context.Context, w domain.Write, id string) error {
	return p.InTx(ctx, "vocabulary: delete word", func(tx pgx.Tx) error {
		listID, err := lockWord(ctx, tx, w, id)
		if err != nil {
			return err
		}
		if _, err := deleteWords(ctx, tx, w, listID, []string{id}); err != nil {
			return err
		}
		return touchList(ctx, tx, w, listID)
	})
}

func deleteWords(ctx context.Context, tx pgx.Tx, w domain.Write, listID string, ids []string) ([]string, error) {
	return changedWords(ctx, tx, `WITH deleted AS (
		  DELETE FROM app.words WHERE list_id = $5::uuid AND id = ANY($6::uuid[]) RETURNING id, list_id, term
		), logged AS (`+audited("word.deleted", "word", "deleted", fmt.Sprintf(wordDiff, "deleted"), "deleted")+`)
		SELECT id::text FROM deleted`, writeArgs(w, listID, ids)...)
}

func changedWords(ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]string, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("vocabulary: change words: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("vocabulary: change words: %w", err)
	}
	return ids, nil
}
