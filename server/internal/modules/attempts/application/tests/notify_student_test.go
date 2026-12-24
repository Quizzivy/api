//go:build integration

package application_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/modules/attempts/application"
	"quizzivy/internal/modules/attempts/application/command"
	"quizzivy/internal/modules/attempts/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
)

const secretReason = "Nghi chép bài của bạn"

func exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func onlyNotice(t *testing.T, tell *told) notificationscommand.Notify {
	t.Helper()
	if tell.count() != 1 {
		t.Fatalf("told %+v, want one notice", tell.sent)
	}
	return tell.sent[0]
}

// TestAStudentIsToldWhatATeacherDidToTheirAttempt fails when more time, a reset
// or a void is not told, names the reason, opens anything but the assignment,
// or when a reset promises another attempt at a test that has closed.
func TestAStudentIsToldWhatATeacherDidToTheirAttempt(t *testing.T) {
	const teacher = "Cô Hiền"
	reset := func(ctx context.Context, svc *application.Application, req domain.Request, attempt string) error {
		_, err := svc.Commands.Reset.Handle(ctx, command.Reset{Request: req, AttemptID: attempt, Reason: secretReason})
		return err
	}
	void := func(ctx context.Context, svc *application.Application, req domain.Request, attempt string) error {
		_, err := svc.Commands.Void.Handle(ctx, command.Void{Request: req, AttemptID: attempt, Reason: secretReason})
		return err
	}
	for name, c := range map[string]struct {
		status, before string
		do             func(ctx context.Context, svc *application.Application, req domain.Request, attempt string) error
		want           notificationsdomain.Params
		key            string
	}{
		"more time": {
			status: "in_progress",
			do: func(ctx context.Context, svc *application.Application, req domain.Request, attempt string) error {
				_, err := svc.Commands.Extend.Handle(ctx, command.Extend{Request: req, AttemptID: attempt, Minutes: 15, Reason: secretReason})
				return err
			},
			want: notificationsdomain.MoreTime{Title: "Unit 5", Minutes: 15, TeacherName: teacher}, key: "more_time:",
		},
		"reset": {
			status: "submitted", do: reset,
			want: notificationsdomain.Reset{Title: "Unit 5", TeacherName: teacher}, key: "reset:",
		},
		"reset once it has closed": {
			status: "submitted", do: reset, before: `UPDATE app.assignments SET closed_at = now() - interval '1 minute' WHERE id = $1::uuid`,
			want: notificationsdomain.Voided{Title: "Unit 5", TeacherName: teacher}, key: "voided:",
		},
		"voided": {
			status: "submitted", do: void,
			want: notificationsdomain.Voided{Title: "Unit 5", TeacherName: teacher}, key: "voided:",
		},
		"voided while they sit it": {
			status: "in_progress", do: void,
			want: notificationsdomain.Voided{Title: "Unit 5", TeacherName: teacher}, key: "voided:",
		},
	} {
		t.Run(name, func(t *testing.T) {
			pool := newPool(t)
			p := seedPaper(t, pool, c.status)
			assignment := assignmentOf(t, pool, p.attempt)
			exec(t, pool, `UPDATE app.users SET display_name = $2 WHERE id = $1::uuid`, p.admin, teacher)
			if c.before != "" {
				exec(t, pool, c.before, assignment)
			}
			tell := &told{}
			if err := c.do(t.Context(), announcing(pool, tell, nil), domain.Request{ActorID: p.admin, All: true}, p.attempt); err != nil {
				t.Fatal(err)
			}
			n := onlyNotice(t, tell)
			if n.UserID != p.student || n.Kind != c.want.Kind() || n.Params != c.want {
				t.Errorf("notice %+v, want the student told %+v", n, c.want)
			}
			if want := (notificationsdomain.Target{Route: notificationsdomain.RouteStudentAssignment, AssignmentID: assignment}); *n.Target != want {
				t.Errorf("target %+v, want %+v", *n.Target, want)
			}
			if n.DedupeKey != c.key+p.attempt || n.AttemptID != p.attempt {
				t.Errorf("key %q of attempt %q", n.DedupeKey, n.AttemptID)
			}
		})
	}
}

// TestNobodyIsToldOfARefusedInterventionOrOnADisabledAccount fails when a
// refusal tells the student it happened.
func TestNobodyIsToldOfARefusedInterventionOrOnADisabledAccount(t *testing.T) {
	pool := newPool(t)
	p := seedPaper(t, pool, "submitted")
	tell := &told{}
	svc := announcing(pool, tell, nil)
	req := domain.Request{ActorID: p.admin, All: true}
	if _, err := svc.Commands.Extend.Handle(t.Context(), command.Extend{Request: req, AttemptID: p.attempt, Minutes: 5, Reason: secretReason}); !errors.Is(err, domain.ErrAttemptClosed) {
		t.Fatalf("extending a closed paper: %v", err)
	}
	if _, err := svc.Commands.Void.Handle(t.Context(), command.Void{Request: req, AttemptID: p.attempt}); err == nil {
		t.Fatal("a void without a reason passed")
	}
	exec(t, pool, `UPDATE app.users SET disabled_at = now() WHERE id = $1::uuid`, p.student)
	if _, err := svc.Commands.Void.Handle(t.Context(), command.Void{Request: req, AttemptID: p.attempt, Reason: secretReason}); err != nil {
		t.Fatal(err)
	}
	if tell.count() != 0 {
		t.Errorf("told %+v", tell.sent)
	}
}

