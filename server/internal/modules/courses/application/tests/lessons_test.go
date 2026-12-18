//go:build integration

package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/internal/modules/courses/application/command"
	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

func showing(id string) *[]byte {
	return ptr([]byte(`{"format":"semantic_v1","blocks":[{"type":"image","assetId":"` + id + `","alt":"Nhà ga"}]}`))
}

func refusedField(t *testing.T, err error) string {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.As(err, &invalid) {
		t.Errorf("%v, want a refusal naming a field", err)
		return ""
	}
	return invalid.Fields[0].Field
}

func TestEachKindOfLessonIsFilledAndPublished(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	unit := w.unit(w.a, course, "Một")
	image := w.file(w.a, "image", "image/png")
	video, audio := w.file(w.a, "video", "video/mp4"), w.file(w.a, "audio", "audio/mpeg")
	list, test := w.wordList(w.a), w.test(w.a, true)

	for _, c := range []struct {
		kind    domain.Kind
		missing domain.Missing
		fields  domain.LessonFields
		minutes int
	}{
		{domain.Reading, domain.MissingBody, domain.LessonFields{Body: showing(image)}, 1},
		{domain.Video, domain.MissingMedia, domain.LessonFields{MediaID: &video, Body: text("ghi chú")}, 2},
		{domain.Listening, domain.MissingMedia, domain.LessonFields{MediaID: &audio}, 2},
		{domain.Flashcards, domain.MissingWordList, domain.LessonFields{WordListID: &list}, 0},
		{domain.Test, domain.MissingTest, domain.LessonFields{TestID: &test}, 0},
	} {
		id := w.lesson(w.a, unit, c.kind, string(c.kind))
		if row := rowOf(w.read(by(w.a), course), id); row.Missing() != c.missing {
			t.Errorf("an empty %s lesson lacks %q, want %q", c.kind, row.Missing(), c.missing)
		}
		var incomplete *domain.IncompleteError
		if _, err := w.save(by(w.a), id, domain.LessonFields{Status: ptr(domain.Published)}); !errors.As(err, &incomplete) || incomplete.Missing != c.missing {
			t.Errorf("publishing an empty %s lesson: %v", c.kind, err)
		}
		c.fields.Status = ptr(domain.Published)
		saved, err := w.save(by(w.a), id, c.fields)
		if err != nil || saved.Status != domain.Published || saved.Missing() != "" || saved.EstimatedMinutes() != c.minutes {
			t.Errorf("a whole %s lesson: %+v (%d minutes), %v", c.kind, saved, saved.EstimatedMinutes(), err)
		}
		if row := rowOf(w.read(by(w.a), course), id); row.Missing() != "" || row.EstimatedMinutes() != c.minutes {
			t.Errorf("in the outline it lacks %q and takes %d minutes", row.Missing(), row.EstimatedMinutes())
		}
	}
	if n := w.id(`SELECT count(*)::text FROM app.course_lesson_media_references WHERE media_asset_id = $1`, image); n != "1" {
		t.Errorf("%s lessons are known to show the image", n)
	}
	outline := w.read(by(w.a), course).Units[0].Lessons
	if outline[3].WordList == nil || outline[3].WordList.Count != 2 || outline[4].Test == nil || outline[4].Test.Name != "Đề" {
		t.Errorf("the outline names %+v and %+v", outline[3].WordList, outline[4].Test)
	}
}

func rowOf(course domain.Course, id string) domain.Lesson {
	for _, unit := range course.Units {
		for _, lesson := range unit.Lessons {
			if lesson.ID == id {
				return lesson
			}
		}
	}
	return domain.Lesson{}
}

