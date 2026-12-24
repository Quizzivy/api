//go:build integration

package repositories_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/core/adapters"
	"quizzivy/internal/modules/notifications/application"
	"quizzivy/internal/modules/notifications/application/command"
	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/email"
)

const teacherName = "Cô Thương"

// tell is what a producer hands Notify: the item and, at when, its email.
func (w *dueWorld) tell(n domain.Notice, when time.Time) {
	w.t.Helper()
	if err := n.Validate(); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.store.Upsert(context.Background(), n); err != nil {
		w.t.Fatal(err)
	}
	w.mail(n, when)
}

func about(user, assignment, key string, p domain.Params, merge domain.Merge) domain.Notice {
	return domain.Notice{UserID: user, Kind: p.Kind(), Params: p, Target: &domain.Target{Route: domain.RouteStudentAssignment, AssignmentID: assignment}, DedupeKey: key, Merge: merge}
}

// prepared is the email q as the dispatcher would send it to user at now, and
// false for one its Preparer drops.
func (w *dueWorld) prepared(user string, q queued, now time.Time) (email.Params, bool) {
	w.t.Helper()
	params, err := email.DecodeParams(email.Template(q.template), []byte(q.params))
	if err != nil {
		w.t.Fatal(err)
	}
	p, send, err := adapters.NotificationPreparers(w.mailStore(), nil)[email.Template(q.template)].Prepare(context.Background(), email.Draft{ToUserID: user, Params: params, Now: now})
	if err != nil {
		w.t.Fatal(err)
	}
	return p, send
}

func (w *dueWorld) one(user, template string) queued {
	w.t.Helper()
	got := w.outbox(user)
	if len(got) != 1 || got[0].template != template {
		w.t.Fatalf("the student's queue is %+v, want one %s", got, template)
	}
	return got[0]
}

func (w *dueWorld) sent(q queued, when time.Time) {
	w.t.Helper()
	w.exec(`UPDATE app.email_outbox SET sent_at = $2 WHERE dedupe_key = $1`, q.key, when)
}

// TestSeveralMovesOfAWindowAreOneEmailWithTheDatesAsTheyThenStand fails when a
// second move within ten minutes writes a second email, when the email says the
// first move's dates, or when a move after it was sent is not told.
func TestSeveralMovesOfAWindowAreOneEmailWithTheDatesAsTheyThenStand(t *testing.T) {
	w := newDueWorld(t)
	a := w.assignment(spec{opens: at(-time.Hour), closes: at(48 * time.Hour)})
	move := func(closes time.Time, when time.Time) {
		w.exec(`UPDATE app.assignments SET closes_at = $2 WHERE id = $1::uuid`, a, closes)
		w.tell(about(w.student, a, domain.RescheduledKey(a), domain.Rescheduled{Title: "Đề", OpensAt: at(-time.Hour), ClosesAt: closes, TeacherName: teacherName}, domain.Renew), when)
	}
	move(at(72*time.Hour), w.now)
	move(at(96*time.Hour), at(4*time.Minute))
	q := w.one(w.student, string(email.AssignmentRescheduled))
	if !q.deliverAfter.Equal(at(10 * time.Minute)) {
		t.Errorf("the email is due at %v, want ten minutes after the first move", q.deliverAfter)
	}
	if strings.Contains(q.params, "Đề") || strings.Contains(q.params, teacherName) {
		t.Errorf("the row holds what it says: %s", q.params)
	}
	p, send := w.prepared(w.student, q, at(10*time.Minute))
	got, _ := p.(email.AssignmentRescheduledParams)
	if !send || got.Title != "Đề kiểm tra Unit 5" || got.TeacherName != teacherName || !got.ClosesAt.Equal(at(96*time.Hour)) || !got.OpensAt.IsZero() {
		t.Errorf("the email says %+v (send %v)", got, send)
	}
	if items := w.bell(w.student); len(items) != 1 {
		t.Errorf("the bell has %v, want one item", items)
	}

	w.sent(q, at(10*time.Minute))
	move(at(24*time.Hour), at(30*time.Minute))
	again := w.one(w.student, string(email.AssignmentRescheduled))
	if again.key == q.key {
		t.Error("a move after the email was sent reused its row")
	}
	w.exec(`UPDATE app.assignments SET opens_at = $2 WHERE id = $1::uuid`, a, at(5*time.Hour))
	if p, _ := w.prepared(w.student, again, at(40*time.Minute)); !p.(email.AssignmentRescheduledParams).OpensAt.Equal(at(5 * time.Hour)) {
		t.Errorf("a window still ahead says %+v, want when it opens", p)
	}
	w.attempt(a, w.student, "submitted", at(35*time.Minute))
	if _, send := w.prepared(w.student, again, at(40*time.Minute)); send {
		t.Error("a student who handed in meanwhile is told of the new dates")
	}
}

