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
	defaultLists = 24
	maxPageSize  = 100
)

func listColumns(all, user int) string {
	return `l.id::text, l.owner_id::text, ` + personName + `, l.name, coalesce(l.level, ''), coalesce(l.description, ''),
	       ` + visibility.WordListAccess("l", all, user) + `, (SELECT count(*) FROM app.words w WHERE w.list_id = l.id),
	       CASE WHEN ` + visibility.WordListAccess("l", all, user) + ` = 'owner' THEN (SELECT count(*) FROM app.content_shares g WHERE g.word_list_id = l.id) ELSE 0 END,
	       l.created_at, l.updated_at
	  FROM app.word_lists l JOIN app.users u ON u.id = l.owner_id`
}

func scanList(row pgx.Row) (domain.List, error) {
	var list domain.List
	return list, row.Scan(&list.ID, &list.OwnerID, &list.OwnerName, &list.Name, &list.Level, &list.Description,
		&list.Access, &list.WordCount, &list.SharedWith, &list.CreatedAt, &list.UpdatedAt)
}

// Lists returns a page of the caller's own live lists, most recently changed
// first.
func (p *Postgres) Lists(ctx context.Context, filter domain.ListFilter) ([]domain.ListCard, paging.Page, error) {
	number, size, offset := paging.Clamp(filter.Page, filter.Limit, defaultLists, maxPageSize)
	page := paging.Page{Number: number, Size: size}
	owned := ` WHERE l.owner_id = $1::uuid AND l.deleted_at IS NULL AND ($2 = '' OR ` + matches("l.name", 2) + `)`
	args := []any{opt.String(filter.UserID), db.EscapeLike(filter.Query)}
	var err error
	if page.Total, err = db.Count(ctx, p, `SELECT count(*) FROM app.word_lists l`+owned, args...); err != nil {
		return nil, page, fmt.Errorf("vocabulary: count lists: %w", err)
	}
	cards, err := db.QueryMany(ctx, p, `SELECT `+listColumns(5, 1)+owned+` ORDER BY l.updated_at DESC, l.id DESC LIMIT $3 OFFSET $4`,
		append(args, size, offset, false), func(rows pgx.Rows) (domain.ListCard, error) {
			list, err := scanList(rows)
			return domain.ListCard{List: list}, err
		})
	if err != nil {
		return nil, page, fmt.Errorf("vocabulary: lists: %w", err)
	}
	return cards, page, p.fillCards(ctx, filter, cards)
}

func (p *Postgres) fillCards(ctx context.Context, filter domain.ListFilter, cards []domain.ListCard) error {
	ids := make([]string, len(cards))
	at := make(map[string]*domain.ListCard, len(cards))
	for i := range cards {
		ids[i] = cards[i].ID
		at[cards[i].ID] = &cards[i]
	}
	var list string
	var class domain.Use
	rows, err := p.Query(ctx, `SELECT f.word_list_id::text, c.id::text, c.name FROM `+practisingClasses("f.word_list_id", 1)+`
		 WHERE f.word_list_id = ANY($2::uuid[]) ORDER BY c.name, c.id`, filter.UserID, ids)
	if err != nil {
		return fmt.Errorf("vocabulary: classes of lists: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&list, &class.ID, &class.Name}, func() error {
		at[list].Classes = append(at[list].Classes, class)
		return nil
	}); err != nil {
		return fmt.Errorf("vocabulary: classes of lists: %w", err)
	}
	if !filter.Figures {
		return nil
	}
	var students, knows int
	rows, err = p.Query(ctx, `SELECT l.id::text, (SELECT count(*) FROM `+practisers("l.id", 1)+` s),
		       (SELECT count(*) FROM app.words w JOIN app.word_reviews r ON r.word_id = w.id AND `+known+`
		         WHERE w.list_id = l.id AND r.student_id IN `+practisers("l.id", 1)+`)
		  FROM unnest($2::uuid[]) l(id)`, filter.UserID, ids)
	if err != nil {
		return fmt.Errorf("vocabulary: figures of lists: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&list, &students, &knows}, func() error {
		at[list].MasteredPercent = domain.AverageKnown(knows, students, at[list].WordCount)
		return nil
	}); err != nil {
		return fmt.Errorf("vocabulary: figures of lists: %w", err)
	}
	return nil
}

