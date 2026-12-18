//go:build e2e

package e2e

import (
	"net/http"
	"testing"
)

// sharedCourse is a published course of owner's: a list and a test that its
// published lessons use, and a list that only a draft lesson uses.
type sharedCourse struct {
	owner                        *client
	id, unit, cards, draft, exam string
	list, draftList, spare       string
	test, version                string
	courseName, listName         string
}

func (c *client) courseToShare(t *testing.T) sharedCourse {
	t.Helper()
	made := func(path string, body map[string]any) string {
		return id(c.must(http.StatusCreated, http.MethodPost, path, body))
	}
	s := sharedCourse{owner: c, courseName: "Khoá chia sẻ " + nonce(t), listName: "Từ của khoá " + nonce(t)}
	s.list = made("/teacher/word-lists", map[string]any{"name": s.listName, "level": "pre_a1"})
	made("/teacher/word-lists/"+s.list+"/words", map[string]any{"term": "ga", "meaning": "nhà ga"})
	made("/teacher/word-lists/"+s.list+"/words", map[string]any{"term": "tàu"})
	s.draftList = made("/teacher/word-lists", map[string]any{"name": "Từ của bài nháp " + nonce(t)})
	s.spare = made("/teacher/word-lists", map[string]any{"name": "Từ chưa dùng " + nonce(t)})
	s.test, s.version = c.publishedVersion("Đề của khoá " + nonce(t))
	s.id = made("/teacher/courses", map[string]any{"title": s.courseName})
	s.unit = made("/teacher/courses/"+s.id+"/units", map[string]any{"title": "Chương 1", "releaseRule": "open"})
	second := made("/teacher/courses/"+s.id+"/units", map[string]any{"title": "Chương 2", "releaseRule": "open"})
	lesson := func(unit, kind string, uses map[string]any) string {
		lesson := made("/teacher/units/"+unit+"/lessons", map[string]any{"kind": kind, "title": "Bài " + kind})
		c.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+lesson, uses)
		return lesson
	}
	s.cards = lesson(s.unit, "flashcards", map[string]any{"wordListId": s.list, "status": "published"})
	s.exam = lesson(second, "test", map[string]any{"testId": s.test, "status": "published"})
	s.draft = lesson(s.unit, "flashcards", map[string]any{"wordListId": s.draftList})
	c.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+s.id+"/publish", map[string]any{"withFinishedDrafts": false})
	return s
}

type refusedCall struct {
	status       int
	code         string
	method, path string
	body         any
}

func (c *client) refused(t *testing.T, who string, calls []refusedCall) {
	t.Helper()
	for _, call := range calls {
		status, body := c.call(call.method, call.path, call.body)
		if status != call.status || call.code != "" && at(body, "error", "code") != call.code {
			t.Errorf("%s: %s %s answers %d %v, want %d %s", who, call.method, call.path, status, body, call.status, call.code)
		}
	}
}

