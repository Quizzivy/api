package repositories

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/media/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/content"
	"quizzivy/internal/shared/opt"
)

const (
	liveWords   = `app.words w JOIN app.word_lists l ON l.id = w.list_id AND l.deleted_at IS NULL`
	liveLessons = `app.course_lessons x JOIN app.course_units u ON u.id = x.unit_id
	            JOIN app.courses k ON k.id = u.course_id AND k.deleted_at IS NULL`
)

func lessonUses(asset string) string {
	return `x.id IN (SELECT id FROM app.course_lessons WHERE media_asset_id = ` + asset + `
	                  UNION ALL
	                  SELECT lesson_id FROM app.course_lesson_media_references WHERE media_asset_id = ` + asset + `)`
}

var usedByCourseContent = `(EXISTS (SELECT 1 FROM ` + liveWords + ` WHERE w.audio_asset_id = a.id)
	OR EXISTS (SELECT 1 FROM ` + liveLessons + ` WHERE ` + lessonUses("a.id") + `))`

// CourseUses is, for a whole page of assets, the words of word lists and the
// lessons of courses that use each, neither deleted: those of the asset's own
// owner named, and every owner's counted. It is keyed by the asset's canonical
// text; an asset none uses is left out.
func CourseUses(ctx context.Context, q db.Querier, assetIDs []string) (map[string]domain.CourseUses, error) {
	out := map[string]domain.CourseUses{}
	var asset string
	var own bool
	var word domain.WordRef
	rows, err := q.Query(ctx, `
		SELECT a.id::text, l.owner_id = a.owner_id, w.id::text, w.term, l.id::text, l.name
		  FROM app.media_assets a JOIN app.words w ON w.audio_asset_id = a.id
		  JOIN app.word_lists l ON l.id = w.list_id AND l.deleted_at IS NULL
		 WHERE a.id = ANY($1::uuid[])
		 ORDER BY l.name, l.id, w.term, w.id`, assetIDs)
	if err != nil {
		return nil, fmt.Errorf("media: word uses: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&asset, &own, &word.ID, &word.Term, &word.ListID, &word.ListName}, func() error {
		uses := out[asset]
		uses.WordCount++
		if own {
			uses.Words = append(uses.Words, word)
		}
		out[asset] = uses
		return nil
	}); err != nil {
		return nil, fmt.Errorf("media: word uses: %w", err)
	}
	var lesson domain.LessonRef
	rows, err = q.Query(ctx, `
		SELECT a.id::text, k.owner_id = a.owner_id, x.id::text, x.title, k.id::text, k.title
		  FROM app.media_assets a JOIN LATERAL (
		         SELECT id FROM app.course_lessons WHERE media_asset_id = a.id
		          UNION SELECT lesson_id FROM app.course_lesson_media_references WHERE media_asset_id = a.id) used ON true
		  JOIN app.course_lessons x ON x.id = used.id
		  JOIN app.course_units u ON u.id = x.unit_id
		  JOIN app.courses k ON k.id = u.course_id AND k.deleted_at IS NULL
		 WHERE a.id = ANY($1::uuid[])
		 ORDER BY k.title, k.id, x.title, x.id`, assetIDs)
	if err != nil {
		return nil, fmt.Errorf("media: lesson uses: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&asset, &own, &lesson.ID, &lesson.Title, &lesson.CourseID, &lesson.CourseTitle}, func() error {
		uses := out[asset]
		uses.LessonCount++
		if own {
			uses.Lessons = append(uses.Lessons, lesson)
		}
		out[asset] = uses
		return nil
	}); err != nil {
		return nil, fmt.Errorf("media: lesson uses: %w", err)
	}
	return out, nil
}

// CourseUses is the words and lessons that use each asset.
func (s *Postgres) CourseUses(ctx context.Context, assetIDs []string) (map[string]domain.CourseUses, error) {
	return CourseUses(ctx, s.Conn(), assetIDs)
}

