//go:build integration

package email_test

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/internal/platform/email"
)

// answering prepares the notification emails of a student whose day these tests
// follow, each still true unless it was asked to forget it.
type answering struct {
	closes time.Time
	gone   map[string]bool
	crash  string // the attempt whose notice panics
	fail   error
}

func (a *answering) Prepare(_ context.Context, d email.Draft) (email.Params, bool, error) {
	switch p := d.Params.(type) {
	case email.ResultReadyParams:
		if p.AttemptID == a.crash {
			panic("a nil mark in the result")
		}
		p.FullName, p.Title = "An", "Đề "+p.AttemptID
		return p, !a.gone[p.AttemptID], a.fail
	case email.AssignmentOpenedParams:
		p.FullName, p.Title, p.ClosesAt = "An", "Bài "+p.AssignmentID, a.closes
		return p, !a.gone[p.AssignmentID], a.fail
	case email.StudentDigestParams:
		p.FullName = "An"
		return p, !a.gone["digest"], nil
	default:
		return nil, false, errors.New("no preparer")
	}
}

// aDay is a student whose emails go through a dispatcher of their own.
type aDay struct {
	*world
	answers *answering
	user    string
	to      string
}

// saigon is the zone the world's centre runs in, and a new student's.
var saigon = time.FixedZone("ICT", 7*3600)

func newDay(t *testing.T, at time.Time) *aDay {
	t.Helper()
	w := newWorld(t, at)
	d := &aDay{world: w, answers: &answering{gone: map[string]bool{}, closes: at.AddDate(0, 0, 9)}, to: addr(t, "ngay")}
	d.user = userOfRole(t, w.pool, builtinRole(t, w.pool, "student"))
	w.disp.Prepare = email.Preparers{email.ResultReady: d.answers, email.AssignmentOpened: d.answers, email.StudentDigest: d.answers}
	t.Cleanup(func() {
		if _, err := w.pool.Exec(context.Background(), `DELETE FROM app.email_outbox WHERE to_user_id = $1::uuid`, d.user); err != nil {
			t.Errorf("removing the student's mail: %v", err)
		}
	})
	return d
}

// result writes a notice of a result that is out, which no hour makes useless.
func (d *aDay) result(t *testing.T) (row, attempt string) {
	t.Helper()
	attempt = uuid.NewString()
	return d.enqueue(t, email.Mail{To: d.to, ToUserID: d.user, Params: email.ResultReadyParams{AttemptID: attempt}, DeliverAfter: d.disp.Now()}), attempt
}

func (d *aDay) opened(t *testing.T) (row, assignment string) {
	t.Helper()
	assignment = uuid.NewString()
	return d.enqueue(t, email.Mail{To: d.to, ToUserID: d.user, Params: email.AssignmentOpenedParams{AssignmentID: assignment}, DeliverAfter: d.disp.Now()}), assignment
}

func (d *aDay) dispatch(t *testing.T, at time.Time) email.Batch {
	t.Helper()
	d.disp.Now = func() time.Time { return at }
	batch, err := d.disp.Dispatch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return batch
}

// spent sends the student their three of the day.
func (d *aDay) spent(t *testing.T, at time.Time) {
	t.Helper()
	d.disp.Now = func() time.Time { return at }
	for range email.StudentMostADay {
		d.result(t)
	}
	d.dispatch(t, at)
	if got := len(d.sender.to(d.to)); got != email.StudentMostADay {
		t.Fatalf("%d of the day's first %d emails were sent", got, email.StudentMostADay)
	}
}