// List returns a live list the scope can read.
func (p *Postgres) List(ctx context.Context, scope access.Scope, id string) (domain.List, error) {
	return getList(ctx, p, scope, id)
}

func getList(ctx context.Context, q db.Querier, scope access.Scope, id string) (domain.List, error) {
	list, err := scanList(q.QueryRow(ctx, `SELECT `+listColumns(2, 3)+` WHERE l.id = $1::uuid AND l.deleted_at IS NULL
		 AND `+visibility.WordListAccess("l", 2, 3)+` IS NOT NULL`, id, scope.All, opt.String(scope.UserID)))
	if err != nil {
		return domain.List{}, fmt.Errorf("vocabulary: list: %w", notFoundAs(err, domain.ErrListNotFound))
	}
	return list, nil
}

// CreateList makes an empty list owned by the actor.
func (p *Postgres) CreateList(ctx context.Context, w domain.Write, fields domain.ListFields) (list domain.List, err error) {
	err = p.InTx(ctx, "vocabulary: create list", func(tx pgx.Tx) error {
		id, err := insertList(ctx, tx, w, fields)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, audited("word_list.created", "word_list", "l", "jsonb_build_object('name', l.name)",
			"app.word_lists l WHERE l.id = $5::uuid"), writeArgs(w, id)...); err != nil {
			return fmt.Errorf("vocabulary: audit list: %w", err)
		}
		list, err = getList(ctx, tx, w.Scope, id)
		return err
	})
	return list, err
}

func insertList(ctx context.Context, tx pgx.Tx, w domain.Write, fields domain.ListFields) (id string, err error) {
	err = tx.QueryRow(ctx, `INSERT INTO app.word_lists (owner_id, name, level, description, created_by, updated_by)
		 VALUES ($1::uuid, $2, nullif($3, ''), nullif($4, ''), $1::uuid, $1::uuid) RETURNING id::text`,
		w.ID, *fields.Name, opt.Deref(fields.Level), opt.Deref(fields.Description)).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("vocabulary: insert list: %w", err)
	}
	return id, nil
}

