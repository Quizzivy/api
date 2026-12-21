package repositories

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/visibility"
)

var errCopiesUnavailable = errors.New("courses: copies unavailable")

// CopyCourse holds the source still first, so what its lessons name stays until
// the copy names it too, then copies the word lists and the tests in id order.
func (p *Postgres) CopyCourse(ctx context.Context, w domain.Write, id string) (course domain.Course, err error) {
	if p.copies == nil {
		return domain.Course{}, errCopiesUnavailable
	}
	err = p.InTx(ctx, "courses: copy course", func(tx pgx.Tx) error {
		copied, title, err := copyCourseRow(ctx, tx, w, id)
		if err != nil {
			return err
		}
		used, err := p.copyUsed(ctx, tx, w, id)
		if err != nil {
			return err
		}
		if err := copyUnits(ctx, tx, w, id, copied, used); err != nil {
			return err
		}
		if err := record(ctx, tx, w, "course.created", "course", copied, map[string]any{titleField: title}); err != nil {
			return err
		}
		if err := record(ctx, tx, w, "share.copied", "course", copied, map[string]any{"sourceId": id}); err != nil {
			return err
		}
		course, err = getCourse(ctx, tx, access.Scope{UserID: w.ID}, copied)
		return err
	})
	return course, err
}

func copyCourseRow(ctx context.Context, tx pgx.Tx, w domain.Write, id string) (copied, title string, err error) {
	err = tx.QueryRow(ctx, `WITH source AS (
		  SELECT k.title, k.level, k.description FROM app.courses k
		   WHERE k.id = $1::uuid AND k.deleted_at IS NULL AND `+visibility.CourseAccess("k", 2, 3)+` IS NOT NULL FOR SHARE OF k
		)
		INSERT INTO app.courses (owner_id, title, level, description, created_by, updated_by)
		SELECT $4::uuid, title, level, description, $4::uuid, $4::uuid FROM source RETURNING id::text, title`,
		id, w.Scope.All, opt.String(w.Scope.UserID), w.ID).Scan(&copied, &title)
	if err != nil {
		return "", "", fmt.Errorf("courses: copy course: %w", notFoundAs(err, domain.ErrCourseNotFound))
	}
	return copied, title, nil
}

type usedCopies struct{ from, to []string }

func (p *Postgres) copyUsed(ctx context.Context, tx pgx.Tx, w domain.Write, id string) (usedCopies, error) {
	var used usedCopies
	type source struct {
		id     string
		isList bool
	}
	sources, err := db.QueryMany(ctx, tx, `
		SELECT DISTINCT coalesce(wl.id, t.id) AS id, wl.id IS NOT NULL AS is_list
		  FROM app.course_lessons l
		  JOIN app.course_units u ON u.id = l.unit_id AND u.course_id = $1::uuid
		  LEFT JOIN app.word_lists wl ON wl.id = l.word_list_id AND wl.deleted_at IS NULL
		  LEFT JOIN app.tests t ON t.id = l.test_id AND t.deleted_at IS NULL
		 WHERE coalesce(wl.id, t.id) IS NOT NULL
		 ORDER BY is_list DESC, id`, []any{id}, func(rows pgx.Rows) (source, error) {
		var s source
		return s, rows.Scan(&s.id, &s.isList)
	})
	if err != nil {
		return used, fmt.Errorf("courses: what the lessons use: %w", err)
	}
	for _, s := range sources {
		take := p.copies.Test
		if s.isList {
			take = p.copies.WordList
		}
		copied, err := take(ctx, tx, w, s.id)
		if err != nil {
			return used, fmt.Errorf("courses: copy what a lesson uses: %w", err)
		}
		used.from, used.to = append(used.from, s.id), append(used.to, copied)
	}
	return used, nil
}

func copyUnits(ctx context.Context, tx pgx.Tx, w domain.Write, from, to string, used usedCopies) error {
	if _, err := tx.Exec(ctx, `INSERT INTO app.course_units (course_id, ordinal, title, release_rule, release_on)
		 SELECT $2::uuid, u.ordinal, u.title, u.release_rule, u.release_on FROM app.course_units u WHERE u.course_id = $1::uuid`, from, to); err != nil {
		return fmt.Errorf("courses: copy units: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, minutes, body, media_asset_id, media_asset_kind, word_list_id, test_id, status, published_at)
		SELECT n.id, l.ordinal, l.kind, l.title, l.minutes, l.body, l.media_asset_id, l.media_asset_kind, list.became, test.became,
		       state.status, CASE WHEN state.status = 'published' THEN $5::timestamptz END
		  FROM app.course_lessons l
		  JOIN app.course_units u ON u.id = l.unit_id AND u.course_id = $1::uuid
		  JOIN app.course_units n ON n.course_id = $2::uuid AND n.ordinal = u.ordinal
		  LEFT JOIN unnest($3::uuid[], $4::uuid[]) list(was, became) ON list.was = l.word_list_id
		  LEFT JOIN unnest($3::uuid[], $4::uuid[]) test(was, became) ON test.was = l.test_id
		 CROSS JOIN LATERAL (SELECT CASE WHEN l.kind = 'test' OR l.kind = 'flashcards' AND list.became IS NULL THEN 'draft' ELSE l.status END) state(status)`,
		from, to, used.from, used.to, w.Now); err != nil {
		return fmt.Errorf("courses: copy lessons: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO app.course_lesson_media_references (lesson_id, media_asset_id, media_asset_kind)
		SELECT c.id, r.media_asset_id, r.media_asset_kind
		  FROM app.course_lesson_media_references r
		  JOIN app.course_lessons l ON l.id = r.lesson_id
		  JOIN app.course_units u ON u.id = l.unit_id AND u.course_id = $1::uuid
		  JOIN app.course_units n ON n.course_id = $2::uuid AND n.ordinal = u.ordinal
		  JOIN app.course_lessons c ON c.unit_id = n.id AND c.ordinal = l.ordinal`, from, to); err != nil {
		return fmt.Errorf("courses: copy what the texts show: %w", err)
	}
	return nil
}