func TestASharedCourseOpensWhatItUses(t *testing.T) {
	w := boot(t)
	owner, mate, stranger := w.signedIn(w.teacher()), w.signedIn(w.createStaff("teacher")), w.signedIn(w.createStaff("teacher"))
	mateID := id(mate.must(http.StatusOK, http.MethodGet, "/auth/me", nil))
	s := owner.courseToShare(t)
	const none = ""
	course, list, test := "/teacher/courses/"+s.id, "/teacher/word-lists/"+s.list, "/teacher/tests/"+s.test
	unread := []refusedCall{
		{404, none, http.MethodGet, course, nil}, {404, none, http.MethodGet, "/teacher/lessons/" + s.cards, nil},
		{404, none, http.MethodPost, course + "/copy", nil},
		{404, none, http.MethodGet, list, nil}, {404, none, http.MethodGet, list + "/words", nil}, {404, none, http.MethodPost, list + "/copy", nil},
		{404, none, http.MethodGet, test, nil}, {404, none, http.MethodGet, test + "/versions", nil}, {404, none, http.MethodGet, test + "/preview?version=1", nil},
		{404, none, http.MethodPatch, list, map[string]any{"name": "Đổi tên"}}, {404, none, http.MethodPatch, course, map[string]any{"title": "Đổi tên"}},
	}
	stranger.refused(t, "a colleague with no grant", unread)
	mate.refused(t, "a colleague before the share", unread)

	share := onlyGrant(t, owner.shares("course", s.id, "use", mateID))
	stranger.refused(t, "a colleague with no grant, after another got one", unread)
	if got := mate.must(http.StatusOK, http.MethodGet, course, nil); got["access"] != "use" || at(got, "owner", "id") == mateID {
		t.Errorf("the course shared reads %v", got)
	}
	if got := mate.must(http.StatusOK, http.MethodGet, list, nil); got["access"] != "use" || got["wordCount"] != 2.0 {
		t.Errorf("the list of a published lesson reads %v", got)
	}
	mate.must(http.StatusOK, http.MethodGet, list+"/words", nil)
	mate.must(http.StatusOK, http.MethodGet, test+"/versions", nil)
	mate.must(http.StatusOK, http.MethodGet, test+"/preview?version=1", nil)
	revision := owner.must(http.StatusOK, http.MethodGet, test, nil)["updatedAt"]
	mate.refused(t, "a Can use reader of the course", []refusedCall{
		{404, none, http.MethodGet, test, nil}, {404, none, http.MethodPost, test + "/copy", nil}, {404, none, http.MethodGet, test + "/versions/1/diff?against=draft", nil},
		{404, none, http.MethodGet, "/teacher/word-lists/" + s.draftList, nil}, {404, none, http.MethodGet, "/teacher/word-lists/" + s.spare, nil},
		{403, "SHARE_READ_ONLY", http.MethodPatch, course, map[string]any{"title": "Đổi tên"}},
		{403, "SHARE_READ_ONLY", http.MethodPatch, "/teacher/lessons/" + s.cards, map[string]any{"title": "Đổi tên"}},
		{403, "SHARE_READ_ONLY", http.MethodPatch, list, map[string]any{"name": "Đổi tên"}},
		{403, "SHARE_READ_ONLY", http.MethodPost, list + "/words", map[string]any{"term": "thêm"}},
		{403, "SHARE_READ_ONLY", http.MethodPatch, test, map[string]any{"title": "Đổi tên", "expectedUpdatedAt": revision}},
		{403, "SHARE_OWNER_ONLY", http.MethodDelete, course, nil}, {403, "SHARE_OWNER_ONLY", http.MethodDelete, list, nil}, {403, "SHARE_OWNER_ONLY", http.MethodDelete, test, nil},
		{403, "SHARE_OWNER_ONLY", http.MethodGet, "/teacher/shares?kind=course&resourceId=" + s.id, nil},
		{403, "SHARE_OWNER_ONLY", http.MethodGet, "/teacher/shares?kind=word_list&resourceId=" + s.list, nil},
		{403, "SHARE_OWNER_ONLY", http.MethodGet, "/teacher/shares?kind=test&resourceId=" + s.test, nil},
	})

	class := mate.class("Lớp của đồng nghiệp " + nonce(t))
	student := w.enrolledStudent(mate, class)
	mate.assign(s.version, class)
	mate.must(http.StatusOK, http.MethodPost, list+"/classes", map[string]any{"classIds": []string{class}, "newWordsPerDay": 5, "dailyReminder": false})
	mate.must(http.StatusOK, http.MethodPost, course+"/classes", map[string]any{"classIds": []string{class}, "startsOn": scheduleDay(-5), "pace": "self_paced"})

	owner.must(http.StatusNoContent, http.MethodDelete, "/teacher/shares/"+share, nil)
	mate.refused(t, "a colleague after the share stopped", unread)
	assignment := student.must(http.StatusOK, http.MethodGet, "/app/lessons/"+s.exam, nil)["test"].(map[string]any)["assignmentId"]
	if assignment == nil {
		t.Fatal("the class lost the course's test with the share")
	}
	student.must(http.StatusOK, http.MethodPost, "/app/assignments/"+assignment.(string)+"/attempts", nil)
	student.must(http.StatusOK, http.MethodGet, "/app/flashcards/session?lessonId="+s.cards, nil)
	mate.must(http.StatusNoContent, http.MethodDelete, course+"/classes/"+class, nil)
}

func TestAnEditGranteePicksOnlyWhatTheyCanRead(t *testing.T) {
	w := boot(t)
	owner, mate := w.signedIn(w.teacher()), w.signedIn(w.createStaff("teacher"))
	mateID := id(mate.must(http.StatusOK, http.MethodGet, "/auth/me", nil))
	s := owner.courseToShare(t)
	owner.shares("course", s.id, "edit", mateID)
	own := id(mate.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists", map[string]any{"name": "Của đồng nghiệp " + nonce(t)}))

	mate.must(http.StatusOK, http.MethodPatch, "/teacher/courses/"+s.id, map[string]any{"description": "Đồng nghiệp sửa"})
	mate.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+s.draft, map[string]any{"title": "Tên mới", "wordListId": s.draftList})
	for _, list := range []string{s.spare, own} {
		mate.refused(t, "an edit grantee", []refusedCall{{422, "LESSON_REFERENCE_NOT_OWNED", http.MethodPatch, "/teacher/lessons/" + s.cards, map[string]any{"wordListId": list}}})
	}
	owner.shares("word_list", s.spare, "use", mateID)
	mate.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+s.cards, map[string]any{"wordListId": s.spare})
	mate.refused(t, "an edit grantee", []refusedCall{{403, "SHARE_OWNER_ONLY", http.MethodDelete, "/teacher/courses/" + s.id, nil}})

	shared := mate.must(http.StatusOK, http.MethodGet, "/teacher/shared-with-me?kind=course", nil)
	if items := shared["items"].([]any); len(items) != 1 || at(items[0], "resourceId") != s.id || at(items[0], "name") != s.courseName || at(items[0], "questionCount") != nil {
		t.Errorf("the courses shared with the colleague are %v", shared["items"])
	}
	if counts := shared["counts"]; at(counts, "all") != 2.0 || at(counts, "wordList") != 1.0 || at(counts, "course") != 1.0 || at(counts, "test") != 0.0 {
		t.Errorf("the counts are %v", counts)
	}
}

