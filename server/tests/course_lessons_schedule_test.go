//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// givenLesson is a teacher's class with an ordinary assignment beside a
// course's test lesson, both open for the same hours.
type givenLesson struct {
	w                *world
	teacher, student *client
	class            string
	ordinary, lesson string
	course, lessonID string
	closes           time.Time
}

func (g givenLesson) move(opens, closes time.Duration) time.Time {
	g.w.t.Helper()
	now := time.Now()
	if _, err := g.w.pool.Exec(context.Background(), `UPDATE app.assignments
		   SET published_at = $2, opens_at = $2, closes_at = $3::timestamptz - CASE WHEN id = $4 THEN interval '1 minute' ELSE interval '0' END
		 WHERE id = ANY($1::uuid[])`, []string{g.ordinary, g.lesson}, now.Add(opens), now.Add(closes), g.lesson); err != nil {
		g.w.t.Fatal(err)
	}
	return now.Add(closes)
}

func giveLesson(t *testing.T) givenLesson {
	w := boot(t)
	g := givenLesson{w: w, teacher: w.signedIn(w.teacher())}
	g.class = g.teacher.class("Lớp khoá học " + nonce(t))
	g.student = w.enrolledStudent(g.teacher, g.class)
	_, version := g.teacher.publishedVersion("Đề giao thường " + nonce(t))
	g.ordinary = id(g.teacher.assign(version, g.class))

	test, _ := g.teacher.publishedVersion("Đề của bài học " + nonce(t))
	g.course = id(g.teacher.must(http.StatusCreated, http.MethodPost, "/teacher/courses", map[string]any{"title": "Khoá học " + nonce(t)}))
	unit := id(g.teacher.must(http.StatusCreated, http.MethodPost, "/teacher/courses/"+g.course+"/units", map[string]any{"title": "Chương 1", "releaseRule": "open"}))
	g.lessonID = id(g.teacher.must(http.StatusCreated, http.MethodPost, "/teacher/units/"+unit+"/lessons", map[string]any{"kind": "test", "title": "Kiểm tra"}))
	g.teacher.must(http.StatusOK, http.MethodPatch, "/teacher/lessons/"+g.lessonID, map[string]any{"testId": test})
	g.teacher.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+g.course+"/publish", map[string]any{"withFinishedDrafts": true})
	g.teacher.must(http.StatusOK, http.MethodPost, "/teacher/courses/"+g.course+"/classes", map[string]any{
		"classIds": []string{g.class}, "startsOn": scheduleDay(-1), "pace": "self_paced",
	})
	if err := w.pool.QueryRow(context.Background(), `SELECT id::text FROM app.assignments WHERE course_lesson_id = $1`, g.lessonID).Scan(&g.lesson); err != nil {
		t.Fatal(err)
	}
	g.closes = g.move(-3*time.Hour, 50*time.Minute)
	return g
}

func at(body any, keys ...string) any {
	for _, key := range keys {
		object, ok := body.(map[string]any)
		if !ok {
			return nil
		}
		body = object[key]
	}
	return body
}

func TestACoursesLessonStaysOutOfWhatDescribesTheClassesTests(t *testing.T) {
	g := giveLesson(t)
	day := g.closes.UTC().Add(7 * time.Hour).Format(time.DateOnly)

	for what, read := range map[string]struct {
		by   *client
		path string
	}{
		"the student's assignments":     {g.student, "/app/assignments"},
		"the student's week":            {g.student, "/app/week?start=" + day},
		"the student's notifications":   {g.student, "/me/notifications"},
		"the teacher's notifications":   {g.teacher, "/me/notifications"},
		"the teacher's calendar":        {g.teacher, "/teacher/calendar?from=" + scheduleDay(-1) + "&to=" + scheduleDay(2)},
		"the dashboard's day":           {g.teacher, "/teacher/dashboard"},
		"the class's gradebook columns": {g.teacher, "/teacher/gradebook?classId=" + g.class},
	} {
		if !lists(t, read.by, read.path, g.ordinary) {
			t.Errorf("%s: the ordinary assignment is missing", what)
		}
		if lists(t, read.by, read.path, g.lesson) {
			t.Errorf("%s: the course's lesson is there", what)
		}
	}
	if summary := g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/summary", nil); summary["liveAssignments"] != float64(1) {
		t.Errorf("the teacher's count of live assignments is %v, want 1", summary["liveAssignments"])
	}
	if soon := g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/dashboard", nil)["closingSoon"]; soon != float64(1) {
		t.Errorf("%v assignments close within a day, want 1", soon)
	}
	if !lists(t, g.teacher, "/teacher/assignments", g.lesson) {
		t.Error("the teacher's assignments leave the course's lesson out")
	}

	session := g.student.must(http.StatusOK, http.MethodPost, "/app/assignments/"+g.lesson+"/attempts", nil)
	if taking := at(g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/dashboard", nil), "takingNow", "students"); taking != float64(0) {
		t.Errorf("%v students are taking a test now, want none", taking)
	}
	g.student.must(http.StatusOK, http.MethodPost, "/app/attempts/"+id(session["attempt"].(map[string]any))+"/submit",
		map[string]any{"sessionId": session["sessionId"], "reason": "manual"})
	if total := at(g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/dashboard", nil), "submissions", "total"); total != float64(0) {
		t.Errorf("the submissions count %v papers, want none", total)
	}
	if lists(t, g.student, "/app/grades", g.lesson) {
		t.Error("the student's grades hold the course's lesson")
	}

	g.move(-3*time.Hour, -time.Minute)
	kpis := at(g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/reports?classId="+g.class, nil), "kpis")
	if average, completion := at(kpis, "averageScore", "value"), at(kpis, "completionRate", "value"); average != nil || completion != float64(0) {
		t.Errorf("the reports show an average of %v and %v%% handed in, want none and 0%%", average, completion)
	}
}

func TestAnAssignmentACourseManages(t *testing.T) {
	g := giveLesson(t)
	if link := at(g.teacher.must(http.StatusOK, http.MethodGet, "/teacher/assignments/"+g.lesson, nil), "courseLesson"); at(link, "courseId") != g.course || at(link, "lessonNo") != float64(1) {
		t.Errorf("the teacher reads the assignment's lesson as %v", link)
	}
	if link := at(g.student.must(http.StatusOK, http.MethodGet, "/app/assignments/"+g.lesson, nil), "courseLesson"); at(link, "courseId") != g.course || at(link, "lessonId") != g.lessonID {
		t.Errorf("the student reads the assignment's lesson as %v", link)
	}
	if link := at(g.student.must(http.StatusOK, http.MethodGet, "/app/assignments/"+g.ordinary, nil), "courseLesson"); link != nil {
		t.Errorf("an ordinary assignment names the lesson %v", link)
	}

	g.teacher.must(http.StatusOK, http.MethodPatch, "/teacher/courses/"+g.course+"/classes/"+g.class, map[string]any{"startsOn": scheduleDay(5)})
	if _, err := g.w.pool.Exec(context.Background(), `UPDATE app.course_classes SET started_units = 0 WHERE course_id = $1`, g.course); err != nil {
		t.Fatal(err)
	}
	refused := g.student.must(http.StatusConflict, http.MethodPost, "/app/assignments/"+g.lesson+"/attempts", nil)
	if code := at(refused, "error", "code"); code != "LESSON_LOCKED" {
		t.Errorf("starting before the class does is refused with %v", code)
	}
	g.student.must(http.StatusOK, http.MethodPost, "/app/assignments/"+g.ordinary+"/attempts", nil)
}