// TestAnInterventionStandsWhenTellingFails fails when the notifications module
// being away undoes it, or answers for it.
func TestAnInterventionStandsWhenTellingFails(t *testing.T) {
	pool := newPool(t)
	p := seedPaper(t, pool, "submitted")
	var log bytes.Buffer
	voided, err := announcing(pool, &told{err: errNotifierDown}, &log).Commands.Void.Handle(t.Context(),
		command.Void{Request: domain.Request{ActorID: p.admin, All: true}, AttemptID: p.attempt, Reason: secretReason})
	if err != nil || voided.Status != domain.Voided {
		t.Errorf("the void answered %+v, %v", voided, err)
	}
	if !strings.Contains(log.String(), "announcement not delivered") || strings.Contains(log.String(), secretReason) {
		t.Errorf("logged %q, want the failure and never the reason", log.String())
	}
}

// TestANewMarkOnAGradedPaperIsToldWhileThePolicyShowsIt fails when the first
// marks of a paper are told as a change, when marks that leave the total alone
// are, when a student reads a score their review policy hides, or when the
// change is told as another result being ready.
func TestANewMarkOnAGradedPaperIsToldWhileThePolicyShowsIt(t *testing.T) {
	pool := newPool(t)
	p := seedPaper(t, pool, "submitted")
	assignment := assignmentOf(t, pool, p.attempt)
	tell := &told{}
	svc := announcing(pool, tell, nil)
	mark := func(points float64, words string) {
		t.Helper()
		if _, err := svc.Commands.Grade.Handle(t.Context(), command.Grade{
			AttemptID: p.attempt, GraderID: p.admin, Scope: everyone, Items: []domain.GradeItem{{QuestionID: p.essay, Points: pts(points), Comment: comment(words)}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	mark(2.5, "Tốt")
	mark(3, "Tốt")
	if tell.count() != 0 {
		t.Fatalf("marks on a paper still being graded told %+v", tell.sent)
	}
	if _, err := svc.Commands.Finish.Handle(t.Context(), command.Finish{AttemptID: p.attempt, Scope: everyone}); err != nil {
		t.Fatal(err)
	}
	tell.sent = nil

	mark(3, "Tốt hơn lần trước")
	if tell.count() != 0 {
		t.Fatalf("another comment under the same mark told %+v", tell.sent)
	}
	mark(4.25, "Tốt hơn lần trước")
	n := onlyNotice(t, tell)
	if want := (notificationsdomain.MarkChanged{Title: "Unit 5", PreviousScore: 8, Score: 9.25, MaxScore: 10, TeacherName: "Giáo viên"}); n.UserID != p.student || n.Params != want {
		t.Errorf("notice %+v, want %+v", n, want)
	}
	if want := (notificationsdomain.Target{Route: notificationsdomain.RouteResult, AttemptID: p.attempt, AssignmentID: assignment}); *n.Target != want || n.DedupeKey != "mark_changed:"+p.attempt || n.Merge != notificationsdomain.Since {
		t.Errorf("target %+v, key %q, merge %d", *n.Target, n.DedupeKey, n.Merge)
	}
	if _, err := svc.Commands.Finish.Handle(t.Context(), command.Finish{AttemptID: p.attempt, Scope: everyone}); err != nil {
		t.Fatal(err)
	}
	if tell.count() != 1 {
		t.Errorf("declaring it graded again told %+v", tell.sent)
	}

	tell.sent = nil
	for _, hidden := range []string{`review_show_score = false`, `review_show_score = true, review_release = 'after_close'`} {
		exec(t, pool, `UPDATE app.assignments SET `+hidden+` WHERE id = $1::uuid`, assignment)
		mark(2, "Xem lại")
		mark(1, "Xem lại")
	}
	if tell.count() != 0 {
		t.Errorf("a score the policy hides was told: %+v", tell.sent)
	}
}

// TestTheChangedMarkTheStoreHoldsRunsFromTheFirstMarkToTheLast runs the notices
// into the notifications module itself.
func TestTheChangedMarkTheStoreHoldsRunsFromTheFirstMarkToTheLast(t *testing.T) {
	pool := newPool(t)
	p := seedPaper(t, pool, "submitted")
	svc := announcing(pool, realNotifications(pool).Commands.Notify, nil)
	if err := gradeAndFinish(t, svc, p); err != nil {
		t.Fatal(err)
	}
	held := func() (int, string) {
		t.Helper()
		var n int
		var params *string
		if err := pool.QueryRow(t.Context(), `SELECT count(*), min(params::text) FROM app.notifications WHERE user_id = $1::uuid AND kind = 'result.changed'`, p.student).Scan(&n, &params); err != nil {
			t.Fatal(err)
		}
		if params == nil {
			return n, ""
		}
		return n, *params
	}
	for _, points := range []float64{4, 1.5, 5} {
		if _, err := svc.Commands.Grade.Handle(t.Context(), command.Grade{AttemptID: p.attempt, GraderID: p.admin, Scope: everyone, Items: []domain.GradeItem{{QuestionID: p.essay, Points: pts(points)}}}); err != nil {
			t.Fatal(err)
		}
	}
	if n, params := held(); n != 1 || !strings.Contains(params, `"previousScore": 7.5`) || !strings.Contains(params, `"score": 10`) {
		t.Errorf("the student holds %d: %s, want one, from 7.5 to 10", n, params)
	}
	if _, err := svc.Commands.Grade.Handle(t.Context(), command.Grade{AttemptID: p.attempt, GraderID: p.admin, Scope: everyone, Items: []domain.GradeItem{{QuestionID: p.essay, Points: pts(2.5)}}}); err != nil {
		t.Fatal(err)
	}
	if n, params := held(); n != 0 {
		t.Errorf("a mark put back where it was is still told: %s", params)
	}
}
