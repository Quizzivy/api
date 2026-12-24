//go:build integration

package repositories_test

import (
	"slices"
	"testing"
	"time"

	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/email"
)

var saigon = time.FixedZone("ICT", 7*3600)

func (w *dueWorld) joinedAt(class, user string, when time.Time) {
	w.t.Helper()
	w.exec(`UPDATE app.class_members SET joined_at = $3 WHERE class_id = $1::uuid AND user_id = $2::uuid`, class, user, when)
}

// TestATestThatClosedWithoutAPaperIsToldTheNextMorningOnce fails when a student
// who did not hand in is told before their own seven in the morning, twice, or
// not at all, in the bell or by email; and when somebody is told who handed in,
// whose paper was voided, who joined after the close, whose close is later, or
// whose account is disabled.
func TestATestThatClosedWithoutAPaperIsToldTheNextMorningOnce(t *testing.T) {
	w := newFarWorld(t)
	evening := time.Date(far.Year(), far.Month(), far.Day(), 21, 0, 0, 0, saigon)
	morning := time.Date(far.Year(), far.Month(), far.Day()+1, 7, 0, 0, 0, saigon)
	a := w.assignment(spec{opens: evening.Add(-72 * time.Hour), closes: evening})
	others := map[string]string{}
	for _, who := range []string{"handed in", "voided", "late joiner", "own close", "disabled"} {
		others[who] = w.user("student")
		w.join(w.class, others[who])
	}
	w.attempt(a, others["handed in"], "submitted", evening.Add(-time.Hour))
	w.attempt(a, others["voided"], "voided", evening.Add(-time.Hour))
	w.joinedAt(w.class, others["late joiner"], evening.Add(time.Hour))
	later := evening.Add(24 * time.Hour)
	w.override(a, others["own close"], &later, 0)
	w.disabled(others["disabled"])
	began := w.user("student")
	w.join(w.class, began)
	w.attempt(a, began, "voided", evening.Add(-time.Hour))
	w.exec(`UPDATE app.attempts SET submitted_at = NULL WHERE student_id = $1::uuid`, began)

	app := w.scheduler(nil)
	sameMoment(t, "the next morning", w.upcoming(evening.Add(time.Minute)).Missed, morning)
	w.runDue(app, morning.Add(-time.Minute))
	key := domain.MissedKey(a, evening)
	if got := w.bell(w.student); slices.Contains(got, key) {
		t.Fatalf("a minute before seven the bell has %v", got)
	}
	w.runDue(app, morning)
	w.runDue(app, morning.Add(time.Minute))
	for _, who := range []string{w.student, began} {
		if got := w.bell(who); !slices.Contains(got, key) {
			t.Errorf("at seven the bell has %v, want %s", got, key)
		}
	}
	mail := domain.MissedEmailKey(a, w.student, evening)
	var q queued
	for _, row := range w.outbox(w.student) {
		if row.key == mail {
			q = row
		}
	}
	p, send := w.prepared(w.student, q, morning)
	got, _ := p.(email.AssignmentMissedParams)
	if !send || got.AssignmentID != a || !got.ClosesAt.Equal(evening) || got.TeacherName != "Thành viên" || got.Title == "" {
		t.Errorf("the email says %+v (send %v)", got, send)
	}
	for who, id := range others {
		if got := w.bell(id); slices.Contains(got, key) || slices.Contains(keysIn(w.outbox(id)), domain.MissedEmailKey(a, id, evening)) {
			t.Errorf("%s was told they missed it: %v", who, got)
		}
	}
	w.runDue(app, morning.Add(24*time.Hour))
	if got := w.bell(others["own close"]); !slices.Contains(got, domain.MissedKey(a, later)) {
		t.Errorf("the student with a later close has %v, want the morning after that one", got)
	}

	w.exec(`UPDATE app.assignments SET closes_at = $2 WHERE id = $1::uuid`, a, morning.Add(48*time.Hour))
	if _, send := w.prepared(w.student, q, morning.Add(time.Hour)); send {
		t.Error("a test that was opened again is emailed as missed")
	}
}

// TestTheMorningAfterIsTheStudentsOwn fails when the seven o'clock is the
// centre's, and when a test that closed in the night waits a day more.
func TestTheMorningAfterIsTheStudentsOwn(t *testing.T) {
	w := newFarWorld(t)
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE app.users SET time_zone = 'Europe/Paris' WHERE id = $1::uuid`, w.student)
	night := time.Date(far.Year(), far.Month(), far.Day(), 1, 30, 0, 0, paris)
	seven := time.Date(far.Year(), far.Month(), far.Day(), 7, 0, 0, 0, paris)
	a := w.assignment(spec{opens: night.Add(-72 * time.Hour), closes: night})
	if got := keysOf(ofKind(w.dueAt(w.student, seven.Add(-time.Second)), domain.AssignmentMissed)); len(got) != 0 {
		t.Errorf("before seven in Paris the student is told %v", got)
	}
	if got := keysOf(ofKind(w.dueAt(w.student, seven), domain.AssignmentMissed)); !slices.Equal(got, []string{domain.MissedKey(a, night)}) {
		t.Errorf("at seven in Paris the student is told %v", got)
	}
	if got := ofKind(w.dueAt(w.student, seven.Add(domain.DueLookback)), domain.AssignmentMissed); len(got) != 0 {
		t.Errorf("a week later it is made up: %v", got)
	}
}

// TestAMissedLessonOfACourseIsNotAMissedTest fails when the test a course's
// lesson gives, which has no close of its own, is told as missed.
func TestAMissedLessonOfACourseIsNotAMissedTest(t *testing.T) {
	w := newFarWorld(t)
	a := w.assignment(spec{opens: far.Add(-72 * time.Hour), closes: far})
	w.ofACourse(a)
	if got := ofKind(w.dueAt(w.student, far.Add(30*time.Hour)), domain.AssignmentMissed); len(got) != 0 {
		t.Errorf("a lesson's test is told as missed: %v", got)
	}
	if at := w.upcoming(far).Missed; !at.IsZero() {
		t.Errorf("the scheduler waits for it at %v", at)
	}
}
