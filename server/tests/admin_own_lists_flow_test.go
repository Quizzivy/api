//go:build e2e

package e2e

import (
	"net/http"
	"testing"
)

// In the teacher workspace an Admin's lists and aggregates hold only the
// classes the Admin teaches, as every teacher's do, while another teacher's
// class still opens by id (O-R5.5, Quizzivy/api#127).
func TestAnAdminsTeacherWorkspaceListsOnlyTheirOwnClassesWhileAnotherOpensById(t *testing.T) {
	w := bootWithStorage(t)
	a := w.teacherWorld("cua-minh")
	adminEmail, adminPassword := w.createStaff("admin")
	admin := w.signedIn(adminEmail, adminPassword)
	classID := a.ids["class"]
	week := "/teacher/calendar?from=" + scheduleDay(0) + "&to=" + scheduleDay(14)

	for _, c := range []struct{ path, id, what string }{
		{"/teacher/classes?limit=100", classID, "the class"},
		{"/teacher/students?limit=100", a.student.userID, "the class's student"},
		{"/teacher/attempts?limit=100", a.ids["attempt"], "the student's attempt"},
		{"/teacher/gradebook", classID, "the class's tab"},
		{week, classID, "the class's session"},
		{"/teacher/messages/threads", classID, "the class's channel"},
	} {
		if !lists(t, a.c, c.path, c.id) {
			t.Errorf("the teacher's %s does not hold %s", c.path, c.what)
			continue
		}
		if lists(t, admin, c.path, c.id) {
			t.Errorf("the Admin's %s holds %s, another teacher's", c.path, c.what)
		}
	}

	if got := admin.must(http.StatusOK, http.MethodGet, "/teacher/classes/"+classID, nil); got["id"] != classID {
		t.Errorf("the Admin reading the class by id: %v", got)
	}
	book := admin.must(http.StatusOK, http.MethodGet, "/teacher/gradebook?classId="+classID, nil)
	if shown, _ := book["class"].(map[string]any); shown == nil || shown["id"] != classID {
		t.Errorf("the Admin's gradebook of the class by id shows %v", book["class"])
	}
}
