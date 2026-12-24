//go:build integration

package repositories_test

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/modules/assignments/application"
	"quizzivy/internal/modules/assignments/application/command"
	"quizzivy/internal/modules/assignments/domain"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
)

// handIn gives student a paper on the assignment, with the status and deadline.
func (w *reachWorld) handIn(t *testing.T, assignment, student, status string, deadline time.Time) {
	t.Helper()
	w.id(t, `INSERT INTO app.attempts
		(assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash, started_at, deadline_at, submitted_at)
		VALUES ($1, (SELECT test_version_id FROM app.assignments WHERE id = $1), $2, 1, $3::app.attempt_status, gen_random_uuid(), 1, sha256('x'::bytea),
		        $4::timestamptz - interval '1 hour', $4, CASE WHEN $3 = 'in_progress' THEN NULL ELSE $4::timestamptz END) RETURNING id::text`,
		assignment, student, status, deadline)
}

// resave saves mineA with the window it has, once change has had its say.
func (w *reachWorld) resave(t *testing.T, app *application.Application, change func(*domain.WriteInput)) domain.Assignment {
	t.Helper()
	in := input(w.versionA, []string{w.classA}, nil)
	if err := w.tx.QueryRow(context.Background(), `SELECT opens_at, closes_at FROM app.assignments WHERE id = $1`, w.mineA).Scan(&in.OpensAt, &in.ClosesAt); err != nil {
		t.Fatal(err)
	}
	change(&in)
	req := as(w.a, false)
	req.ID = w.mineA
	saved, err := app.Commands.Update.Handle(context.Background(), command.Update{Request: req, Input: in})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	return saved
}

func (w *reachWorld) closeNow(t *testing.T, assignment string) {
	t.Helper()
	w.id(t, `UPDATE app.assignments SET published_at = opens_at, closed_at = now() WHERE id = $1 RETURNING id::text`, assignment)
}

// TestMovingAWindowTellsThoseWhoHaveNotHandedInTheirOwnDates fails when a moved
// close tells a student who handed in, whose time ran out, or whose own later
// close it leaves alone, or tells anyone a close that is not theirs.
func TestMovingAWindowTellsThoseWhoHaveNotHandedInTheirOwnDates(t *testing.T) {
	w := newReachWorld(t)
	base := w.closesAt(t, w.mineA)
	taking, done, expired, late, short := w.classmate(t, w.classA, w.a), w.classmate(t, w.classA, w.a), w.classmate(t, w.classA, w.a), w.classmate(t, w.classA, w.a), w.classmate(t, w.classA, w.a)
	w.handIn(t, w.mineA, taking, "in_progress", base)
	w.handIn(t, w.mineA, done, "submitted", time.Now().Add(-time.Minute))
	w.handIn(t, w.mineA, expired, "in_progress", time.Now().Add(-time.Minute))
	w.setOverride(t, w.mineA, late, base.Add(72*time.Hour))
	w.setOverride(t, w.mineA, short, base.Add(time.Hour))
	tell := &told{}

	saved := w.resave(t, w.announcing(tell, nil), func(in *domain.WriteInput) { in.ClosesAt = base.Add(30 * time.Minute) })
	if want := sortedIDs(w.studentA, taking); !slices.Equal(tell.users(), want) {
		t.Fatalf("told %v, want %v: the two without a paper whose own close moved", tell.users(), want)
	}
	n := tell.byUser()[w.studentA]
	p, _ := n.Params.(notificationsdomain.Rescheduled)
	if n.Kind != notificationsdomain.AssignmentRescheduled || p.Title != "Đề" || p.TeacherName != "Phạm vi" || !p.ClosesAt.Equal(saved.ClosesAt) || p.OpensAt.IsZero() {
		t.Errorf("notice %+v, want the title, the teacher and the dates as saved, %v", n, saved.ClosesAt)
	}
	if want := (notificationsdomain.Target{Route: notificationsdomain.RouteStudentAssignment, AssignmentID: w.mineA}); *n.Target != want || n.DedupeKey != "rescheduled:"+w.mineA || n.Merge != notificationsdomain.Renew {
		t.Errorf("target %+v, key %q, merge %d", *n.Target, n.DedupeKey, n.Merge)
	}

	tell.sent = nil
	w.resave(t, w.announcing(tell, nil), func(in *domain.WriteInput) { in.ClosesAt = base.Add(2 * time.Hour) })
	if want := sortedIDs(w.studentA, taking, short); !slices.Equal(tell.users(), want) {
		t.Errorf("a close moved past an override's told %v, want %v", tell.users(), want)
	}
}

