package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

// Postgres is the vocabulary module's domain.Repository.
type Postgres struct {
	db.Repository
	files Files
}

// Files holds a file still while a word is given it as its recording.
type Files interface {
	// Lock takes the file's row until tx ends, so the file cannot be deleted
	// before the word names it. A file that is missing, deleted or no longer
	// stored is domain.ErrRecordingNotFound.
	Lock(ctx context.Context, tx pgx.Tx, assetID string) error
}

// NewPostgres builds the repository over dbx. Until WithFiles no word can be
// given a recording.
func NewPostgres(dbx db.Context) *Postgres { return &Postgres{Repository: db.NewRepository(dbx)} }

// WithFiles lets a word be given a recording that files can lock.
func (p *Postgres) WithFiles(files Files) *Postgres {
	p.files = files
	return p
}

func (p *Postgres) lockRecording(ctx context.Context, tx pgx.Tx, fields domain.WordFields) error {
	if fields.AudioAssetID == nil || *fields.AudioAssetID == "" {
		return nil
	}
	if p.files == nil {
		return domain.ErrRecordingNotFound
	}
	return p.files.Lock(ctx, tx, *fields.AudioAssetID)
}

var _ domain.Repository = (*Postgres)(nil)

const (
	personName = `coalesce(nullif(u.display_name, ''), u.full_name)`
	known      = `(r.interval_days >= 7 AND r.last_grade > 1)`
)

func givenClasses(list string, user int) string {
	return fmt.Sprintf(`app.flashcard_assignments f
	  JOIN app.classes c ON c.id = f.class_id AND c.id IN %s AND f.word_list_id = %s`, visibility.TaughtClassIDs(user), list)
}

func practisingClasses(list string, user int) string {
	return givenClasses(list, user) + ` AND c.archived_at IS NULL`
}

func joinedMembers(class string) string {
	return `app.class_members m ON m.class_id = ` + class + `
	  JOIN app.users u ON u.id = m.user_id AND u.disabled_at IS NULL AND ` + visibility.StudentLike("u")
}

func practisers(list string, user int) string {
	return `(SELECT DISTINCT u.id FROM ` + practisingClasses(list, user) + ` JOIN ` + joinedMembers("c.id") + `)`
}

func matches(column string, placeholder int) string {
	return fmt.Sprintf(`app.immutable_unaccent(lower(%s)) LIKE '%%' || app.immutable_unaccent(lower($%d)) || '%%'`, column, placeholder)
}

func touchList(ctx context.Context, tx pgx.Tx, w domain.Write, ids ...string) error {
	if _, err := tx.Exec(ctx, `UPDATE app.word_lists SET updated_by = $1::uuid WHERE id = ANY($2::uuid[])`, w.ID, ids); err != nil {
		return fmt.Errorf("vocabulary: touch list: %w", err)
	}
	return nil
}

type lockedList struct {
	owner  string
	access domain.Access
}

func lockLists(ctx context.Context, tx pgx.Tx, scope access.Scope, ids ...string) (map[string]lockedList, error) {
	rows, err := tx.Query(ctx, `SELECT l.id::text, l.owner_id::text, `+visibility.WordListAccess("l", 2, 3)+` FROM app.word_lists l
		 WHERE l.id = ANY($1::uuid[]) AND l.deleted_at IS NULL AND `+visibility.WordListAccess("l", 2, 3)+` IS NOT NULL
		 ORDER BY l.id FOR UPDATE OF l`, ids, scope.All, opt.String(scope.UserID))
	if err != nil {
		return nil, fmt.Errorf("vocabulary: lock lists: %w", err)
	}
	out := make(map[string]lockedList, len(ids))
	var id string
	var list lockedList
	if _, err := pgx.ForEachRow(rows, []any{&id, &list.owner, &list.access}, func() error { out[id] = list; return nil }); err != nil {
		return nil, fmt.Errorf("vocabulary: lock lists: %w", err)
	}
	for _, id := range ids {
		if _, ok := out[id]; !ok {
			return nil, domain.ErrListNotFound
		}
	}
	return out, nil
}

func lockList(ctx context.Context, tx pgx.Tx, scope access.Scope, id string) (lockedList, error) {
	lists, err := lockLists(ctx, tx, scope, id)
	return lists[id], err
}

func lockForEdit(ctx context.Context, tx pgx.Tx, scope access.Scope, id string) error {
	list, err := lockList(ctx, tx, scope, id)
	if err != nil {
		return err
	}
	return list.access.CanEdit()
}

func wordRefusal(err error) error {
	if db.IsUniqueViolation(err, "words_list_term_key") {
		return domain.ErrWordExists
	}
	if constraint, ok := db.ForeignKeyViolation(err); ok && constraint == "words_audio_fkey" || db.IsCheckViolation(err, "media_assets_purged_binding") {
		return domain.ErrRecordingNotFound
	}
	return err
}

func notFoundAs(err, as error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return as
	}
	return err
}
