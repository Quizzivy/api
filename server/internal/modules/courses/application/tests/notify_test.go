//go:build integration

package application_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/courses/application/query"
	"quizzivy/internal/modules/courses/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/cqrs"
)

type told struct {
	sent []notificationscommand.Notify
	err  error
}

func (n *told) Handle(_ context.Context, cmd notificationscommand.Notify) (cqrs.Nothing, error) {
	if n.err == nil {
		n.sent = append(n.sent, cmd)
	}
	return cqrs.Nothing{}, n.err
}

// classes is the class each student was told of, by student.
func (n *told) classes() map[string]string {
	out := map[string]string{}
	for _, cmd := range n.sent {
		out[cmd.UserID] = cmd.Params.(notificationsdomain.CourseGiven).ClassName
	}
	return out
}

// TestTheStudentsACourseReachesAreToldOnce fails when a student is told of a
// course they had, once per class, or on a disabled account.
func TestTheStudentsACourseReachesAreToldOnce(t *testing.T) {
	w := newWorld(t)
	tell := &told{}
	w.app.WithNotifier(tell, nil)
	course := w.published(w.a, 1)
	first, both, had, disabled := w.user("student", "Một"), w.user("student", "Hai"), w.user("student", "Ba"), w.user("student", "Bốn")
	w.exec(`UPDATE app.users SET disabled_at = now() WHERE id = $1`, disabled)
	earlier := w.class(w.a, "A1 cũ", had)
	morning, evening := w.class(w.a, "B1 sáng", both, first, had, disabled), w.class(w.a, "B1 tối", both)

	if _, err := w.add(by(w.a), course, settings(day(12, 20), domain.SelfPaced), earlier); err != nil {
		t.Fatal(err)
	}
	if got, want := tell.classes(), map[string]string{had: "A1 cũ"}; len(tell.sent) != 1 || !reflect.DeepEqual(got, want) {
		t.Fatalf("the first class: told %+v, want %+v", tell.sent, want)
	}
	n := tell.sent[0]
	if want := (notificationsdomain.CourseGiven{Name: "Khoá học", ClassName: "A1 cũ", TeacherName: "Cô An"}); n.Kind != notificationsdomain.CourseAssigned || n.Params != want {
		t.Errorf("notice %+v, want %+v", n, want)
	}
	if *n.Target != (notificationsdomain.Target{Route: notificationsdomain.RouteCourse, CourseID: course}) || n.DedupeKey != "course:"+course || n.Merge != notificationsdomain.Renew {
		t.Errorf("target %+v, key %q, merge %d", *n.Target, n.DedupeKey, n.Merge)
	}

	tell.sent, w.now = nil, w.now.Add(time.Hour)
	if _, err := w.add(by(w.a), course, settings(day(12, 20), domain.SelfPaced), evening, morning, earlier); err != nil {
		t.Fatal(err)
	}
	if got, want := tell.classes(), map[string]string{both: "B1 sáng", first: "B1 sáng"}; len(tell.sent) != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("two more classes: told %+v, want %+v", got, want)
	}
	tell.sent, w.now = nil, w.now.Add(time.Hour)
	if _, err := w.add(by(w.a), course, settings(day(12, 21), domain.SelfPaced), morning); err != nil || len(tell.sent) != 0 {
		t.Errorf("giving it to a class that has it told %+v, %v", tell.sent, err)
	}
}

func TestACourseIsGivenWhenTellingFailsAndNobodyIsToldOfARefusal(t *testing.T) {
	w := newWorld(t)
	var log bytes.Buffer
	tell := &told{}
	w.app.WithNotifier(tell, slog.New(slog.NewTextHandler(&log, nil)))
	course := w.published(w.a, 1)
	mine, other := w.class(w.a, "B1", w.user("student", "Một")), w.class(w.b, "B2", w.user("student", "Hai"))
	if _, err := w.add(by(w.a), course, settings(day(12, 20), domain.SelfPaced), mine, other); !errors.Is(err, domain.ErrClassNotFound) || len(tell.sent) != 0 {
		t.Errorf("a refusal answered %v and told %+v", err, tell.sent)
	}
	tell.err = errors.New("the notifications are away")
	if classes, err := w.add(by(w.a), course, settings(day(12, 20), domain.SelfPaced), mine); err != nil || len(classes) != 1 {
		t.Errorf("giving it answered %+v, %v", classes, err)
	}
	if !strings.Contains(log.String(), "course given") {
		t.Errorf("logged %q", log.String())
	}
}

// TestTheUnitsADayOpensAreCountedAcrossAStudentsCourses reads the day in the
// student's own zone: 18 December begins there while it is still the 17th in UTC.
func TestTheUnitsADayOpensAreCountedAcrossAStudentsCourses(t *testing.T) {
	w := newWorld(t)
	student, nobody := w.user("student", "Một"), w.user("student", "Hai")
	class := w.class(w.a, "B1", student)
	paced, starting := w.published(w.a, 3), w.published(w.a, 2)
	w.exec(`UPDATE app.courses SET title = 'A' WHERE id = $1`, paced)
	w.exec(`UPDATE app.courses SET title = 'B' WHERE id = $1`, starting)
	w.exec(`UPDATE app.course_units SET title = 'Tuần hai' WHERE course_id = $1 AND ordinal = 1`, paced)
	w.now = time.Date(2026, 12, 10, 3, 0, 0, 0, time.UTC)
	if _, err := w.add(by(w.a), paced, settings(day(12, 11), domain.UnitPerWeek), class); err != nil {
		t.Fatal(err)
	}
	if _, err := w.add(by(w.a), starting, settings(day(12, 18), domain.SelfPaced), class); err != nil {
		t.Fatal(err)
	}
	opened := func(user string, at time.Time) query.Opened {
		t.Helper()
		return must[query.Opened](t)(w.app.Queries.OpenedToday.Handle(w.ctx, query.OpenedToday{StudentID: user, Now: at}))
	}
	evening := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	want := query.Opened{Units: 3, Title: "Tuần hai", CourseID: paced}
	for _, at := range []time.Time{time.Date(2026, 12, 17, 17, 0, 0, 0, time.UTC), evening} {
		if got := opened(student, at); got != want {
			t.Errorf("at %s: %+v, want %+v", at, got, want)
		}
	}
	for _, at := range []time.Time{evening.AddDate(0, 0, -1), evening.AddDate(0, 0, 1)} {
		if got := opened(student, at); got != (query.Opened{}) {
			t.Errorf("at %s: %+v, want none", at, got)
		}
	}
	if got := opened(nobody, evening); got != (query.Opened{}) {
		t.Errorf("a student with no course: %+v", got)
	}
}