// TestAnUpdateThatMovesNoWindowTellsNobody walks what a teacher saves without
// moving the dates of students who have them.
func TestAnUpdateThatMovesNoWindowTellsNobody(t *testing.T) {
	for name, c := range map[string]struct {
		before func(t *testing.T, w *reachWorld)
		change func(in *domain.WriteInput)
	}{
		"another note":         {change: func(in *domain.WriteInput) { note := "Mang tai nghe"; in.StudentNoteSet, in.StudentNote = true, &note }},
		"closed now":           {change: func(in *domain.WriteInput) { in.CloseNow = true }},
		"closed now and moved": {change: func(in *domain.WriteInput) { in.CloseNow, in.ClosesAt = true, in.ClosesAt.Add(time.Hour) }},
		"a draft moved": {
			before: func(t *testing.T, w *reachWorld) {
				w.id(t, `UPDATE app.assignments SET published_at = NULL WHERE id = $1 RETURNING id::text`, w.mineA)
			},
			change: func(in *domain.WriteInput) { in.Draft, in.ClosesAt = true, in.ClosesAt.Add(time.Hour) },
		},
		"a draft moved and published": {
			before: func(t *testing.T, w *reachWorld) {
				w.id(t, `UPDATE app.assignments SET published_at = NULL WHERE id = $1 RETURNING id::text`, w.mineA)
			},
			change: func(in *domain.WriteInput) { in.ClosesAt = in.ClosesAt.Add(time.Hour) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newReachWorld(t)
			if c.before != nil {
				c.before(t, w)
			}
			tell := &told{}
			w.resave(t, w.announcing(tell, nil), c.change)
			if len(tell.sent) != 0 {
				t.Errorf("told %+v", tell.sent)
			}
		})
	}
}

// TestAnOpeningPutOffIsToldEvenToAStudentWithTheirOwnClose fails when only the
// close counts: the opening is everybody's.
func TestAnOpeningPutOffIsToldEvenToAStudentWithTheirOwnClose(t *testing.T) {
	w := newReachWorld(t)
	base := w.closesAt(t, w.mineA)
	late := w.classmate(t, w.classA, w.a)
	w.setOverride(t, w.mineA, late, base.Add(72*time.Hour))
	tell := &told{}
	opens := time.Now().Add(20 * time.Minute).Truncate(time.Minute)
	w.resave(t, w.announcing(tell, nil), func(in *domain.WriteInput) { in.OpensAt = opens })
	if want := sortedIDs(w.studentA, late); !slices.Equal(tell.users(), want) {
		t.Fatalf("told %v, want %v", tell.users(), want)
	}
	if p := tell.byUser()[late].Params.(notificationsdomain.Rescheduled); !p.OpensAt.Equal(opens) || !p.ClosesAt.Equal(base.Add(72*time.Hour)) {
		t.Errorf("the student with their own close is told %+v", p)
	}
}

// TestReopeningTellsThoseWhoHaveNotHandedIn fails when a reopened assignment
// tells a student who handed in, or names the reason.
func TestReopeningTellsThoseWhoHaveNotHandedIn(t *testing.T) {
	w := newReachWorld(t)
	done, disabled := w.classmate(t, w.classA, w.a), w.classmate(t, w.classA, w.a)
	w.handIn(t, w.mineA, done, "submitted", time.Now().Add(-time.Minute))
	w.id(t, `UPDATE app.users SET disabled_at = now() WHERE id = $1 RETURNING id::text`, disabled)
	w.closeNow(t, w.mineA)
	tell := &told{}
	req := as(w.a, false)
	req.ID = w.mineA
	until := time.Now().Add(26 * time.Hour).Truncate(time.Second)
	reopen := command.Reopen{Request: req, ClosesAt: until, Reason: "Lớp bị mất điện", Now: time.Now().Add(time.Second)}
	if _, err := w.announcing(tell, nil).Commands.Reopen.Handle(context.Background(), reopen); err != nil {
		t.Fatal(err)
	}
	if want := []string{w.studentA}; !slices.Equal(tell.users(), want) {
		t.Fatalf("told %v, want %v", tell.users(), want)
	}
	n := tell.byUser()[w.studentA]
	if want := (notificationsdomain.Reopened{Title: "Đề", ClosesAt: n.Params.(notificationsdomain.Reopened).ClosesAt, TeacherName: "Phạm vi"}); n.Params != want || !want.ClosesAt.Equal(until) {
		t.Errorf("params %+v, want the title, the teacher and the close %v", n.Params, until)
	}
	if n.DedupeKey != "reopened:"+w.mineA || n.Merge != notificationsdomain.Renew {
		t.Errorf("key %q, merge %d", n.DedupeKey, n.Merge)
	}

	tell.sent = nil
	if _, err := w.announcing(tell, nil).Commands.Reopen.Handle(context.Background(), reopen); !errors.Is(err, domain.ErrNotClosed) || len(tell.sent) != 0 {
		t.Errorf("a refused reopening: %v, told %+v", err, tell.sent)
	}
}