// TestWhatAStudentsDayHasNoRoomForComesInOneEmailTheNextMorning fails when a
// fourth notification email goes to a student on one day, when the next
// morning's email does not list each of the rest once, with its own link, and
// when one of them is sent on its own after it.
func TestWhatAStudentsDayHasNoRoomForComesInOneEmailTheNextMorning(t *testing.T) {
	noon := time.Date(2031, 4, 2, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	first, attempt := d.result(t)
	second, assignment := d.opened(t)
	if batch := d.dispatch(t, noon.Add(time.Hour)); batch.Held != 2 || batch.Sent != 0 {
		t.Fatalf("the batch over the day is %+v, want both held", batch)
	}
	d.dispatch(t, noon.Add(2*time.Hour))
	morning := time.Date(2031, 4, 3, email.DigestHour, 0, 0, 0, saigon)
	for _, id := range []string{first, second} {
		if r := read(t, d.pool, id); r.sentAt != nil || r.failedAt != nil || heldBy(t, d.world, id) != "digest" || !r.deliverAfter.Equal(morning) {
			t.Fatalf("a row over the day is %+v, held by %q", r, heldBy(t, d.world, id))
		}
	}
	d.dispatch(t, morning.Add(-time.Minute))
	if got := len(d.sender.to(d.to)); got != email.StudentMostADay {
		t.Fatalf("%d emails were sent before the morning", got)
	}

	if batch := d.dispatch(t, morning); batch.Sent != 1 {
		t.Fatalf("the morning's batch is %+v, want one email", batch)
	}
	sent := d.sender.to(d.to)
	digest := sent[len(sent)-1]
	if len(sent) != email.StudentMostADay+1 || !strings.Contains(digest.Subject, "2 thông báo") {
		t.Fatalf("%d emails, the last %q", len(sent), digest.Subject)
	}
	for _, want := range []string{"Đề " + attempt, studentHost + "/attempts/" + attempt + "/result", "Bài " + assignment, studentHost + "/assignments/" + assignment} {
		if strings.Count(digest.Text, want) != 1 {
			t.Errorf("the digest says %q %d times:\n%s", want, strings.Count(digest.Text, want), digest.Text)
		}
	}
	for _, id := range []string{first, second} {
		if r := read(t, d.pool, id); r.sentAt != nil || r.failedAt == nil || r.lastError != email.DigestedCode || heldBy(t, d.world, id) != "" {
			t.Errorf("a row the digest listed is %+v, held by %q", r, heldBy(t, d.world, id))
		}
	}
	d.dispatch(t, morning.AddDate(0, 0, 1))
	if got := len(d.sender.to(d.to)); got != email.StudentMostADay+1 {
		t.Errorf("%d emails were sent in all, want the digest to be the last", got)
	}
}

// TestADigestCountsAsOneOfItsOwnDaysEmails fails when a student gets the digest
// and three more on one day.
func TestADigestCountsAsOneOfItsOwnDaysEmails(t *testing.T) {
	noon := time.Date(2031, 4, 4, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	d.result(t)
	d.dispatch(t, noon)
	next := time.Date(2031, 4, 5, 9, 0, 0, 0, saigon)
	d.dispatch(t, next)
	d.disp.Now = func() time.Time { return next }
	for range email.StudentMostADay {
		d.result(t)
	}
	if batch := d.dispatch(t, next.Add(time.Hour)); batch.Sent != email.StudentMostADay-1 || batch.Held != 1 {
		t.Errorf("after the digest the day's batch is %+v, want two sent and one held", batch)
	}
}

// TestAnEmailThatWouldComeTooLateIsSentWhateverTheDay fails when a test that
// closes before the next morning is left for the digest, and when one that
// closes after it is not.
func TestAnEmailThatWouldComeTooLateIsSentWhateverTheDay(t *testing.T) {
	noon := time.Date(2031, 4, 6, 12, 0, 0, 0, saigon)
	morning := time.Date(2031, 4, 7, email.DigestHour, 0, 0, 0, saigon)
	for name, c := range map[string]struct {
		closes time.Time
		held   int
	}{
		"closes that evening":               {noon.Add(9 * time.Hour), 0},
		"closes a minute before the digest": {morning.Add(-time.Minute), 0},
		"closes with the digest":            {morning, 1},
		"closes later":                      {morning.Add(time.Hour), 1},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDay(t, noon)
			d.answers.closes = c.closes
			d.spent(t, noon)
			d.opened(t)
			if batch := d.dispatch(t, noon.Add(time.Minute)); batch.Held != c.held || batch.Sent != 1-c.held {
				t.Errorf("the batch is %+v, want %d held", batch, c.held)
			}
		})
	}
}

