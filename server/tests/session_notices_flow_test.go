//go:build e2e

package e2e

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/platform/config"
)

// items are the notifications c's bell lists, newest first.
func (c *client) items(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, item := range c.must(http.StatusOK, http.MethodGet, "/me/notifications", nil)["items"].([]any) {
		out = append(out, item.(map[string]any))
	}
	return out
}

// TestAClassHearsThatASessionMoved is T-V11.4 through HTTP and R5's dispatcher:
// an admin moves a teacher's session and cancels another, asking to tell the
// class. The student holds one item with both, the old time and the new; so does
// the class's own teacher; ten minutes later each is sent one email, which links
// to that week on their own host. A change that nobody asked to tell is not told.
func TestAClassHearsThatASessionMoved(t *testing.T) {
	centre, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	w := boot(t, func(c *config.Config) { c.AppLocation = centre })
	teacherEmail, teacherPassword := w.createStaff("teacher")
	teacher := w.signedIn(teacherEmail, teacherPassword)
	admin := w.signedIn(w.createStaff("admin"))
	class := teacher.class("Lớp buổi học " + nonce(t))
	student := w.studentNamed(teacher, class, "Học viên Lịch")
	studentEmail := student.must(http.StatusOK, http.MethodGet, "/auth/me", nil)["email"].(string)
	add := func(day int, body map[string]any) string {
		t.Helper()
		draft := map[string]any{"date": scheduleDay(day), "startTime": "18:00", "durationMinutes": 90, "repeatWeekly": false}
		for k, v := range body {
			draft[k] = v
		}
		return id(teacher.must(http.StatusCreated, http.MethodPost, "/teacher/classes/"+class+"/sessions", draft))
	}
	moved, cancelled := add(7, nil), add(8, nil)
	before := len(student.items(t))
	silent := add(9, nil)
	teacher.must(http.StatusOK, http.MethodPatch, "/teacher/sessions/"+silent, map[string]any{"room": "P.9"})
	if got := len(student.items(t)); got != before {
		t.Fatalf("sessions added and changed without asking to tell the class told the student %d things", got-before)
	}

	admin.must(http.StatusOK, http.MethodPatch, "/teacher/sessions/"+moved, map[string]any{"startTime": "19:30", "room": "P.5", "note": "Mang tai nghe", "notify": true})
	admin.must(http.StatusNoContent, http.MethodDelete, "/teacher/sessions/"+cancelled+"?notify=true", nil)

	for _, reader := range []struct {
		c     *client
		kind  string
		route string
	}{{student, "session.changed", "studentWeek"}, {teacher, "session.changed_by_colleague", "calendar"}} {
		item := reader.c.items(t)[0]
		params, target := item["params"].(map[string]any), item["target"].(map[string]any)
		changes, _ := params["changes"].([]any)
		if item["kind"] != reader.kind || params["count"] != 2.0 || len(changes) != 2 || target["route"] != reader.route || target["date"] != scheduleDay(7) || target["classId"] != class {
			t.Errorf("the bell holds %v", item)
			continue
		}
		first, second := changes[0].(map[string]any), changes[1].(map[string]any)
		if first["change"] != "changed" || first["note"] != "Mang tai nghe" || first["room"] != "P.5" || first["previousStartsAt"] == nil || first["previousStartsAt"] == first["startsAt"] ||
			second["change"] != "cancelled" {
			t.Errorf("the item lists %v and %v", first, second)
		}
	}

	d, early := w.dispatcherAt(t, time.Now().Add(9*time.Minute))
	drain(t, d)
	if len(early.to(studentEmail)) != 0 {
		t.Error("the email is sent before the ten minutes in which changes join it are over")
	}
	d, sender := w.dispatcherAt(t, time.Now().Add(11*time.Minute))
	drain(t, d)
	for address, link := range map[string]string{studentEmail: "/week?start=" + scheduleDay(7), teacherEmail: "/teacher/calendar?week="} {
		var sent []string
		for _, m := range sender.to(address) {
			if strings.Contains(m.Text, link) {
				sent = append(sent, m.Text)
			}
		}
		if len(sent) != 1 || !strings.Contains(sent[0], "19:30") || !strings.Contains(sent[0], "18:00") || !strings.Contains(sent[0], "Mang tai nghe") {
			t.Errorf("the emails with %s are %d: %v", link, len(sent), sent)
		}
	}
}