// TestDeletingTellsTheStudentsOfOneThatHadOpened fails when a deletion opens a
// page that is gone, or tells of one nobody had seen open.
func TestDeletingTellsTheStudentsOfOneThatHadOpened(t *testing.T) {
	remove := func(t *testing.T, w *reachWorld, tell *told) error {
		t.Helper()
		req := as(w.a, false)
		req.ID = w.mineA
		_, err := w.announcing(tell, nil).Commands.Delete.Handle(context.Background(), command.Delete{Request: req, Now: time.Now().Add(time.Second)})
		return err
	}
	t.Run("opened, then closed", func(t *testing.T) {
		w := newReachWorld(t)
		w.closeNow(t, w.mineA)
		tell := &told{}
		if err := remove(t, w, tell); err != nil {
			t.Fatal(err)
		}
		if want := []string{w.studentA}; !slices.Equal(tell.users(), want) {
			t.Fatalf("told %v, want %v", tell.users(), want)
		}
		n := tell.byUser()[w.studentA]
		if n.Params != (notificationsdomain.Deleted{Title: "Đề", TeacherName: "Phạm vi"}) || n.Target != nil || n.DedupeKey != "deleted:"+w.mineA {
			t.Errorf("notice %+v, want the title and the teacher, and nothing to open", n)
		}
	})
	for name, sql := range map[string]string{
		"a draft":                   `UPDATE app.assignments SET published_at = NULL WHERE id = $1 RETURNING id::text`,
		"closed before it opened":   `UPDATE app.assignments SET opens_at = now() + interval '2 hours', closes_at = now() + interval '3 hours', closed_at = now() + interval '2 hours' WHERE id = $1 RETURNING id::text`,
		"closed the moment it open": `UPDATE app.assignments SET closed_at = greatest(opens_at, published_at) WHERE id = $1 RETURNING id::text`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newReachWorld(t)
			w.id(t, sql, w.mineA)
			tell := &told{}
			if err := remove(t, w, tell); err != nil {
				t.Fatal(err)
			}
			if len(tell.sent) != 0 {
				t.Errorf("told %+v", tell.sent)
			}
		})
	}
	t.Run("refused", func(t *testing.T) {
		w := newReachWorld(t)
		tell := &told{}
		if err := remove(t, w, tell); !errors.Is(err, domain.ErrNotArchived) || len(tell.sent) != 0 {
			t.Errorf("deleting an open one: %v, told %+v", err, tell.sent)
		}
	})
}

// TestAFailedNoticeFailsNoChangeOfAWindow fails when the notifications module
// being away undoes, or answers for, a change that was saved.
func TestAFailedNoticeFailsNoChangeOfAWindow(t *testing.T) {
	w := newReachWorld(t)
	var log bytes.Buffer
	app := w.announcing(&told{err: errors.New("the notifications store is away")}, &log)
	base := w.closesAt(t, w.mineA)
	w.resave(t, app, func(in *domain.WriteInput) { in.ClosesAt = base.Add(time.Hour) })
	if got := w.closesAt(t, w.mineA); !got.Equal(base.Add(time.Hour)) {
		t.Errorf("the close is %v, want the moved %v", got, base.Add(time.Hour))
	}
	if !strings.Contains(log.String(), "assignment rescheduled") {
		t.Errorf("the failure was logged as %q", log.String())
	}
}