func TestACopyOfACourseIsIndependent(t *testing.T) {
	w := boot(t)
	owner, mate := w.signedIn(w.teacher()), w.signedIn(w.createStaff("teacher"))
	mateID := id(mate.must(http.StatusOK, http.MethodGet, "/auth/me", nil))
	s := owner.courseToShare(t)
	owner.must(http.StatusCreated, http.MethodPost, "/teacher/units/"+s.unit+"/lessons", map[string]any{"kind": "test", "title": "Bài chưa có đề"})
	again := id(owner.must(http.StatusCreated, http.MethodPost, "/teacher/units/"+s.unit+"/lessons", map[string]any{"kind": "flashcards", "title": "Ôn lại"}))
	owner.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+again, map[string]any{"wordListId": s.list, "status": "published"})
	share := onlyGrant(t, owner.shares("course", s.id, "use", mateID))

	copied := mate.must(http.StatusCreated, http.MethodPost, "/teacher/courses/"+s.id+"/copy", nil)
	owner.must(http.StatusNoContent, http.MethodDelete, "/teacher/shares/"+share, nil)
	if copied["title"] != s.courseName || copied["status"] != "draft" || copied["access"] != "owner" || at(copied, "owner", "id") != mateID || copied["id"] == s.id {
		t.Errorf("the copy is %v", copied)
	}
	var lessons []map[string]any
	for _, unit := range copied["units"].([]any) {
		for _, lesson := range at(unit, "lessons").([]any) {
			lessons = append(lessons, mate.must(http.StatusOK, http.MethodGet, "/teacher/lessons/"+at(lesson, "id").(string), nil))
		}
	}
	if len(lessons) != 5 {
		t.Fatalf("the copy has %d lessons: %v", len(lessons), lessons)
	}
	for i, want := range []string{"published", "draft", "draft", "published", "draft"} {
		if lessons[i]["status"] != want {
			t.Errorf("lesson %d of the copy is %v, want %s", i+1, lessons[i]["status"], want)
		}
	}
	list, test := at(lessons[0], "wordList", "id"), at(lessons[4], "test", "id")
	if list == nil || list == s.list || test == nil || test == s.test || at(lessons[3], "wordList", "id") != list || lessons[2]["test"] != nil {
		t.Fatalf("the copy's lessons use %v", lessons)
	}
	got := mate.must(http.StatusOK, http.MethodGet, "/teacher/word-lists/"+list.(string), nil)
	if got["name"] != s.listName || got["level"] != "pre_a1" || got["wordCount"] != 2.0 || got["access"] != "owner" {
		t.Errorf("the copied list is %v", got)
	}
	if paper := mate.must(http.StatusOK, http.MethodGet, "/teacher/tests/"+test.(string), nil); paper["status"] != "draft" || paper["access"] != "owner" {
		t.Errorf("the copied test is %v", paper)
	}
	exam := "/teacher/lessons/" + lessons[4]["id"].(string)
	if renamed := mate.must(http.StatusOK, http.MethodPatch, exam, map[string]any{"title": "Tên mới", "testId": test}); at(renamed, "test", "id") != test || renamed["missing"] != "test" {
		t.Errorf("renaming the lesson before its test is published leaves %v", renamed)
	}
	mate.refused(t, "a lesson whose test has no version", []refusedCall{{422, "LESSON_INCOMPLETE", http.MethodPatch, exam, map[string]any{"status": "published"}}})
	mate.must(http.StatusCreated, http.MethodPost, "/teacher/tests/"+test.(string)+"/publish", map[string]any{})
	mate.must(http.StatusOK, http.MethodPatch, exam, map[string]any{"status": "published"})
	mate.must(http.StatusOK, http.MethodPatch, "/teacher/word-lists/"+list.(string), map[string]any{"name": "Tên của bản sao"})
	if kept := owner.must(http.StatusOK, http.MethodGet, "/teacher/word-lists/"+s.list, nil); kept["name"] != s.listName {
		t.Errorf("editing the copy changed the source: %v", kept)
	}

	twin := owner.must(http.StatusCreated, http.MethodPost, "/teacher/word-lists/"+s.list+"/copy", nil)
	if twin["id"] == s.list || twin["name"] != s.listName || twin["wordCount"] != 2.0 {
		t.Errorf("the owner's copy of the list is %v", twin)
	}
}
