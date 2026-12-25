//go:build e2e

package e2e

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/platform/config"
)

// TestAStudentHearsWhatChangesTheirWork is T-V11.14 through HTTP and R5's
// dispatcher: what a teacher does to a student's classes, courses, assignments
// and attempts reaches their bell, never with the reason the teacher gave, and
// their email no more than three times a day, the rest the next morning in one.
func TestAStudentHearsWhatChangesTheirWork(t *testing.T) {
	const reason = "Nghi chép bài"
	centre, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	w := boot(t, func(c *config.Config) { c.AppLocation = centre })
	teacher := w.signedIn(w.createStaff("teacher"))
	class := teacher.class("Lớp nhắc việc " + nonce(t))
	student := w.studentNamed(teacher, teacher.class("Lớp khác "+nonce(t)), "Học viên Nhắc")
	me := student.must(http.StatusOK, http.MethodGet, "/auth/me", nil)
	member := "/teacher/classes/" + class + "/members"

	var heard []string
	step := func(want string, do func()) map[string]any {
		t.Helper()
		before := map[any]bool{}
		for _, item := range student.items(t) {
			before[item["id"]] = true
		}
		do()
		var fresh []map[string]any
		for _, item := range student.items(t) {
			if !before[item["id"]] {
				fresh = append(fresh, item)
			}
		}
		if len(fresh) != 1 || fresh[0]["kind"] != want {
			t.Fatalf("want one new %s, got %v", want, fresh)
		}
		heard = append(heard, want)
		return fresh[0]
	}
	post := func(status int, path string, body map[string]any) map[string]any {
		t.Helper()
		return teacher.must(status, http.MethodPost, path, body)
	}

	enrolled := step("class.enrolled", func() { post(http.StatusCreated, member, map[string]any{"userId": id(me)}) })
	if target := enrolled["target"].(map[string]any); target["route"] != "studentClasses" {
		t.Errorf("the class notice opens %v", target)
	}
	_, version := teacher.publishedVersion("Đề nhắc việc " + nonce(t))
	now := time.Now()
	assignment := id(windowed(teacher, version, class, now.Add(-time.Minute), now.Add(48*time.Hour)))
	path := "/teacher/assignments/" + assignment
	moved := step("assignment.rescheduled", func() {
		body := windowInput(version, class, now.Add(-time.Minute), now.Add(72*time.Hour), nil)
		teacher.must(http.StatusOK, http.MethodPatch, path, body)
	})
	if params := moved["params"].(map[string]any); params["closesAt"] != rfc3339(now.Add(72*time.Hour).UTC()) {
		t.Errorf("the moved dates read %v", params)
	}
	session := student.must(http.StatusOK, http.MethodPost, "/app/assignments/"+assignment+"/attempts", nil)
	attempt := "/teacher/attempts/" + id(session["attempt"].(map[string]any))
	extended := step("attempt.extended", func() { post(http.StatusOK, attempt+"/extend", map[string]any{"minutes": 10, "reason": reason}) })
	if params := extended["params"].(map[string]any); params["minutes"] != 10.0 {
		t.Errorf("the extension reads %v", params)
	}
	step("attempt.reset", func() { post(http.StatusOK, attempt+"/reset", map[string]any{"reason": reason}) })
	unwanted := "/teacher/assignments/" + id(windowed(teacher, version, class, now.Add(-time.Minute), now.Add(48*time.Hour)))
	deleted := step("assignment.deleted", func() {
		teacher.must(http.StatusOK, http.MethodPatch, unwanted, windowInput(version, class, now.Add(-time.Minute), now.Add(48*time.Hour), func(in map[string]any) { in["closeNow"] = true }))
		teacher.must(http.StatusNoContent, http.MethodDelete, unwanted, nil)
	})
	if deleted["target"] != nil {
		t.Errorf("the notice of a deleted assignment opens %v", deleted["target"])
	}
	step("class.removed", func() { teacher.must(http.StatusNoContent, http.MethodDelete, member+"/"+id(me), nil) })
	for _, item := range student.items(t) {
		if strings.Contains(jsonNumber(item), reason) {
			t.Errorf("%v names the teacher's reason", item)
		}
	}

	d, sender := w.dispatcherAt(t, time.Now().Add(11*time.Minute))
	drain(t, d)
	emails := func() (out []string) {
		for _, m := range sender.to(me["email"].(string)) {
			out = append(out, m.Text)
		}
		return out
	}
	if got := emails(); len(got) > 3 || strings.Contains(strings.Join(got, ""), reason) {
		t.Errorf("the day's emails are %d, want at most three without the reason:\n%s", len(got), strings.Join(got, "\n---\n"))
	}
	want := []string{"class.enrolled", "assignment.rescheduled", "attempt.extended", "attempt.reset", "assignment.deleted", "class.removed"}
	if !reflect.DeepEqual(heard, want) {
		t.Errorf("heard %q", heard)
	}
}