// TestAStudentsDayRunsInTheirOwnZone fails when the count starts at the
// centre's midnight, or the digest comes at the centre's seven, for a student
// who chose another zone.
func TestAStudentsDayRunsInTheirOwnZone(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	evening := time.Date(2031, 4, 8, 20, 0, 0, 0, paris)
	d := newDay(t, evening)
	if _, err := d.pool.Exec(context.Background(), `UPDATE app.users SET time_zone = 'Europe/Paris' WHERE id = $1::uuid`, d.user); err != nil {
		t.Fatal(err)
	}
	// 18:00 in Paris is 23:00 in Ho Chi Minh City: the centre's day before.
	d.spent(t, evening.Add(-2*time.Hour))
	id, _ := d.result(t)
	if batch := d.dispatch(t, evening); batch.Held != 1 {
		t.Fatalf("the batch is %+v, want it held", batch)
	}
	if r, want := read(t, d.pool, id), time.Date(2031, 4, 9, email.DigestHour, 0, 0, 0, paris); !r.deliverAfter.Equal(want) {
		t.Errorf("it waits until %v, want %v", r.deliverAfter, want)
	}
}

// TestAccountMailAndStaffHaveNoDailyLimit fails when a teacher's fourth
// notification email of a day is held, or a student's password email is.
func TestAccountMailAndStaffHaveNoDailyLimit(t *testing.T) {
	noon := time.Date(2031, 4, 10, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	reset := d.enqueue(t, email.Mail{To: d.to, ToUserID: d.user, Params: email.PasswordResetLinkParams{FullName: "An"}, Secret: "tok", DeliverAfter: noon})
	teacher := newUser(t, d.pool, "vi")
	d.disp.Prepare[email.AttemptFlagged] = &preparing{send: true}
	var rows []string
	for range email.StudentMostADay + 2 {
		mail := flagged(addr(t, "gv"), teacher, uuid.NewString())
		mail.DeliverAfter = noon
		rows = append(rows, d.enqueue(t, mail))
	}
	d.dispatch(t, noon.Add(time.Minute))
	for _, id := range append(rows, reset) {
		if r := read(t, d.pool, id); r.sentAt == nil {
			t.Errorf("%+v was not sent, held by %q", r, heldBy(t, d.world, id))
		}
	}
}

// TestADigestLeavesOutWhatIsNoLongerTrue fails when a digest lists a notice its
// Preparer now drops, or goes out with nothing to say.
func TestADigestLeavesOutWhatIsNoLongerTrue(t *testing.T) {
	noon := time.Date(2031, 4, 12, 12, 0, 0, 0, saigon)
	for name, gone := range map[string]int{"one of two": 1, "both": 2} {
		t.Run(name, func(t *testing.T) {
			d := newDay(t, noon)
			d.spent(t, noon)
			a, attemptA := d.result(t)
			b, attemptB := d.result(t)
			d.dispatch(t, noon)
			d.answers.gone[attemptA] = true
			d.answers.gone[attemptB] = gone == 2
			d.dispatch(t, noon.AddDate(0, 0, 1))
			sent := d.sender.to(d.to)
			if want := email.StudentMostADay + 2 - gone; len(sent) != want {
				t.Fatalf("%d emails were sent, want %d", len(sent), want)
			}
			if r := read(t, d.pool, a); r.lastError != email.SkippedCode {
				t.Errorf("the notice that is no longer true is %+v", r)
			}
			last := sent[len(sent)-1]
			if want := map[int]string{1: email.DigestedCode, 2: email.SkippedCode}[gone]; read(t, d.pool, b).lastError != want {
				t.Errorf("the other is %+v, want %s", read(t, d.pool, b), want)
			}
			if gone == 1 && (strings.Contains(last.Text, attemptA) || !strings.Contains(last.Text, attemptB)) {
				t.Errorf("the digest is\n%s", last.Text)
			}
			if batch := d.dispatch(t, noon.AddDate(0, 0, 2)); batch.Sent+batch.Held != 0 {
				t.Errorf("a later batch is %+v, want nothing left", batch)
			}
		})
	}
}

// TestALineThatPanicsLeavesTheDigestItsOthers fails when one held notice whose
// code panics keeps the digest from going out, ends the notices beside it, or
// is logged under the digest's name.
func TestALineThatPanicsLeavesTheDigestItsOthers(t *testing.T) {
	noon := time.Date(2031, 5, 12, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	before, attemptBefore := d.result(t)
	crashing, attempt := d.result(t)
	after, attemptAfter := d.result(t)
	d.dispatch(t, noon)
	var logs strings.Builder
	d.disp.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	d.answers.crash = attempt
	if batch := d.dispatch(t, noon.AddDate(0, 0, 1)); batch.Sent != 1 {
		t.Fatalf("the batch is %+v, want the digest sent", batch)
	}
	sent := d.sender.to(d.to)
	last := sent[len(sent)-1].Text
	if !strings.Contains(last, attemptBefore) || !strings.Contains(last, attemptAfter) || strings.Contains(last, attempt) {
		t.Errorf("the digest is\n%s", last)
	}
	for id, want := range map[string]string{before: email.DigestedCode, crashing: email.PanickedCode, after: email.DigestedCode} {
		if r := read(t, d.pool, id); r.failedAt == nil || r.lastError != want || heldBy(t, d.world, id) != "" {
			t.Errorf("a notice is %+v, held by %q, want it ended as %s", r, heldBy(t, d.world, id), want)
		}
	}
	if want := `"code":"EMAIL_PANICKED","id":"` + crashing + `","template":"result_ready","panic":`; strings.Count(logs.String(), want) != 1 {
		t.Errorf("the log does not name the notice once:\n%s", logs.String())
	}
}

// TestADigestThatIsNotSentAtAllLeavesNothingHeld fails when a digest nobody may
// be sent any more leaves the rows it was to list waiting for a morning that
// never comes.
func TestADigestThatIsNotSentAtAllLeavesNothingHeld(t *testing.T) {
	noon := time.Date(2031, 4, 22, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	held, _ := d.result(t)
	d.dispatch(t, noon)
	d.answers.gone["digest"] = true
	d.dispatch(t, time.Date(2031, 4, 23, email.DigestHour, 0, 0, 0, saigon))
	if r := read(t, d.pool, held); r.sentAt != nil || r.failedAt == nil || r.lastError != email.SkippedCode || heldBy(t, d.world, held) != "" {
		t.Errorf("the row it was to list is %+v, held by %q", r, heldBy(t, d.world, held))
	}
	if got := len(d.sender.to(d.to)); got != email.StudentMostADay {
		t.Errorf("%d emails were sent", got)
	}
}

// TestADigestThatCannotBeSentNowKeepsWhatItListsForTheNextTry fails when a
// transient failure, of the provider's or of a held notice's Preparer, closes
// the held rows, and when a final one leaves them waiting for ever.
func TestADigestThatCannotBeSentNowKeepsWhatItListsForTheNextTry(t *testing.T) {
	noon := time.Date(2031, 4, 14, 12, 0, 0, 0, saigon)
	for name, fail := range map[string]func(*aDay, error){
		"the provider": func(d *aDay, err error) { d.sender.failWith[d.to] = err },
		"a preparer":   func(d *aDay, err error) { d.answers.fail = err },
	} {
		t.Run(name, func(t *testing.T) {
			d := newDay(t, noon)
			d.spent(t, noon)
			id, attempt := d.result(t)
			d.dispatch(t, noon)
			fail(d, &email.SendError{Kind: email.ErrTransient, Code: "http_503"})
			morning := noon.AddDate(0, 0, 1)
			if batch := d.dispatch(t, morning); batch.Retried != 1 {
				t.Fatalf("the batch is %+v, want the digest tried again", batch)
			}
			if r := read(t, d.pool, id); r.failedAt != nil || heldBy(t, d.world, id) != "digest" {
				t.Fatalf("the held row is %+v after a try that failed", r)
			}
			fail(d, nil)
			delete(d.sender.failWith, d.to)
			d.dispatch(t, morning.Add(12*time.Hour))
			sent := d.sender.to(d.to)
			if len(sent) != email.StudentMostADay+1 || !strings.Contains(sent[len(sent)-1].Text, attempt) {
				t.Errorf("the next try sent %d emails", len(sent))
			}
		})
	}
	t.Run("for good", func(t *testing.T) {
		d := newDay(t, noon)
		d.spent(t, noon)
		id, _ := d.result(t)
		d.dispatch(t, noon)
		d.sender.failWith[d.to] = &email.SendError{Kind: email.ErrPermanent, Code: "http_422"}
		if batch := d.dispatch(t, noon.AddDate(0, 0, 1)); batch.Failed != 1 {
			t.Fatalf("the batch is %+v, want the digest failed", batch)
		}
		if r := read(t, d.pool, id); r.failedAt == nil || r.lastError == email.DigestedCode || r.lastError == "" {
			t.Errorf("the row of a digest that failed is %+v", r)
		}
	})
}

// TestRowsHeldForTheDigestAreNeitherReleasedNorCountedNorDue fails when a cap
// that is raised sends a held row on its own, when the budget counts it beside
// its digest, or when the worker wakes for it.
func TestRowsHeldForTheDigestAreNeitherReleasedNorCountedNorDue(t *testing.T) {
	noon := time.Date(2031, 4, 16, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	before, _ := remaining(t, d.budget(100), noon)
	held := []string{}
	for range 4 {
		id, _ := d.result(t)
		held = append(held, id)
	}
	d.dispatch(t, noon)
	if after, _ := remaining(t, d.budget(100), noon); after != before {
		t.Errorf("the day's budget went from %d to %d for rows that go as one tomorrow", before, after)
	}
	d.disp.DailyLimit = 1000
	d.dispatch(t, noon.Add(time.Minute))
	if slices.ContainsFunc(held, func(id string) bool { return heldBy(t, d.world, id) != "digest" }) {
		t.Error("a row held for the digest was released with the caps")
	}
	due, ok, err := d.disp.NextDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if morning := time.Date(2031, 4, 17, email.DigestHour, 0, 0, 0, saigon); !ok || due.After(morning) {
		t.Errorf("the worker next wakes at %v (%v), after the digest of %v", due, ok, morning)
	}
}

// TestALongDigestCountsWhatItDoesNotList fails when a digest lists more than
// DigestMost lines, or leaves the rest unsaid.
func TestALongDigestCountsWhatItDoesNotList(t *testing.T) {
	noon := time.Date(2031, 4, 18, 12, 0, 0, 0, saigon)
	d := newDay(t, noon)
	d.spent(t, noon)
	for range email.DigestMost + 2 {
		d.result(t)
	}
	for range 3 {
		d.dispatch(t, noon)
	}
	d.dispatch(t, noon.AddDate(0, 0, 1))
	sent := d.sender.to(d.to)
	last := sent[len(sent)-1]
	if got := strings.Count(last.Text, "\n- "); got != email.DigestMost || !strings.Contains(last.Text, "Còn 2 thông báo khác") || !strings.Contains(last.Subject, "22 thông báo") {
		t.Errorf("the digest lists %d, under %q:\n%s", got, last.Subject, last.Text)
	}
}