func TestALessonTakesOnlyTheCourseOwnersListsAndTests(t *testing.T) {
	w := newWorld(t)
	unit := w.unit(w.a, w.course(w.a, "Khoá"), "Một")
	cards, quiz := w.lesson(w.a, unit, domain.Flashcards, "Thẻ"), w.lesson(w.a, unit, domain.Test, "Đề")
	gone := w.wordList(w.a)
	w.exec(`UPDATE app.word_lists SET deleted_at = now() WHERE id = $1`, gone)

	for name, list := range map[string]string{"another teacher's": w.wordList(w.b), "a deleted": gone, "a missing": uuid.NewString()} {
		var foreign *domain.NotOwnedError
		if _, err := w.save(by(w.a), cards, domain.LessonFields{WordListID: &list}); !errors.As(err, &foreign) || foreign.Field != "wordListId" {
			t.Errorf("%s list: %v", name, err)
		}
		if _, err := w.save(admin(w.b), cards, domain.LessonFields{WordListID: &list}); !errors.As(err, &foreign) {
			t.Errorf("%s list, given by an Admin: %v", name, err)
		}
	}
	for name, test := range map[string]string{"another teacher's": w.test(w.b, true), "a missing": uuid.NewString()} {
		var foreign *domain.NotOwnedError
		if _, err := w.save(by(w.a), quiz, domain.LessonFields{TestID: &test}); !errors.As(err, &foreign) || foreign.Field != "testId" {
			t.Errorf("%s test: %v", name, err)
		}
	}
	draft := w.test(w.a, false)
	if _, err := w.save(by(w.a), quiz, domain.LessonFields{TestID: &draft}); !errors.Is(err, domain.ErrTestNotPublished) {
		t.Errorf("a test never published: %v", err)
	}

	test := w.test(w.a, true)
	must[domain.Lesson](t)(w.save(by(w.a), quiz, domain.LessonFields{TestID: &test, Status: ptr(domain.Published)}))
	w.exec(`UPDATE app.tests SET deleted_at = now() WHERE id = $1`, test)
	if lesson := must[domain.Lesson](t)(w.app.Queries.Lesson.Handle(w.ctx, query.Lesson{Scope: by(w.a).Scope, ID: quiz})); lesson.Missing() != domain.MissingTest {
		t.Errorf("once its test is deleted the lesson lacks %q", lesson.Missing())
	}
	var incomplete *domain.IncompleteError
	if _, err := w.save(by(w.a), quiz, domain.LessonFields{Title: ptr("Tên mới")}); !errors.As(err, &incomplete) {
		t.Errorf("keeping it published: %v", err)
	}
	if _, err := w.save(by(w.a), quiz, domain.LessonFields{Status: ptr(domain.Draft)}); err != nil {
		t.Errorf("returning it to draft: %v", err)
	}
}

func TestALessonTakesOnlyReadableFilesOfTheRightType(t *testing.T) {
	w := newWorld(t)
	unit := w.unit(w.a, w.course(w.a, "Khoá"), "Một")
	video := w.lesson(w.a, unit, domain.Video, "Video")
	image, audio := w.file(w.a, "image", "image/png"), w.file(w.a, "audio", "audio/mpeg")
	foreign, removed := w.file(w.b, "video", "video/mp4"), w.file(w.a, "video", "video/mp4")
	w.exec(`UPDATE app.media_assets SET deleted_at = now() WHERE id = $1`, removed)

	for name, c := range map[string]struct {
		fields domain.LessonFields
		want   string
	}{
		"another teacher's video":        {domain.LessonFields{MediaID: &foreign}, "mediaAssetId"},
		"an audio file":                  {domain.LessonFields{MediaID: &audio}, "mediaAssetId"},
		"a file deleted since the check": {domain.LessonFields{MediaID: &removed}, "mediaAssetId"},
		"a missing file":                 {domain.LessonFields{MediaID: ptr(uuid.NewString())}, "mediaAssetId"},
		"a recording as a picture":       {domain.LessonFields{Body: showing(audio)}, "body"},
		"another teacher's picture":      {domain.LessonFields{Body: showing(w.file(w.b, "image", "image/png"))}, "body"},
		"a word list":                    {domain.LessonFields{WordListID: ptr(w.wordList(w.a))}, "wordListId"},
	} {
		_, err := w.save(by(w.a), video, c.fields)
		if got := refusedField(t, err); got != c.want {
			t.Errorf("%s is refused at %q, want %q", name, got, c.want)
		}
	}

	references := func() string {
		return w.id(`SELECT count(*)::text FROM app.course_lesson_media_references WHERE lesson_id = $1`, video)
	}
	must[domain.Lesson](t)(w.save(by(w.a), video, domain.LessonFields{Body: showing(image)}))
	must[domain.Lesson](t)(w.save(by(w.a), video, domain.LessonFields{Title: ptr("Video 1")}))
	if references() != "1" {
		t.Error("renaming the lesson forgot the picture it shows")
	}
	must[domain.Lesson](t)(w.save(by(w.a), video, domain.LessonFields{Body: ptr([]byte(nil))}))
	if references() != "0" {
		t.Error("the lesson is still known to show a picture its text no longer has")
	}
}