func replacementCourseContent(ctx context.Context, tx pgx.Tx, id, owner string) (words, lessons []string, err error) {
	for _, find := range []struct {
		into *[]string
		sql  string
	}{
		{&words, `SELECT w.id::text FROM ` + liveWords + ` WHERE w.audio_asset_id = $1 AND l.owner_id = $2::uuid ORDER BY l.id, w.id FOR UPDATE OF l, w`},
		{&lessons, `SELECT x.id::text FROM ` + liveLessons + ` WHERE ` + lessonUses("$1") + ` AND k.owner_id = $2::uuid ORDER BY k.id, x.id FOR UPDATE OF k, x`},
	} {
		rows, err := tx.Query(ctx, find.sql, id, owner)
		if err != nil {
			return nil, nil, fmt.Errorf("media: words and lessons to replace: %w", err)
		}
		if *find.into, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return nil, nil, fmt.Errorf("media: words and lessons to replace: %w", err)
		}
	}
	return words, lessons, nil
}

func repointCourseContent(ctx context.Context, tx pgx.Tx, in domain.ReplaceInput, newID string, uses editableUses, counts *domain.ReplacementCounts) (err error) {
	if counts.Words, err = repointWords(ctx, tx, in.ID, newID, in.Asset.UploaderID, uses.words); err != nil {
		return err
	}
	counts.Lessons, err = repointLessons(ctx, tx, in.ID, newID, in.Asset.UploaderID, uses.lessons)
	return err
}

func repointWords(ctx context.Context, tx pgx.Tx, old, newID, actorID string, words []string) (int, error) {
	if len(words) == 0 {
		return 0, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE app.words SET audio_asset_id = $2 WHERE id = ANY($3::uuid[]) AND audio_asset_id = $1`, old, newID, words)
	if err != nil {
		return 0, fmt.Errorf("media: repoint words: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.word_lists SET updated_by = $1::uuid
		 WHERE id IN (SELECT list_id FROM app.words WHERE id = ANY($2::uuid[]))`, opt.String(actorID), words); err != nil {
		return 0, fmt.Errorf("media: touch word lists: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func repointLessons(ctx context.Context, tx pgx.Tx, old, newID, actorID string, lessons []string) (int, error) {
	if len(lessons) == 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE app.course_lessons SET media_asset_id = $2 WHERE id = ANY($3::uuid[]) AND media_asset_id = $1`, old, newID, lessons); err != nil {
		return 0, fmt.Errorf("media: repoint lessons: %w", err)
	}
	if err := repointLessonBodies(ctx, tx, old, newID, lessons); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE app.courses SET updated_by = $1::uuid
		 WHERE id IN (SELECT u.course_id FROM app.course_units u JOIN app.course_lessons x ON x.unit_id = u.id WHERE x.id = ANY($2::uuid[]))`,
		opt.String(actorID), lessons); err != nil {
		return 0, fmt.Errorf("media: touch courses: %w", err)
	}
	return len(lessons), nil
}

type lessonBody struct {
	ID   string
	Body json.RawMessage
}

func repointLessonBodies(ctx context.Context, tx pgx.Tx, old, newID string, lessons []string) error {
	rows, err := tx.Query(ctx, `SELECT x.id::text, x.body FROM app.course_lessons x JOIN app.course_lesson_media_references r ON r.lesson_id = x.id
		 WHERE x.id = ANY($2::uuid[]) AND r.media_asset_id = $1 AND x.body IS NOT NULL ORDER BY x.id`, old, lessons)
	if err != nil {
		return fmt.Errorf("media: lesson bodies: %w", err)
	}
	bodies, err := pgx.CollectRows(rows, pgx.RowToStructByPos[lessonBody])
	if err != nil {
		return fmt.Errorf("media: lesson bodies: %w", err)
	}
	for _, lesson := range bodies {
		body, err := rebindProse(content.ParseMaterial, lesson.Body, old, newID)
		if err != nil {
			return fmt.Errorf("media: lesson %s: %w", lesson.ID, err)
		}
		if _, err := tx.Exec(ctx, `UPDATE app.course_lessons SET body = $2 WHERE id = $1`, lesson.ID, body); err != nil {
			return fmt.Errorf("media: repoint a lesson's body: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE app.course_lesson_media_references SET media_asset_id = $2 WHERE lesson_id = ANY($3::uuid[]) AND media_asset_id = $1`, old, newID, lessons); err != nil {
		return fmt.Errorf("media: repoint what bodies show: %w", err)
	}
	return nil
}