// UpdateList changes the list for its owner or an edit grantee, and audits each
// field that changed. A change that leaves it as it is writes nothing.
func (p *Postgres) UpdateList(ctx context.Context, w domain.Write, id string, fields domain.ListFields) (list domain.List, err error) {
	err = p.InTx(ctx, "vocabulary: update list", func(tx pgx.Tx) error {
		if err := lockForEdit(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH wanted AS (
			  SELECT l.id, coalesce($6, l.name) AS name,
			         CASE WHEN $7::text IS NULL THEN l.level ELSE nullif($7, '') END AS level,
			         CASE WHEN $8::text IS NULL THEN l.description ELSE nullif($8, '') END AS description
			    FROM app.word_lists l WHERE l.id = $5::uuid
			), changed AS (
			  UPDATE app.word_lists l SET name = wanted.name, level = wanted.level, description = wanted.description, updated_by = $1::uuid
			    FROM wanted
			   WHERE l.id = wanted.id AND (l.name, l.level, l.description) IS DISTINCT FROM (wanted.name, wanted.level, wanted.description)
			  RETURNING l.id, old.name AS old_name, new.name AS new_name, old.level AS old_level, new.level AS new_level,
			            old.description AS old_description, new.description AS new_description
			) `+audited("word_list.updated", "word_list", "changed", changedPairs(`('name', changed.old_name, changed.new_name),
			   ('level', changed.old_level, changed.new_level), ('description', changed.old_description, changed.new_description)`), "changed"),
			writeArgs(w, id, fields.Name, fields.Level, fields.Description)...); err != nil {
			return fmt.Errorf("vocabulary: update list: %w", err)
		}
		list, err = getList(ctx, tx, w.Scope, id)
		return err
	})
	return list, err
}

// DeleteList soft-deletes the list for its owner. An archived class does not
// practise, so it stops no deletion and loses the list with it.
func (p *Postgres) DeleteList(ctx context.Context, w domain.Write, id string) error {
	return p.InTx(ctx, "vocabulary: delete list", func(tx pgx.Tx) error {
		list, err := lockList(ctx, tx, w.Scope, id)
		if err != nil {
			return err
		}
		if err := list.access.CanDelete(); err != nil {
			return err
		}
		if err := listUses(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `WITH deleted AS (
			  UPDATE app.word_lists SET deleted_at = $2, updated_by = $1::uuid WHERE id = $5::uuid RETURNING id, name
			), dropped AS (
			  DELETE FROM app.flashcard_assignments WHERE word_list_id = $5::uuid
			) `+audited("word_list.deleted", "word_list", "deleted", "jsonb_build_object('name', deleted.name)", "deleted"),
			writeArgs(w, id)...); err != nil {
			return fmt.Errorf("vocabulary: delete list: %w", err)
		}
		return nil
	})
}

func listUses(ctx context.Context, tx pgx.Tx, scope access.Scope, id string) error {
	rows, err := tx.Query(ctx, `
		SELECT true, c.id::text, c.name AS name, $2::boolean OR c.teacher_id IS NOT DISTINCT FROM $3::uuid
		  FROM app.flashcard_assignments f JOIN app.classes c ON c.id = f.class_id
		 WHERE f.word_list_id = $1::uuid AND c.archived_at IS NULL
		UNION ALL
		SELECT false, n.id::text, n.title, $2::boolean OR k.owner_id IS NOT DISTINCT FROM $3::uuid
		  FROM app.course_lessons n JOIN app.course_units t ON t.id = n.unit_id
		  JOIN app.courses k ON k.id = t.course_id AND k.deleted_at IS NULL
		 WHERE n.word_list_id = $1::uuid
		 ORDER BY name`, id, scope.All, opt.String(scope.UserID))
	if err != nil {
		return fmt.Errorf("vocabulary: uses of list: %w", err)
	}
	var inUse domain.InUseError
	var isClass, readable bool
	var use domain.Use
	tag, err := pgx.ForEachRow(rows, []any{&isClass, &use.ID, &use.Name, &readable}, func() error {
		switch {
		case !readable:
			inUse.Others++
		case isClass:
			inUse.Classes = append(inUse.Classes, use)
		default:
			inUse.Lessons = append(inUse.Lessons, use)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("vocabulary: uses of list: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return &inUse
	}
	return nil
}

// CopyList holds the source still, so every recording its words name stays in
// the library until the copy names it too.
func (p *Postgres) CopyList(ctx context.Context, w domain.Write, id string) (list domain.List, err error) {
	err = p.InTx(ctx, "vocabulary: copy list", func(tx pgx.Tx) error {
		var copied string
		err := tx.QueryRow(ctx, `WITH source AS (
			  SELECT l.name, l.level, l.description FROM app.word_lists l
			   WHERE l.id = $1::uuid AND l.deleted_at IS NULL AND `+visibility.WordListAccess("l", 2, 3)+` IS NOT NULL FOR SHARE OF l
			)
			INSERT INTO app.word_lists (owner_id, name, level, description, created_by, updated_by)
			SELECT $4::uuid, name, level, description, $4::uuid, $4::uuid FROM source RETURNING id::text`,
			id, w.Scope.All, opt.String(w.Scope.UserID), w.ID).Scan(&copied)
		if err != nil {
			return fmt.Errorf("vocabulary: copy list: %w", notFoundAs(err, domain.ErrListNotFound))
		}
		if _, err := tx.Exec(ctx, `INSERT INTO app.words (list_id, ordinal, term, part_of_speech, meaning, example, audio_asset_id, audio_asset_kind)
			 SELECT $2::uuid, w.ordinal, w.term, w.part_of_speech, w.meaning, w.example, w.audio_asset_id, w.audio_asset_kind
			   FROM app.words w WHERE w.list_id = $1::uuid`, id, copied); err != nil {
			return fmt.Errorf("vocabulary: copy words: %w", err)
		}
		for _, entry := range []struct{ action, diff string }{
			{"word_list.created", "jsonb_build_object('name', l.name)"},
			{"share.copied", "jsonb_build_object('sourceId', $6::text)"},
		} {
			if _, err := tx.Exec(ctx, audited(entry.action, "word_list", "l", entry.diff,
				"app.word_lists l WHERE l.id = $5::uuid AND $6::text IS NOT NULL"), writeArgs(w, copied, id)...); err != nil {
				return fmt.Errorf("vocabulary: audit copy: %w", err)
			}
		}
		list, err = getList(ctx, tx, access.Scope{UserID: w.ID}, copied)
		return err
	})
	return list, err
}
