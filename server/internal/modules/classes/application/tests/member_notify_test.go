//go:build integration

package application_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"quizzivy/internal/modules/classes/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
)

// TestAStudentPutInAClassOrTakenOutOfItIsToldOnceByName fails when the student
// is not told who did it, when a call that changed nothing tells them again, or
// when the notice opens anything but their classes.
func TestAStudentPutInAClassOrTakenOutOfItIsToldOnceByName(t *testing.T) {
	w := newClassWorld(t)
	ctx := context.Background()
	notices := &joinNotices{}
	w.svc.WithNotifier(notices)
	w.exec(t, `UPDATE app.users SET display_name = 'Thầy Bình' WHERE id = $1`, w.b)
	student := w.user(t, "student", "Học viên", &w.b)
	name := w.id(t, `SELECT name FROM app.classes WHERE id = $1`, w.classB)
	add := func() {
		t.Helper()
		if _, err := w.svc.Commands.AddMember.Handle(ctx, command.AddMember{ClassID: w.classB, UserID: student, Actor: w.who(w.b)}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func() {
		t.Helper()
		if _, err := w.svc.Commands.RemoveMember.Handle(ctx, command.RemoveMember{ClassID: w.classB, UserID: student, Actor: w.who(w.b)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		do   func()
		want notificationsdomain.Params
		key  string
	}{
		{add, notificationsdomain.Enrolled{ClassName: name, TeacherName: "Thầy Bình"}, "enrolled:" + w.classB},
		{remove, notificationsdomain.Removed{ClassName: name, TeacherName: "Thầy Bình"}, "removed:" + w.classB},
	} {
		notices.sent = nil
		step.do()
		step.do()
		if notices.count() != 1 {
			t.Fatalf("%s: %d notices, want one: %+v", step.key, notices.count(), notices.sent)
		}
		n := notices.sent[0]
		if n.UserID != student || n.Kind != step.want.Kind() || n.Params != step.want || n.DedupeKey != step.key || n.Merge != notificationsdomain.Renew {
			t.Errorf("notice %+v, want %+v under %s", n, step.want, step.key)
		}
		if *n.Target != (notificationsdomain.Target{Route: notificationsdomain.RouteStudentClasses}) {
			t.Errorf("target %+v, want the student's classes", *n.Target)
		}
	}
}

func TestNobodyIsToldOfAnArchivedClassOrOnADisabledAccount(t *testing.T) {
	w := newClassWorld(t)
	ctx := context.Background()
	notices := &joinNotices{}
	w.svc.WithNotifier(notices)
	remove := func(student string) {
		t.Helper()
		if _, err := w.svc.Commands.RemoveMember.Handle(ctx, command.RemoveMember{ClassID: w.classA, UserID: student, Actor: w.who(w.a)}); err != nil {
			t.Fatal(err)
		}
	}
	disabled := w.user(t, "student", "Đã khoá", &w.a)
	w.exec(t, `INSERT INTO app.class_members (class_id, user_id, joined_via) VALUES ($1, $2, 'admin')`, w.classA, disabled)
	w.exec(t, `UPDATE app.users SET disabled_at = now() WHERE id = $1`, disabled)
	remove(disabled)
	w.exec(t, `UPDATE app.classes SET archived_at = now() WHERE id = $1`, w.classA)
	remove(w.studentA)
	if notices.count() != 0 {
		t.Errorf("told %+v", notices.sent)
	}
}

func TestAMembershipStandsWhenTellingFails(t *testing.T) {
	w := newClassWorld(t)
	var log bytes.Buffer
	w.svc.WithNotifier(&joinNotices{err: errors.New("the notifications are away")}).WithLogger(slog.New(slog.NewTextHandler(&log, nil)))
	if _, err := w.svc.Commands.RemoveMember.Handle(context.Background(), command.RemoveMember{ClassID: w.classA, UserID: w.studentA, Actor: w.who(w.a)}); err != nil {
		t.Fatalf("the removal answered %v", err)
	}
	if left := w.id(t, `SELECT count(*)::text FROM app.class_members WHERE class_id = $1 AND user_id = $2`, w.classA, w.studentA); left != "0" {
		t.Error("the student is still in the class")
	}
	if !strings.Contains(log.String(), "removed from a class") {
		t.Errorf("logged %q", log.String())
	}
}