func TestALessonMovesOnlyWithinItsCourse(t *testing.T) {
	w := newWorld(t)
	course := w.course(w.a, "Khoá")
	one, two := w.unit(w.a, course, "Một"), w.unit(w.a, course, "Hai")
	lesson := w.lesson(w.a, one, domain.Reading, "a")
	w.lesson(w.a, one, domain.Reading, "b")
	w.lesson(w.a, two, domain.Reading, "c")
	elsewhere := w.unit(w.a, w.course(w.a, "Khoá khác"), "Ba")

	for name, unit := range map[string]string{"of another course": elsewhere, "that does not exist": uuid.NewString()} {
		_, err := w.save(by(w.a), lesson, domain.LessonFields{UnitID: &unit})
		if got := refusedField(t, err); got != "unitId" {
			t.Errorf("a unit %s is refused at %q", name, got)
		}
	}
	moved, err := w.save(by(w.a), lesson, domain.LessonFields{UnitID: &two, Title: ptr("a2")})
	if err != nil || moved.Unit.Name != "Hai" || moved.Title != "a2" {
		t.Fatalf("moved: %+v, %v", moved, err)
	}
	if got := shape(w.read(by(w.a), course)); got != "Một(b) Hai(c a2)" {
		t.Errorf("after the move: %s", got)
	}
	last := w.audits(w.a)
	if line := last[len(last)-1]; !strings.Contains(line, `"unitId"`) || !strings.Contains(line, `"title"`) {
		t.Errorf("audited %s", line)
	}
}

func TestALessonsTextIsAuditedOnlyAsChangedAndItsStatusApart(t *testing.T) {
	w := newWorld(t)
	lesson := w.lesson(w.a, w.unit(w.a, w.course(w.a, "Khoá"), "Một"), domain.Reading, "a")
	before := len(w.audits(w.a))
	must[domain.Lesson](t)(w.save(by(w.a), lesson, domain.LessonFields{Body: text("bí mật"), Status: ptr(domain.Published), Minutes: ptr(7)}))
	must[domain.Lesson](t)(w.save(by(w.a), lesson, domain.LessonFields{Body: text("bí mật"), Minutes: ptr(7)}))
	must[domain.Lesson](t)(w.save(by(w.a), lesson, domain.LessonFields{Status: ptr(domain.Draft)}))
	lines := w.audits(w.a)[before:]
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "course_lesson.updated") || !strings.Contains(lines[0], `"body": true`) || strings.Contains(lines[0], "bí mật") ||
		!strings.HasPrefix(lines[1], "course_lesson.published") || !strings.HasPrefix(lines[2], "course_lesson.unpublished") {
		t.Errorf("audited %q", lines)
	}
	if got := w.id(`SELECT coalesce(published_at::text, 'never') FROM app.course_lessons WHERE id = $1`, lesson); got != "never" {
		t.Errorf("a draft is dated %s", got)
	}
}

// The file is deleted by another request while the lesson is being given it:
// the save waits for that deletion and then finds no file, and the deletion
// never removes a file a lesson already names.
func TestASaveWaitsForAFileBeingDeleted(t *testing.T) {
	pool := connect(t)
	w := worldOn(t, pool, db.NewContext(pool))
	t.Cleanup(func() {
		for _, sql := range []string{
			`DELETE FROM app.audit_log WHERE actor_user_id = ANY($1::uuid[])`, `DELETE FROM app.courses WHERE owner_id = ANY($1::uuid[])`,
			`DELETE FROM app.media_assets WHERE owner_id = ANY($1::uuid[])`, `DELETE FROM app.users WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := pool.Exec(context.Background(), sql, []string{w.a, w.b}); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})
	lesson := w.lesson(w.a, w.unit(w.a, w.course(w.a, "Khoá"), "Một"), domain.Video, "Video")
	video := w.file(w.a, "video", "video/mp4")

	tx, err := pool.Begin(w.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(w.ctx, `UPDATE app.media_assets SET deleted_at = now() WHERE id = $1`, video); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() { saved <- second(w.save(by(w.a), lesson, domain.LessonFields{MediaID: &video})) }()
	select {
	case err := <-saved:
		t.Fatalf("the save did not wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(w.ctx); err != nil {
		t.Fatal(err)
	}
	if got := refusedField(t, <-saved); got != "mediaAssetId" {
		t.Errorf("refused at %q", got)
	}
}

func TestDeletingALessonTakesItsProgressWithIt(t *testing.T) {
	w := newWorld(t)
	lesson := w.lesson(w.a, w.unit(w.a, w.course(w.a, "Khoá"), "Một"), domain.Reading, "a")
	w.exec(`INSERT INTO app.lesson_progress (lesson_id, student_id) VALUES ($1, $2)`, lesson, w.user("student", "Lan"))
	if _, err := w.app.Commands.DeleteLesson.Handle(w.ctx, command.DeleteLesson{By: by(w.a), ID: lesson}); err != nil {
		t.Fatal(err)
	}
	if n := w.id(`SELECT count(*)::text FROM app.lesson_progress WHERE lesson_id = $1`, lesson); n != "0" {
		t.Errorf("%s rows of progress are left", n)
	}
}