// TestAChangeOfWhatTheDigestHoldsIsWeighedAgain fails when an email held for
// the next morning keeps a later change waiting with it: the close it now names
// may come before that morning.
func TestAChangeOfWhatTheDigestHoldsIsWeighedAgain(t *testing.T) {
	w := newDueWorld(t)
	a := w.assignment(spec{opens: at(-time.Hour), closes: at(48 * time.Hour)})
	n := about(w.student, a, domain.RescheduledKey(a), domain.Rescheduled{Title: "Đề", OpensAt: at(-time.Hour), ClosesAt: at(6 * time.Hour), TeacherName: teacherName}, domain.Renew)
	w.tell(n, w.now)
	w.exec(`UPDATE app.email_outbox SET held_by = 'digest', deliver_after = $2 WHERE to_user_id = $1::uuid`, w.student, at(20*time.Hour))
	w.tell(n, at(time.Hour))
	if q := w.one(w.student, string(email.AssignmentRescheduled)); !q.deliverAfter.Equal(at(70 * time.Minute)) {
		t.Errorf("the held email is due at %v, want ten minutes after the change", q.deliverAfter)
	}
	if w.id(`SELECT coalesce(held_by, 'none') FROM app.email_outbox WHERE to_user_id = $1::uuid`, w.student) != "none" {
		t.Error("the row still waits for the digest")
	}
}

