//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/media/application/query"
	"quizzivy/internal/modules/media/domain"
	"quizzivy/internal/modules/media/repositories"
	"quizzivy/internal/shared/access"
)

const pictureBody = `{"format":"semantic_v1","blocks":[{"type":"image","assetId":"%s","alt":"Con mèo"},{"type":"paragraph","content":[{"type":"text","text":"Đọc bài","marks":[]}]}]}`

func (w *replacementWorld) word(t *testing.T, owner, term, asset string) (id, list string) {
	t.Helper()
	list = w.id(t, `INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Animals', $1) RETURNING id::text`, owner)
	return w.id(t, `INSERT INTO app.words (list_id, ordinal, term, audio_asset_id, audio_asset_kind) VALUES ($1, 0, $2, $3, 'audio') RETURNING id::text`, list, term, asset), list
}

func (w *replacementWorld) unit(t *testing.T, owner string) (unit, course string) {
	t.Helper()
	course = w.id(t, `INSERT INTO app.courses (owner_id, title, created_by) VALUES ($1, 'Starters', $1) RETURNING id::text`, owner)
	return w.id(t, `INSERT INTO app.course_units (course_id, ordinal, title, release_rule) VALUES ($1, 0, 'Unit 1', 'open') RETURNING id::text`, course), course
}

func (w *replacementWorld) listening(t *testing.T, unit string, ordinal int, title, asset string) string {
	t.Helper()
	return w.id(t, `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, media_asset_id, media_asset_kind) VALUES ($1, $2, 'listening', $3, $4, 'audio') RETURNING id::text`, unit, ordinal, title, asset)
}

func (w *replacementWorld) reading(t *testing.T, unit string, ordinal int, title, picture string) string {
	t.Helper()
	lesson := w.id(t, `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, body) VALUES ($1, $2, 'reading', $3, $4) RETURNING id::text`, unit, ordinal, title, fmt.Sprintf(pictureBody, picture))
	w.exec(t, `INSERT INTO app.course_lesson_media_references (lesson_id, media_asset_id, media_asset_kind) VALUES ($1, $2, 'image')`, lesson, picture)
	return lesson
}

func TestAWordOrALessonThatUsesAFileStopsItsDelete(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound, picture := w.asset(t, w.a, domain.KindAudio, 10), w.asset(t, w.a, domain.KindImage, 10)
	word, list := w.word(t, w.a, "cat", sound)
	unit, course := w.unit(t, w.a)
	heard := w.listening(t, unit, 0, "Nghe", sound)
	read := w.reading(t, unit, 1, "Đọc", picture)

	var blocked *domain.ReferencedError
	if err := w.deleteAs(w.a, sound); !errors.As(err, &blocked) || len(blocked.Tests)+len(blocked.Groups) != 0 ||
		len(blocked.Words) != 1 || blocked.Words[0] != (domain.WordRef{ID: word, Term: "cat", ListID: list, ListName: "Animals"}) ||
		len(blocked.Lessons) != 1 || blocked.Lessons[0] != (domain.LessonRef{ID: heard, Title: "Nghe", CourseID: course, CourseTitle: "Starters"}) {
		t.Fatalf("deleting a recording in use: %v, %+v", err, blocked)
	}
	blocked = nil
	if err := w.deleteAs(w.a, picture); !errors.As(err, &blocked) || len(blocked.Words) != 0 || len(blocked.Lessons) != 1 || blocked.Lessons[0].ID != read {
		t.Fatalf("deleting a picture a lesson shows: %v, %+v", err, blocked)
	}

	w.word(t, w.b, "dog", sound)
	theirs, _ := w.unit(t, w.b)
	w.listening(t, theirs, 0, "Nghe", sound)
	w.exec(t, `UPDATE app.word_lists SET deleted_at = now() WHERE owner_id = $1`, w.a)
	w.exec(t, `UPDATE app.courses SET deleted_at = now() WHERE owner_id = $1`, w.a)
	var elsewhere *domain.InUseElsewhereError
	if err := w.deleteAs(w.a, sound); !errors.As(err, &elsewhere) || elsewhere.Count != 2 {
		t.Fatalf("deleting a recording only another teacher uses: %v, want it refused for their two uses", err)
	}
	if err := w.deleteAs(w.a, picture); err != nil {
		t.Errorf("a picture only a deleted course shows was not deleted: %v", err)
	}
}

