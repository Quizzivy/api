//go:build e2e

package e2e

import (
	"net/http"
	"testing"
)

func TestAStudentLearnsACourseAndTheTeacherFollows(t *testing.T) {
	w := bootWithStorage(t)
	teacher := w.signedIn(w.teacher())
	class := teacher.class("Lớp học khoá " + nonce(t))
	student, stranger := w.enrolledStudent(teacher, class), w.enrolledStudent(teacher, teacher.class("Lớp khác "+nonce(t)))
	list := id(teacher.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists", map[string]any{"name": "Từ " + nonce(t)}))
	teacher.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists/"+list+"/words", map[string]any{"term": "ga"})
	test, _ := teacher.publishedVersion("Đề của khoá " + nonce(t))

	course := id(teacher.must(http.StatusCreated, http.MethodPost, "/teacher/courses", map[string]any{"title": "Khoá " + nonce(t)}))
	lesson := func(unit, kind string, fields map[string]any) string {
		made := id(teacher.must(http.StatusCreated, http.MethodPost, "/teacher/units/"+unit+"/lessons", map[string]any{"kind": kind, "title": "Bài " + kind}))
		teacher.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+made, fields)
		return made
	}
	upload := func(name string) string {
		got := teacher.send(http.MethodPost, "/teacher/media", new(filePayload(t, name, tinyPNG(t))))
		if got.status != http.StatusCreated {
			t.Fatalf("uploading %s: %s", name, answer(got))
		}
		return got.json["id"].(string)
	}
	picture := func(asset string) map[string]any {
		return map[string]any{"format": "semantic_v1", "blocks": []any{map[string]any{"type": "image", "assetId": asset, "alt": "Hình"}}}
	}
	readingImage := upload("bai-doc.png")
	unit := func(rule string) string {
		return id(teacher.must(http.StatusCreated, http.MethodPost, "/teacher/courses/"+course+"/units", map[string]any{"title": "Chương " + rule, "releaseRule": rule}))
	}
	first, second := unit("open"), unit("after_previous")
	reading := lesson(first, "reading", map[string]any{"body": picture(readingImage)})
	cards := lesson(first, "flashcards", map[string]any{"wordListId": list})
	exam := lesson(second, "test", map[string]any{"testId": test})
	teacher.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+course+"/publish", map[string]any{"withFinishedDrafts": true})
	teacher.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+course+"/classes", map[string]any{
		"classIds": []string{class}, "startsOn": scheduleDay(-5), "pace": "self_paced",
	})

	card := student.must(http.StatusOK, http.MethodGet, "/app/courses", nil)["items"].([]any)[0]
	if at(card, "id") != course || at(card, "done") != 0.0 || at(card, "total") != 3.0 || at(card, "upNext", "lessonId") != reading {
		t.Errorf("the student's course is %v", card)
	}
	if none := stranger.must(http.StatusOK, http.MethodGet, "/app/courses", nil)["items"].([]any); len(none) != 0 {
		t.Errorf("a student of another class of the teacher learns %v", none)
	}
	for _, path := range []string{"/app/courses/" + course, "/app/lessons/" + reading} {
		stranger.must(http.StatusNotFound, http.MethodGet, path, nil)
	}
	stranger.must(http.StatusNotFound, http.MethodPost, "/app/lessons/"+reading+"/complete", nil)

	for lesson, want := range map[string][2]any{cards: {"after_lesson", reading}, exam: {"after_unit", nil}} {
		refused := student.must(http.StatusConflict, http.MethodGet, "/app/lessons/"+lesson, nil)
		details := at(refused, "error", "details")
		if at(refused, "error", "code") != "LESSON_LOCKED" || at(details, "courseId") != course || at(details, "reason") != want[0] || at(details, "lesson", "id") != want[1] {
			t.Errorf("a locked lesson answers %v", refused)
		}
	}
	student.must(http.StatusNotFound, http.MethodGet, "/app/flashcards/session?lessonId="+cards, nil)
	student.must(http.StatusOK, http.MethodGet, "/app/media/"+readingImage+"/url", nil)
	if status, _ := stranger.call(http.MethodGet, "/app/media/"+readingImage+"/url", nil); status == http.StatusOK {
		t.Error("a student of another class sees the lesson's picture")
	}
	if body := student.must(http.StatusOK, http.MethodGet, "/app/lessons/"+reading, nil); body["body"] == nil || at(body, "next", "id") != cards {
		t.Errorf("the open lesson is %v", body)
	}
	for range 2 {
		if done := student.must(http.StatusOK, http.MethodPost, "/app/lessons/"+reading+"/complete", nil); done["done"] != 1.0 || at(done, "next", "id") != cards {
			t.Errorf("the lesson done: %v", done)
		}
	}
	if practised := student.must(http.StatusOK, http.MethodGet, "/app/flashcards/session?lessonId="+cards, nil)["cards"].([]any); len(practised) != 1 {
		t.Errorf("the lesson's cards are %v", practised)
	}
	student.must(http.StatusBadRequest, http.MethodPost, "/app/lessons/"+cards+"/complete", nil)

	outline := student.must(http.StatusOK, http.MethodGet, "/app/courses/"+course, nil)
	units := outline["units"].([]any)
	if outline["done"] != 1.0 || at(units[1], "state") != "locked" || at(units[1], "lockReason") != "after_unit" || at(units[0], "lessons").([]any)[1].(map[string]any)["state"] != "current" {
		t.Errorf("the outline is %v", outline)
	}

	progress := teacher.must(http.StatusOK, http.MethodGet, "/teacher/courses/"+course+"/progress", nil)
	if progress["students"] != 1.0 || progress["averageCompletion"] != 33.0 || at(progress, "currentUnitForMost", "no") != 1.0 || progress["lastActivityAt"] == nil {
		t.Errorf("the progress is %v", progress)
	}
	if finished := progress["lessons"].([]any); len(finished) != 3 || at(finished[0], "id") != reading || at(finished[0], "done") != 1.0 || at(finished[1], "done") != 0.0 {
		t.Errorf("the lessons finished are %v", finished)
	}
	row := teacher.must(http.StatusOK, http.MethodGet, "/teacher/courses/"+course+"/classes", nil)["items"].([]any)[0]
	if at(row, "class", "id") != class || at(row, "archived") != false || at(row, "students") != 1.0 {
		t.Errorf("the class is %v", row)
	}
	one := teacher.must(http.StatusOK, http.MethodGet, "/teacher/courses/"+course+"/classes/"+class+"/students", nil)["items"].([]any)[0]
	if at(one, "lesson", "id") != cards || at(one, "done") != 1.0 || at(one, "reason") != nil {
		t.Errorf("the student stands at %v", one)
	}
	preview := teacher.must(http.StatusOK, http.MethodGet, "/teacher/courses/"+course+"/preview", nil)
	shown := at(preview["units"].([]any)[1], "lessons").([]any)[0]
	if preview["total"] != 3.0 || at(shown, "test", "id") != test || at(shown, "test", "version") != 1.0 {
		t.Errorf("the preview is %v", preview)
	}
}