// TestTheEmailsAboutAStudentsOwnWorkAreDroppedOnceUntrue walks each of the
// other emails of T-V11.14: what it says when it is sent, who did it, and what
// makes it no longer worth sending.
func TestTheEmailsAboutAStudentsOwnWorkAreDroppedOnceUntrue(t *testing.T) {
	type c struct {
		notice func(w *dueWorld, a, attempt string) domain.Notice
		status string
		says   func(t *testing.T, p email.Params, a, attempt string)
		undo   func(w *dueWorld, a, attempt string)
	}
	closes := at(48 * time.Hour)
	on := func(n domain.Notice, attempt string) domain.Notice { n.AttemptID = attempt; return n }
	for name, c := range map[string]c{
		"assignment_extended": {
			notice: func(w *dueWorld, a, _ string) domain.Notice {
				return about(w.student, a, domain.ExtendedKey(a), domain.Extended{Title: "Đề", ClosesAt: closes, TeacherName: teacherName}, domain.Replace)
			},
			says: func(t *testing.T, p email.Params, _, _ string) {
				if got := p.(email.AssignmentExtendedParams); got.TeacherName != teacherName || !got.ClosesAt.Equal(closes) {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, a, _ string) {
				w.exec(`UPDATE app.assignments SET closed_at = $2 WHERE id = $1::uuid`, a, w.now)
			},
		},
		"assignment_reopened": {
			notice: func(w *dueWorld, a, _ string) domain.Notice {
				return about(w.student, a, domain.ReopenedKey(a), domain.Reopened{Title: "Đề", ClosesAt: closes, TeacherName: teacherName}, domain.Renew)
			},
			says: func(t *testing.T, p email.Params, _, _ string) {
				if got := p.(email.AssignmentReopenedParams); got.TeacherName != teacherName || !got.ClosesAt.Equal(closes) || got.Title == "" {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, a, _ string) { w.attempt(a, w.student, "submitted", w.now) },
		},
		"assignment_deleted": {
			notice: func(w *dueWorld, a, _ string) domain.Notice {
				n := about(w.student, a, domain.DeletedKey(a), domain.Deleted{Title: "Đề đã xoá", TeacherName: teacherName}, domain.Replace)
				n.Target = nil
				return n
			},
			says: func(t *testing.T, p email.Params, a, _ string) {
				if got := p.(email.AssignmentDeletedParams); got.TeacherName != teacherName || got.Title != "Đề đã xoá" || got.AssignmentID != a {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, _, _ string) { w.disabled(w.student) },
		},
		"attempt_extended": {
			status: "in_progress",
			notice: func(w *dueWorld, a, attempt string) domain.Notice {
				return on(about(w.student, a, domain.MoreTimeKey(attempt), domain.MoreTime{Title: "Đề", Minutes: 15, TeacherName: teacherName}, domain.Renew), attempt)
			},
			says: func(t *testing.T, p email.Params, a, _ string) {
				if got := p.(email.AttemptExtendedParams); got.TeacherName != teacherName || got.Minutes != 15 || got.AssignmentID != a || !got.Deadline.Equal(at(time.Hour)) {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, _, attempt string) {
				w.exec(`UPDATE app.attempts SET status = 'submitted', submitted_at = $2 WHERE id = $1::uuid`, attempt, w.now)
			},
		},
		"attempt_reset": {
			status: "voided",
			notice: func(w *dueWorld, a, attempt string) domain.Notice {
				return on(about(w.student, a, domain.ResetKey(attempt), domain.Reset{Title: "Đề", TeacherName: teacherName}, domain.Replace), attempt)
			},
			says: func(t *testing.T, p email.Params, a, _ string) {
				if got := p.(email.AttemptResetParams); got.TeacherName != teacherName || got.AssignmentID != a || !got.ClosesAt.Equal(closes) {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, a, _ string) { w.attempt(a, w.student, "in_progress", at(3*time.Hour)) },
		},
		"attempt_voided": {
			status: "voided",
			notice: func(w *dueWorld, a, attempt string) domain.Notice {
				return on(about(w.student, a, domain.VoidedKey(attempt), domain.Voided{Title: "Đề", TeacherName: teacherName}, domain.Replace), attempt)
			},
			says: func(t *testing.T, p email.Params, a, _ string) {
				if got := p.(email.AttemptVoidedParams); got.TeacherName != teacherName || got.AssignmentID != a || got.Title != "Đề kiểm tra Unit 5" {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, _, _ string) { w.disabled(w.student) },
		},
		"result_changed": {
			status: "graded",
			notice: func(w *dueWorld, a, attempt string) domain.Notice {
				w.exec(`UPDATE app.attempts SET score_earned = 7.25, score_total = 10 WHERE id = $1::uuid`, attempt)
				n := about(w.student, a, domain.MarkChangedKey(attempt), domain.MarkChanged{Title: "Đề", PreviousScore: 6.5, Score: 7, MaxScore: 10, TeacherName: teacherName}, domain.Since)
				n.Target = &domain.Target{Route: domain.RouteResult, AttemptID: attempt, AssignmentID: a}
				return n
			},
			says: func(t *testing.T, p email.Params, _, attempt string) {
				if got := p.(email.ResultChangedParams); got.TeacherName != teacherName || got.PreviousScore != 6.5 || got.Score != 7.25 || got.MaxScore != 10 || got.AttemptID != attempt {
					t.Errorf("it says %+v", got)
				}
			},
			undo: func(w *dueWorld, a, _ string) {
				w.exec(`UPDATE app.assignments SET review_show_score = false WHERE id = $1::uuid`, a)
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newDueWorld(t)
			a := w.assignment(spec{opens: at(-3 * time.Hour), closes: closes, maxAttempts: 2})
			attempt := ""
			if c.status != "" {
				attempt = w.attempt(a, w.student, c.status, at(time.Hour))
			}
			w.tell(c.notice(w, a, attempt), w.now)
			q := w.one(w.student, name)
			var stored map[string]any
			if err := json.Unmarshal([]byte(q.params), &stored); err != nil {
				t.Fatal(err)
			}
			for field := range stored {
				if field != "assignmentId" && field != "attemptId" && field != "minutes" {
					t.Errorf("the row stores %s: %s", field, q.params)
				}
			}
			p, send := w.prepared(w.student, q, at(time.Minute))
			if !send {
				t.Fatal("it is dropped while it is true")
			}
			c.says(t, p, a, attempt)
			c.undo(w, a, attempt)
			if p, send := w.prepared(w.student, q, at(2*time.Minute)); send {
				t.Errorf("it is sent once it is no longer true: %+v", p)
			}
		})
	}
}

// TestAChangedMarkIsOneNoticeFromTheMarkBeforeTheFirst fails when several saves
// within ten minutes leave the mark between them as the one before, when a
// later save joins a notice older than that, or when a mark put back is told.
func TestAChangedMarkIsOneNoticeFromTheMarkBeforeTheFirst(t *testing.T) {
	pool := newPool(t)
	app := over(pool)
	user := newUser(t, pool, "student")
	const key = "mark_changed:0192a7c0-0000-7000-8000-000000000011"
	change := func(from, to float64) {
		t.Helper()
		notify(t, app, user, key, domain.MarkChanged{Title: "Đề", PreviousScore: from, Score: to, MaxScore: 10, TeacherName: teacherName}, domain.Since)
	}
	says := func(from, to float64) stored {
		t.Helper()
		row := theRow(t, pool, user)
		if row.params["previousScore"] != from || row.params["score"] != to || row.readAt != nil {
			t.Fatalf("the notice says %v, read at %v; want from %v to %v, unread", row.params, row.readAt, from, to)
		}
		return row
	}
	change(6, 7)
	first := says(6, 7)
	if _, err := pool.Exec(context.Background(), `UPDATE app.notifications SET read_at = now() WHERE id = $1::uuid`, first.id); err != nil {
		t.Fatal(err)
	}
	change(7, 8.5)
	if joined := says(6, 8.5); joined.id != first.id || !joined.createdAt.Equal(first.createdAt) {
		t.Error("a change within ten minutes moved the notice, so the next would find it younger than it is")
	}
	if _, err := pool.Exec(context.Background(), `UPDATE app.notifications SET created_at = created_at - interval '11 minutes' WHERE id = $1::uuid`, first.id); err != nil {
		t.Fatal(err)
	}
	change(8.5, 9)
	if later := says(8.5, 9); later.id == first.id {
		t.Error("a change after ten minutes is not a notice of its own")
	}
	change(9, 8.5)
	if rows := rowsOf(t, pool, user); len(rows) != 0 {
		t.Errorf("a mark put back where it was leaves %+v", rows)
	}
	change(8.5, 4)
	says(8.5, 4)
}

// TestANoticeRenewedWithoutACountGetsNone fails when renewing a notice that
// carries no count stores one, which its kind's readers do not expect.
func TestANoticeRenewedWithoutACountGetsNone(t *testing.T) {
	pool := newPool(t)
	app := over(pool)
	user := newUser(t, pool, "student")
	for range 2 {
		notify(t, app, user, "reopened:x", domain.Reopened{Title: "Đề", ClosesAt: instant, TeacherName: teacherName}, domain.Renew)
	}
	if row := theRow(t, pool, user); row.params["count"] != nil || row.params["title"] != "Đề" {
		t.Errorf("the notice holds %v", row.params)
	}
}

// TestAMarkChangedTwiceIsEmailedOnce runs both channels through Notify.
func TestAMarkChangedTwiceIsEmailedOnce(t *testing.T) {
	w := newDueWorld(t)
	a := w.assignment(spec{opens: at(-3 * time.Hour), closes: at(48 * time.Hour)})
	attempt := w.attempt(a, w.student, "graded", at(-time.Hour))
	app := application.New(w.store).WithMail(w.mailer(nil))
	app.SetClock(func() time.Time { return w.now })
	change := func(from, to float64) {
		t.Helper()
		w.exec(`UPDATE app.attempts SET score_earned = $2, score_total = 10 WHERE id = $1::uuid`, attempt, to)
		if _, err := app.Commands.Notify.Handle(context.Background(), command.Notify{
			UserID: w.student, Kind: domain.ResultChanged, Params: domain.MarkChanged{Title: "Đề", PreviousScore: from, Score: to, MaxScore: 10, TeacherName: teacherName},
			Target: &domain.Target{Route: domain.RouteResult, AttemptID: attempt}, DedupeKey: domain.MarkChangedKey(attempt), Merge: domain.Since,
		}); err != nil {
			t.Fatal(err)
		}
	}
	change(6, 7)
	change(7, 8)
	q := w.one(w.student, string(email.ResultChanged))
	if !q.deliverAfter.Equal(at(10 * time.Minute)) {
		t.Errorf("the email is due at %v, want ten minutes after the first change", q.deliverAfter)
	}
	if p, send := w.prepared(w.student, q, at(10*time.Minute)); !send || p.(email.ResultChangedParams).PreviousScore != 6 || p.(email.ResultChangedParams).Score != 8 {
		t.Errorf("the email says %+v (send %v), want 6 to 8", p, send)
	}
	change(8, 6)
	if _, send := w.prepared(w.student, q, at(10*time.Minute)); send {
		t.Error("a mark put back where it was is emailed")
	}
}