func TestTheLibraryCountsWordsAndLessonsAndNamesTheOwners(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound, picture, spare := w.asset(t, w.a, domain.KindAudio, 10), w.asset(t, w.a, domain.KindImage, 10), w.asset(t, w.a, domain.KindImage, 10)
	w.word(t, w.a, "cat", sound)
	w.word(t, w.b, "dog", sound)
	unit, _ := w.unit(t, w.b)
	lesson := w.listening(t, unit, 0, "Nghe", sound)
	w.exec(t, `UPDATE app.course_lessons SET body = $2 WHERE id = $1`, lesson, fmt.Sprintf(pictureBody, picture))
	w.exec(t, `INSERT INTO app.course_lesson_media_references (lesson_id, media_asset_id, media_asset_kind) VALUES ($1, $2, 'image'), ($1, $3, 'audio')`, lesson, picture, sound)

	uses, err := w.repo.CourseUses(context.Background(), []string{sound, picture, spare})
	if err != nil {
		t.Fatal(err)
	}
	got := uses[sound]
	if got.WordCount != 2 || len(got.Words) != 1 || got.Words[0].Term != "cat" || got.LessonCount != 1 || len(got.Lessons) != 0 {
		t.Errorf("the recording's uses are %+v, want two words with the owner's named, and the lesson that plays and shows it once", got)
	}
	if got := uses[picture]; got.WordCount != 0 || got.LessonCount != 1 {
		t.Errorf("the picture's uses are %+v", got)
	}
	in := domain.ListInput{Scope: access.Scope{UserID: w.a}, Unused: true, Limit: 10}
	unused, err := w.media().Queries.List.Handle(context.Background(), query.List{Input: in})
	if err != nil || len(unused.Items) != 1 || unused.Items[0].ID != spare {
		t.Errorf("the unused files are %+v, %v; want only the spare one", unused.Items, err)
	}
	if facets, err := w.repo.Facets(context.Background(), in); err != nil || facets.Unused != 1 || facets.All != 3 {
		t.Errorf("the tabs count %+v, %v", facets, err)
	}
}

