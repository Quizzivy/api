package repositories

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/content"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/validation"
	"quizzivy/internal/shared/visibility"
)

const lessonTables = ` FROM app.course_lessons l
	  JOIN app.course_units u ON u.id = l.unit_id
	  JOIN app.courses k ON k.id = u.course_id
	  LEFT JOIN app.media_assets a ON a.id = l.media_asset_id
	  LEFT JOIN app.word_lists w ON w.id = l.word_list_id
	  LEFT JOIN app.tests t ON t.id = l.test_id AND t.deleted_at IS NULL`

func lessonColumns(body string) string {
	return `l.id::text, l.kind, l.title, l.status, coalesce(l.minutes, 0), ` + body + `,
	       CASE l.kind WHEN 'reading' THEN l.body IS NOT NULL WHEN 'flashcards' THEN w.id IS NOT NULL WHEN 'test' THEN coalesce(t.current_version, 0) > 0
	                   ELSE l.media_asset_id IS NOT NULL END,
	       coalesce(l.media_asset_id::text, ''), coalesce(a.duration_ms, 0),
	       w.id::text, w.name, (SELECT count(*) FROM app.words x WHERE x.list_id = w.id),
	       t.id::text, t.title, (SELECT count(*) FROM app.test_versions v JOIN app.test_version_sections s ON s.test_version_id = v.id
	                               JOIN app.test_version_questions q ON q.test_version_section_id = s.id
	                              WHERE v.test_id = t.id AND v.version = t.current_version), coalesce(t.current_version, 0),
	       k.id::text, k.title, u.id::text, u.title, l.updated_at`
}

type heldRow struct {
	id, name *string
	count    int
	version  int
}

func (h heldRow) held() *domain.Held {
	if h.id == nil {
		return nil
	}
	return &domain.Held{ID: *h.id, Name: opt.Deref(h.name), Count: h.count, Version: h.version}
}

func scanLesson(row pgx.Row, rest ...any) (domain.Lesson, error) {
	var lesson domain.Lesson
	var list, test heldRow
	err := row.Scan(append([]any{&lesson.ID, &lesson.Kind, &lesson.Title, &lesson.Status, &lesson.Minutes, &lesson.Body, &lesson.Whole,
		&lesson.MediaID, &lesson.MediaMS, &list.id, &list.name, &list.count, &test.id, &test.name, &test.count, &test.version,
		&lesson.Course.ID, &lesson.Course.Name, &lesson.Unit.ID, &lesson.Unit.Name, &lesson.UpdatedAt}, rest...)...)
	lesson.WordList, lesson.Test = list.held(), test.held()
	if lesson.Test != nil {
		lesson.Test.Unpublished = lesson.Test.Version == 0
	}
	return lesson, err
}

// Lesson returns a lesson of a live course the scope can read.
func (p *Postgres) Lesson(ctx context.Context, scope access.Scope, id string) (domain.Lesson, error) {
	return getLesson(ctx, p, scope, id)
}

func getLesson(ctx context.Context, q db.Querier, scope access.Scope, id string) (domain.Lesson, error) {
	var granted domain.Access
	lesson, err := scanLesson(q.QueryRow(ctx, `SELECT `+lessonColumns("l.body")+`, `+visibility.CourseAccess("k", 2, 3)+lessonTables+`
		 WHERE l.id = $1::uuid AND k.deleted_at IS NULL AND `+visibility.CourseAccess("k", 2, 3)+` IS NOT NULL`,
		id, scope.All, opt.String(scope.UserID)), &granted)
	if err != nil {
		return domain.Lesson{}, fmt.Errorf("courses: lesson: %w", notFoundAs(err, domain.ErrLessonNotFound))
	}
	lesson.Access = granted
	return lesson, nil
}

// AddLesson puts the draft at the end of the unit.
func (p *Postgres) AddLesson(ctx context.Context, w domain.Write, unitID string, lesson domain.Lesson) (added domain.Lesson, err error) {
	err = p.InTx(ctx, "courses: add lesson", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byUnit, unitID, domain.ErrUnitNotFound)
		if err != nil {
			return err
		}
		if _, err := unitOf(ctx, tx, course.id, unitID); err != nil {
			return err
		}
		held, err := db.Count(ctx, tx, `SELECT count(*) FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
			 WHERE u.course_id = $1::uuid`, course.id)
		if err != nil {
			return fmt.Errorf("courses: count lessons: %w", err)
		}
		if held >= domain.MaxLessons {
			return &domain.FullError{Limit: domain.LimitLessons}
		}
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title)
			 VALUES ($1::uuid, `+nextPlace+`, $2, $3) RETURNING id::text`, unitID, lesson.Kind, lesson.Title).Scan(&id); err != nil {
			return fmt.Errorf("courses: insert lesson: %w", err)
		}
		if err := record(ctx, tx, w, "course_lesson.created", "course_lesson", id, map[string]any{
			titleField: lesson.Title, "kind": lesson.Kind, courseField: course.id,
		}); err != nil {
			return err
		}
		if err := touchCourse(ctx, tx, w, course.id); err != nil {
			return err
		}
		added, err = getLesson(ctx, tx, w.Scope, id)
		return err
	})
	return added, err
}

const nextPlace = `(SELECT coalesce(max(ordinal) + 1, 0) FROM app.course_lessons WHERE unit_id = $1::uuid)`

// UpdateLesson locks the course, then what the lesson uses and then its files,
// the order in which a replacement of a file takes them, so neither waits for
// the other in a circle.
func (p *Postgres) UpdateLesson(ctx context.Context, w domain.Write, id string, change domain.LessonChange) (lesson domain.Lesson, err error) {
	err = p.InTx(ctx, "courses: update lesson", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byLesson, id, domain.ErrLessonNotFound)
		if err != nil {
			return err
		}
		if err := p.saveLesson(ctx, tx, w, course, id, change); err != nil {
			return err
		}
		lesson, err = getLesson(ctx, tx, w.Scope, id)
		return err
	})
	if err != nil {
		return domain.Lesson{}, err
	}
	return lesson, nil
}

func (p *Postgres) saveLesson(ctx context.Context, tx pgx.Tx, w domain.Write, course lockedCourse, id string, change domain.LessonChange) error {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM app.course_lessons WHERE id = $1::uuid FOR UPDATE`, id); err != nil {
		return fmt.Errorf("courses: lock lesson: %w", err)
	}
	held, err := getLesson(ctx, tx, w.Scope, id)
	if err != nil {
		return err
	}
	if err := change.CheckFields(held.Kind); err != nil {
		return err
	}
	if err := checkReferences(ctx, tx, w.Scope, course, held, change); err != nil {
		return err
	}
	if err := p.lockFiles(ctx, tx, held.Kind, change); err != nil {
		return err
	}
	wanted, err := change.Apply(held)
	if err != nil {
		return err
	}
	wrote, err := writeLesson(ctx, tx, w, course, held, wanted, change)
	if err != nil || !wrote {
		return err
	}
	if held.Kind == domain.Test {
		if err := p.syncLessons(ctx, tx, w, course.id); err != nil {
			return err
		}
	}
	return touchCourse(ctx, tx, w, course.id)
}

func checkReferences(ctx context.Context, tx pgx.Tx, scope access.Scope, course lockedCourse, held domain.Lesson, change domain.LessonChange) error {
	if id := opt.Deref(change.WordListID); id != "" {
		var found bool
		err := tx.QueryRow(ctx, `SELECT true FROM app.word_lists wl
			 WHERE wl.id = $1::uuid AND wl.owner_id = $2::uuid AND wl.deleted_at IS NULL
			   AND (wl.id = $5::uuid OR `+visibility.WordListAccess("wl", 3, 4)+` IS NOT NULL) FOR SHARE OF wl`,
			id, course.owner, scope.All, opt.String(scope.UserID), heldID(held.WordList)).Scan(&found)
		if err != nil {
			return fmt.Errorf("courses: word list: %w", notFoundAs(err, &domain.NotOwnedError{Field: "wordListId"}))
		}
	}
	if id := opt.Deref(change.TestID); id != "" {
		var published bool
		err := tx.QueryRow(ctx, `SELECT t.current_version > 0 FROM app.tests t
			 WHERE t.id = $1::uuid AND t.owner_id = $2::uuid AND t.deleted_at IS NULL
			   AND (t.id = $5::uuid OR `+visibility.TestVersionsAccess("t", 3, 4)+` IS NOT NULL) FOR SHARE OF t`,
			id, course.owner, scope.All, opt.String(scope.UserID), heldID(held.Test)).Scan(&published)
		if err != nil {
			return fmt.Errorf("courses: test: %w", notFoundAs(err, &domain.NotOwnedError{Field: "testId"}))
		}
		if !published && id != opt.Deref(heldID(held.Test)) {
			return domain.ErrTestNotPublished
		}
	}
	return nil
}