func TestAReplaceRepointsTheOwnersWordsAndLessonsAndTheSweepKeepsTheOthers(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound, picture := w.asset(t, w.a, domain.KindAudio, 10), w.asset(t, w.a, domain.KindImage, 10)
	mine, _ := w.word(t, w.a, "cat", sound)
	theirs, theirList := w.word(t, w.b, "cat", sound)
	unit, _ := w.unit(t, w.a)
	heard, read := w.listening(t, unit, 0, "Nghe", sound), w.reading(t, unit, 1, "Đọc", picture)
	copied, theirCourse := w.unit(t, w.b)
	copiedHeard, copiedRead := w.listening(t, copied, 0, "Nghe", sound), w.reading(t, copied, 1, "Đọc", picture)

	replaced := func(asset string, kind domain.Kind, want domain.ReplacementCounts, left domain.ReplacementCounts) string {
		t.Helper()
		result, err := w.repo.Replace(context.Background(), w.input(asset, w.a, kind, 10, 1<<30))
		if err != nil {
			t.Fatal(err)
		}
		if result.Repointed != want || result.Left != left {
			t.Errorf("replacing the %s repointed %+v and left %+v, want %+v and %+v", kind, result.Repointed, result.Left, want, left)
		}
		if result.Previous.DeleteAt != nil {
			t.Errorf("the old %s is due to go at %v while another teacher uses it", kind, result.Previous.DeleteAt)
		}
		return result.Asset.ID
	}
	newSound := replaced(sound, domain.KindAudio, domain.ReplacementCounts{Words: 1, Lessons: 1}, domain.ReplacementCounts{Words: 1, Lessons: 1})
	newPicture := replaced(picture, domain.KindImage, domain.ReplacementCounts{Lessons: 1}, domain.ReplacementCounts{Lessons: 1})

	for _, c := range []struct{ what, id, want, sql string }{
		{"my word", mine, newSound, `SELECT audio_asset_id::text FROM app.words WHERE id = $1`},
		{"their word", theirs, sound, `SELECT audio_asset_id::text FROM app.words WHERE id = $1`},
		{"my listening lesson", heard, newSound, `SELECT media_asset_id::text FROM app.course_lessons WHERE id = $1`},
		{"their listening lesson", copiedHeard, sound, `SELECT media_asset_id::text FROM app.course_lessons WHERE id = $1`},
		{"my reading's rows", read, newPicture, `SELECT string_agg(media_asset_id::text, ' ') FROM app.course_lesson_media_references WHERE lesson_id = $1`},
		{"their reading's rows", copiedRead, picture, `SELECT string_agg(media_asset_id::text, ' ') FROM app.course_lesson_media_references WHERE lesson_id = $1`},
	} {
		if got := w.text(t, c.sql, c.id); got != c.want {
			t.Errorf("%s names %s, want %s", c.what, got, c.want)
		}
	}
	if body := w.text(t, `SELECT body::text FROM app.course_lessons WHERE id = $1`, read); !strings.Contains(body, newPicture) || strings.Contains(body, picture) {
		t.Errorf("my reading shows %s", body)
	}

	now := time.Now()
	for _, asset := range []string{sound, picture} {
		sweepAt(t, w.media(), now.Add(30*24*time.Hour))
		if w.purged(t, asset) || w.dated(t, asset) != nil {
			t.Errorf("the sweep took or dated a file another teacher's word or lesson uses")
		}
	}
	w.exec(t, `UPDATE app.word_lists SET deleted_at = now() WHERE id = $1`, theirList)
	w.exec(t, `UPDATE app.courses SET deleted_at = now() WHERE id = $1`, theirCourse)
	if _, err := w.repo.Observe(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if w.dated(t, sound) == nil || w.dated(t, picture) == nil {
		t.Error("with the last list and course deleted, the old files are not waiting to go")
	}
}

func TestAWordOrALessonLetsItsReadersReadAFile(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound, picture := w.asset(t, w.a, domain.KindAudio, 10), w.asset(t, w.a, domain.KindImage, 10)
	readable := func(user string) int {
		t.Helper()
		kinds, err := w.repo.Readable(context.Background(), access.Scope{UserID: user}, []string{sound, picture})
		if err != nil {
			t.Fatal(err)
		}
		return len(kinds)
	}
	if n := readable(w.b); n != 0 {
		t.Fatalf("a teacher who uses neither file reads %d", n)
	}
	w.word(t, w.b, "cat", sound)
	unit, _ := w.unit(t, w.b)
	w.reading(t, unit, 0, "Đọc", picture)
	if n, other := readable(w.b), readable(w.actor); n != 2 || other != 0 {
		t.Errorf("the teacher whose word and lesson use the files reads %d of 2, and a third teacher %d", n, other)
	}
	w.exec(t, `UPDATE app.word_lists SET deleted_at = now() WHERE owner_id = $1`, w.b)
	w.exec(t, `UPDATE app.courses SET deleted_at = now() WHERE owner_id = $1`, w.b)
	if n := readable(w.b); n != 0 {
		t.Errorf("through a deleted list and course a teacher reads %d files", n)
	}
}

func TestAShareOfAListOrACourseLetsItsGranteeReadTheFiles(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound, picture, held := w.asset(t, w.a, domain.KindAudio, 10), w.asset(t, w.a, domain.KindImage, 10), w.asset(t, w.a, domain.KindAudio, 10)
	w.word(t, w.a, "cat", sound)
	list := w.id(t, `SELECT id::text FROM app.word_lists WHERE owner_id = $1`, w.a)
	unit, _ := w.unit(t, w.a)
	course := w.id(t, `SELECT course_id::text FROM app.course_units WHERE id = $1`, unit)
	w.reading(t, unit, 0, "Đọc", picture)
	inCourse := w.id(t, `INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Food', $1) RETURNING id::text`, w.a)
	w.exec(t, `INSERT INTO app.words (list_id, ordinal, term, audio_asset_id, audio_asset_kind) VALUES ($1, 0, 'rice', $2, 'audio')`, inCourse, held)
	lesson := w.id(t, `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, word_list_id) VALUES ($1, 1, 'flashcards', 'Thẻ', $2) RETURNING id::text`, unit, inCourse)
	expect := func(when string, want ...string) {
		t.Helper()
		kinds, err := w.repo.Readable(context.Background(), access.Scope{UserID: w.b}, []string{sound, picture, held})
		if err != nil {
			t.Fatal(err)
		}
		if len(kinds) != len(want) {
			t.Errorf("%s: %d files are readable, want %d", when, len(kinds), len(want))
		}
		for _, id := range want {
			if _, ok := kinds[id]; !ok {
				t.Errorf("%s: a file that should be readable is not", when)
			}
		}
	}
	expect("without a grant")
	w.exec(t, `INSERT INTO app.content_shares (kind, word_list_id, grantee_id, access, granted_by) VALUES ('word_list', $1, $2, 'use', $3)`, list, w.b, w.a)
	expect("with the list", sound)
	w.exec(t, `INSERT INTO app.content_shares (kind, course_id, grantee_id, access, granted_by) VALUES ('course', $1, $2, 'use', $3)`, course, w.b, w.a)
	expect("with the course, whose flashcards lesson is a draft", sound, picture)
	w.exec(t, `UPDATE app.course_lessons SET status = 'published', published_at = now() WHERE id = $1`, lesson)
	expect("with the flashcards lesson published", sound, picture, held)
	w.exec(t, `DELETE FROM app.content_shares WHERE grantee_id = $1`, w.b)
	expect("after sharing stopped")
}

// TestAWordOrALessonAndADeleteOfItsFileSerialise are the siblings of
// TestLockForVersionUseSerialisesAgainstDelete for the two kinds of content
// R10 adds: a file is never both deleted and newly used.
func TestAWordOrALessonAndADeleteOfItsFileSerialise(t *testing.T) {
	for _, kind := range []string{"word", "lesson"} {
		t.Run(kind, func(t *testing.T) {
			w := newReplacementWorld(t, nil)
			list := w.id(t, `INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Animals', $1) RETURNING id::text`, w.a)
			unit, _ := w.unit(t, w.a)
			for attempt := range 8 {
				asset := w.asset(t, w.a, domain.KindAudio, 10)
				var deleteErr, useErr error
				var wait sync.WaitGroup
				wait.Go(func() { deleteErr = w.deleteAs(w.a, asset) })
				wait.Go(func() {
					useErr = pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
						if err := repositories.LockForVersionUse(context.Background(), tx, asset); err != nil {
							return err
						}
						sql, args := `INSERT INTO app.words (list_id, ordinal, term, audio_asset_id, audio_asset_kind) VALUES ($1, $2, $3, $4, 'audio')`, []any{list, attempt, uuid.NewString(), asset}
						if kind == "lesson" {
							sql, args = `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, media_asset_id, media_asset_kind) VALUES ($1, $2, 'listening', $3, $4, 'audio')`, []any{unit, attempt, "Nghe", asset}
						}
						_, err := tx.Exec(context.Background(), sql, args...)
						return err
					})
				})
				wait.Wait()
				if (deleteErr == nil) == (useErr == nil) {
					t.Fatalf("attempt %d: the delete answered %v and the %s %v, want exactly one to win", attempt, deleteErr, kind, useErr)
				}
			}
		})
	}
}

type reachOnly struct{ student, asset string }

func (r reachOnly) Reaches(_ context.Context, studentID, assetID string) (bool, error) {
	return studentID == r.student && assetID == r.asset, nil
}

func TestAStudentAlsoMintsWhatOtherContentLetsThemReach(t *testing.T) {
	w := newReplacementWorld(t, nil)
	sound := w.asset(t, w.a, domain.KindAudio, 10)
	app := w.media().WithStudentReach(reachOnly{}).WithStudentReach(reachOnly{student: w.b, asset: sound})
	if _, err := app.Queries.MintForStudent.Handle(context.Background(), query.MintForStudent{StudentID: w.b, AssetID: sound}); err != nil {
		t.Errorf("a student another module lets reach the file: %v", err)
	}
	if _, err := app.Queries.MintForStudent.Handle(context.Background(), query.MintForStudent{StudentID: w.actor, AssetID: sound}); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("a student nothing lets reach the file: %v, want it refused", err)
	}
}