type namedFile struct{ id, kind, field string }

func (p *Postgres) lockFiles(ctx context.Context, tx pgx.Tx, kind domain.Kind, change domain.LessonChange) error {
	var files []namedFile
	if id := opt.Deref(change.MediaID); id != "" {
		files = append(files, namedFile{id, kind.MediaKind(), "mediaAssetId"})
	}
	for _, shown := range change.Assets {
		files = append(files, namedFile{shown.ID, shown.Kind, "body"})
	}
	slices.SortStableFunc(files, func(a, b namedFile) int {
		switch {
		case a.id < b.id:
			return -1
		case a.id > b.id:
			return 1
		}
		return 0
	})
	for _, file := range files {
		stored, err := p.files.Lock(ctx, tx, file.id)
		if err != nil {
			return fmt.Errorf("courses: lock file: %w", err)
		}
		fits := false
		if stored {
			if err := tx.QueryRow(ctx, `SELECT kind::text = $2 FROM app.media_assets WHERE id = $1::uuid`, file.id, file.kind).Scan(&fits); err != nil {
				return fmt.Errorf("courses: kind of file: %w", err)
			}
		}
		if !fits {
			return domain.FileNotFound(file.field)
		}
	}
	return nil
}

func writeLesson(ctx context.Context, tx pgx.Tx, w domain.Write, course lockedCourse, held, wanted domain.Lesson, change domain.LessonChange) (bool, error) {
	diff := lessonDiff(held, wanted)
	rewritten, err := bodyChanged(ctx, tx, held.ID, change)
	if err != nil {
		return false, err
	}
	if rewritten {
		diff["body"] = true
	}
	moved, err := moveLesson(ctx, tx, course, held, change)
	if err != nil {
		return false, err
	}
	if moved {
		diff.add("unitId", held.Unit.ID, *change.UnitID)
	}
	if len(diff) == 0 && held.Status == wanted.Status {
		return false, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE app.course_lessons
		   SET title = $2, minutes = nullif($3::int, 0), media_asset_id = $4::uuid, media_asset_kind = $5::app.media_kind,
		       word_list_id = $6::uuid, test_id = $7::uuid, body = CASE WHEN $8::boolean THEN $9::jsonb ELSE body END,
		       status = $10::text, published_at = CASE WHEN $10::text = 'published' THEN coalesce(published_at, $11::timestamptz) END
		 WHERE id = $1::uuid`, held.ID, wanted.Title, wanted.Minutes, opt.String(wanted.MediaID), mediaKind(wanted),
		heldID(wanted.WordList), heldID(wanted.Test), rewritten, jsonText(wanted.Body), wanted.Status, w.Now); err != nil {
		return false, fmt.Errorf("courses: update lesson: %w", err)
	}
	if rewritten {
		if err := showFiles(ctx, tx, held.ID, change.Assets); err != nil {
			return false, err
		}
	}
	return true, recordLesson(ctx, tx, w, held, wanted, diff)
}

func lessonDiff(held, wanted domain.Lesson) changes {
	diff := changes{}
	diff.add(titleField, held.Title, wanted.Title)
	diff.add("minutes", held.Minutes, wanted.Minutes)
	diff.add("mediaAssetId", orNil(held.MediaID), orNil(wanted.MediaID))
	diff.add("wordListId", orNil(opt.Deref(heldID(held.WordList))), orNil(opt.Deref(heldID(wanted.WordList))))
	diff.add("testId", orNil(opt.Deref(heldID(held.Test))), orNil(opt.Deref(heldID(wanted.Test))))
	return diff
}

func bodyChanged(ctx context.Context, tx pgx.Tx, id string, change domain.LessonChange) (changed bool, err error) {
	if change.Body == nil {
		return false, nil
	}
	if err := tx.QueryRow(ctx, `SELECT body IS DISTINCT FROM $2::jsonb FROM app.course_lessons WHERE id = $1::uuid`,
		id, jsonText(*change.Body)).Scan(&changed); err != nil {
		return false, fmt.Errorf("courses: compare body: %w", err)
	}
	return changed, nil
}

func moveLesson(ctx context.Context, tx pgx.Tx, course lockedCourse, held domain.Lesson, change domain.LessonChange) (bool, error) {
	to := opt.Deref(change.UnitID)
	if to == "" || to == held.Unit.ID {
		return false, nil
	}
	tag, err := tx.Exec(ctx, `UPDATE app.course_lessons SET unit_id = $1::uuid, ordinal = `+nextPlace+`
		 WHERE id = $2::uuid AND EXISTS (SELECT 1 FROM app.course_units WHERE id = $1::uuid AND course_id = $3::uuid)`, to, held.ID, course.id)
	if err != nil {
		return false, fmt.Errorf("courses: move lesson: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return false, validation.Refuse("unitId", "Không tìm thấy chương này trong khoá học.", "No such unit is in the course.")
	}
	return true, nil
}

func showFiles(ctx context.Context, tx pgx.Tx, id string, assets []content.AssetReference) error {
	shown := make([]string, len(assets))
	for i, asset := range assets {
		shown[i] = asset.ID
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app.course_lesson_media_references WHERE lesson_id = $1::uuid`, id); err != nil {
		return fmt.Errorf("courses: forget files: %w", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO app.course_lesson_media_references (lesson_id, media_asset_id, media_asset_kind)
		 SELECT $1::uuid, a.id, a.kind FROM app.media_assets a WHERE a.id = ANY($2::uuid[])`, id, shown); err != nil {
		return fmt.Errorf("courses: note files: %w", err)
	}
	return nil
}

func recordLesson(ctx context.Context, tx pgx.Tx, w domain.Write, held, wanted domain.Lesson, diff changes) error {
	if len(diff) > 0 {
		if err := record(ctx, tx, w, "course_lesson.updated", "course_lesson", held.ID, diff); err != nil {
			return err
		}
	}
	switch {
	case held.Status == wanted.Status:
		return nil
	case wanted.Status == domain.Published:
		return record(ctx, tx, w, "course_lesson.published", "course_lesson", held.ID, map[string]any{titleField: wanted.Title})
	}
	return record(ctx, tx, w, "course_lesson.unpublished", "course_lesson", held.ID, map[string]any{titleField: wanted.Title})
}

func heldID(held *domain.Held) *string {
	if held == nil {
		return nil
	}
	return &held.ID
}

func mediaKind(lesson domain.Lesson) *string {
	if lesson.MediaID == "" {
		return nil
	}
	return opt.String(lesson.Kind.MediaKind())
}

func jsonText(body []byte) *string { return opt.String(string(body)) }

// DeleteLesson removes the lesson and what students finished in it.
func (p *Postgres) DeleteLesson(ctx context.Context, w domain.Write, id string) error {
	return p.InTx(ctx, "courses: delete lesson", func(tx pgx.Tx) error {
		course, err := lockForEdit(ctx, tx, w.Scope, byLesson, id, domain.ErrLessonNotFound)
		if err != nil {
			return err
		}
		if err := p.releaseAll(ctx, tx, w, `l.id`, id); err != nil {
			return err
		}
		var title string
		if err := tx.QueryRow(ctx, `DELETE FROM app.course_lessons WHERE id = $1::uuid RETURNING title`, id).Scan(&title); err != nil {
			return fmt.Errorf("courses: delete lesson: %w", notFoundAs(err, domain.ErrLessonNotFound))
		}
		if err := record(ctx, tx, w, "course_lesson.deleted", "course_lesson", id, map[string]any{titleField: title, courseField: course.id}); err != nil {
			return err
		}
		return touchCourse(ctx, tx, w, course.id)
	})
}
