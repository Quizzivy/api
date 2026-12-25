//go:build integration

package repositories_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/platform/email"
)

// bell is the keys of the notifications userID holds.
func (w *dueWorld) bell(userID string) []string {
	w.t.Helper()
	rows, err := w.tx.Query(context.Background(), `SELECT dedupe_key FROM app.notifications WHERE user_id = $1::uuid ORDER BY dedupe_key`, userID)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, key)
	}
	return out
}

// TestEveryMomentLightsTheBellOfSomeoneWhoNeverOpensTheApp fails when an item
// of a moment that came is written only once its reader asks for their
// notifications, as each was before T-V11.5: a teacher whose assignment closes
// within the hour, a student whose test opened, closes in a day or showed its
// result. The scheduler writes what Repository.Due reads for each, once.
func TestEveryMomentLightsTheBellOfSomeoneWhoNeverOpensTheApp(t *testing.T) {
	w := newFarWorld(t)
	closing := w.assignment(spec{title: "Đề sắp đóng", opens: far.Add(-200 * time.Hour), closes: far.Add(40 * time.Minute)})
	opened := w.assignment(spec{title: "Đề vừa mở", opens: far.Add(-time.Minute), closes: far.Add(48 * time.Hour)})
	tomorrow := w.assignment(spec{title: "Đề mai đóng", opens: far.Add(-200 * time.Hour), closes: far.Add(20 * time.Hour)})
	released := w.assignment(spec{title: "Đề có điểm", opens: far.Add(-200 * time.Hour), closes: far.Add(-time.Hour), release: "after_close"})
	paper := w.attempt(released, w.student, "graded", far.Add(-2*time.Hour))
	colleague := w.user("teacher")
	theirs := w.classOf(colleague)
	w.join(theirs, w.user("student"))
	w.exec(`INSERT INTO app.assignment_classes (assignment_id, class_id) VALUES ($1, $2)`, closing, theirs)
	bystander, gone := w.user("teacher"), w.user("student")
	w.join(w.class, gone)
	w.disabled(gone)

	student := []string{
		domain.OpenedKey(opened),
		domain.DueSoonKey(closing, far.Add(40*time.Minute), domain.LeadHour), domain.DueSoonKey(tomorrow, far.Add(20*time.Hour), domain.LeadDay),
		domain.ReadyKey(paper),
	}
	slices.Sort(student)
	warning := []string{domain.ClosingKey(closing, far.Add(40*time.Minute))}

	app := w.scheduler(func(string) bool { return false })
	done := w.runDue(app, far)
	for _, c := range []struct {
		who, user string
		want      []string
	}{
		{"the student", w.student, student},
		{"the teacher who gave it", w.creator, warning},
		{"the teacher of another class it is given to", colleague, warning},
		{"a teacher it is nothing to", bystander, []string{}},
		{"a disabled student", gone, []string{}},
	} {
		if got := w.bell(c.user); !slices.Equal(got, c.want) {
			t.Errorf("%s holds %v, want %v", c.who, got, c.want)
		}
		if c.user != gone {
			if due := keysOf(w.dueAt(c.user, far)); !slices.Equal(due, c.want) {
				t.Errorf("%s would be written %v on opening the app and holds %v from the scheduler", c.who, due, c.want)
			}
		}
	}
	if done.Emails != 0 {
		t.Errorf("with every email turned off the run wrote %d", done.Emails)
	}
	var waiting int
	if err := w.tx.QueryRow(t.Context(), `SELECT (params->>'notSubmitted')::int FROM app.notifications WHERE user_id = $1::uuid`, w.creator).Scan(&waiting); err != nil || waiting != 2 {
		t.Errorf("the warning counts %d students (%v), want the two who can still hand in", waiting, err)
	}

	w.exec(`UPDATE app.notifications SET read_at = $2 WHERE user_id = $1::uuid`, w.student, far)
	if again := w.runDue(app, far.Add(time.Minute)); again.InApp != 0 {
		t.Errorf("a second run wrote %d items", again.InApp)
	}
	var unread int
	if err := w.tx.QueryRow(t.Context(), `SELECT count(*) FROM app.notifications WHERE user_id = $1::uuid AND read_at IS NULL`, w.student).Scan(&unread); err != nil || unread != 0 {
		t.Errorf("a second run made %d read items unread (%v)", unread, err)
	}
}

// TestAnItemOfAMomentFollowsItsReadersSwitch: the scheduler writes nothing for
// a reader who turned the switch off, as Notify and MaterialiseDue do not.
func TestAnItemOfAMomentFollowsItsReadersSwitch(t *testing.T) {
	w := newFarWorld(t)
	closing := w.assignment(spec{opens: far.Add(-72 * time.Hour), closes: far.Add(40 * time.Minute)})
	keen := w.user("student")
	w.join(w.class, keen)
	w.prefer(w.student, domain.EventAssignmentDueSoon, false)
	w.prefer(w.student, domain.EventAssignmentOpened, false)
	w.prefer(w.creator, domain.EventAssignmentClosing, false)
	w.runDue(w.scheduler(nil), far)
	if got := append(w.bell(w.student), w.bell(w.creator)...); len(got) != 0 {
		t.Errorf("readers who turned the switch off hold %v", got)
	}
	if got := w.bell(keen); !slices.Equal(got, []string{domain.DueSoonKey(closing, far.Add(40*time.Minute), domain.LeadHour)}) {
		t.Errorf("a reader who left it on holds %v", got)
	}
}

// TestAStudentIsEmailedThatATestOpenedOnceAndOnlyBeforeTheyBegin holds the
// app to "We will notify you when it opens", which it says to a student who has
// left it (T-V11.5): the scheduler wakes at the opening and emails each student
// once, but not one who has begun, one who turned the switch off, or one whose
// own window has closed.
func TestAStudentIsEmailedThatATestOpenedOnceAndOnlyBeforeTheyBegin(t *testing.T) {
	w := newFarWorld(t)
	opens := far.Add(3 * time.Hour)
	early := far.Add(-time.Hour)
	a := w.assignment(spec{opens: opens, closes: far.Add(200 * time.Hour), published: &early})
	w.assignment(spec{opens: far.Add(time.Hour), closes: far.Add(200 * time.Hour), draft: true})
	quiet, begun := w.user("student"), w.user("student")
	w.join(w.class, quiet)
	w.join(w.class, begun)
	w.prefer(quiet, domain.EventAssignmentOpened, false)

	u := w.upcoming(far)
	sameMoment(t, "the opening", u.Opened, opens)
	if next, _ := u.Next(far); !next.Equal(opens) {
		t.Errorf("the scheduler next wakes at %s, want the opening", next)
	}
	app := w.scheduler(nil)
	if got := w.runDue(app, opens.Add(-time.Second)); got.Emails+got.InApp != 0 {
		t.Errorf("a second before it opens the run wrote %+v", got)
	}
	w.attempt(a, begun, "in_progress", opens.Add(time.Hour))
	w.runDue(app, opens)
	w.runDue(app, opens.Add(time.Hour))
	if got := keysIn(w.outbox(w.student)); !slices.Equal(got, []string{domain.OpenedEmailKey(a, w.student)}) {
		t.Errorf("the student's queue %v, want the opening once", got)
	}
	if got := append(w.outbox(quiet), w.outbox(begun)...); len(got) != 0 {
		t.Errorf("a student with the switch off or who has begun is emailed %+v", got)
	}
}

// TestATestPublishedAfterItsWindowBeganOpensWhenItIsPublished: a test given
// with a window that has already begun opens the moment it is published, which
// is the moment the scheduler looks at.
func TestATestPublishedAfterItsWindowBeganOpensWhenItIsPublished(t *testing.T) {
	w := newFarWorld(t)
	published := far.Add(-time.Minute)
	a := w.assignment(spec{opens: far.Add(-90 * time.Hour), closes: far.Add(90 * time.Hour), published: &published})
	w.runDue(w.scheduler(nil), far)
	if got := keysIn(w.outbox(w.student)); !slices.Equal(got, []string{domain.OpenedEmailKey(a, w.student)}) || !slices.Equal(w.bell(w.student), []string{domain.OpenedKey(a)}) {
		t.Errorf("a test just published wrote the emails %v and the items %v, want its opening in both", got, w.bell(w.student))
	}
}

// TestATestAsLongAsAReminderIsToldOnce: a test open for exactly a day or an
// hour opens at the moment of its own reminder, and its opening already says
// when it closes.
func TestATestAsLongAsAReminderIsToldOnce(t *testing.T) {
	for _, window := range []time.Duration{24 * time.Hour, time.Hour} {
		t.Run(window.String(), func(t *testing.T) {
			w := newFarWorld(t)
			early := far.Add(-time.Hour)
			a := w.assignment(spec{opens: far, closes: far.Add(window), published: &early})
			w.runDue(w.scheduler(nil), far)
			if got := keysIn(w.outbox(w.student)); !slices.Equal(got, []string{domain.OpenedEmailKey(a, w.student)}) || !slices.Equal(w.bell(w.student), []string{domain.OpenedKey(a)}) {
				t.Errorf("the emails %v and the items %v, want the opening alone", got, w.bell(w.student))
			}
		})
	}
}

// TestAnEmailOfAMomentIsCheckedAgainWhenItIsSent fails when an email the
// centre's daily limit held back is sent as if no time had passed: a day's
// reminder tells the hours that are left, gives way to the hour's reminder once
// that is due, and is dropped with a close that moved further away; an opening
// is dropped once the student has begun or the test opens later.
func TestAnEmailOfAMomentIsCheckedAgainWhenItIsSent(t *testing.T) {
	w := newFarWorld(t)
	ctx := t.Context()
	store := w.mailStore()
	a := w.assignment(spec{opens: far.Add(-72 * time.Hour), closes: far.Add(24 * time.Hour)})
	day := email.AssignmentDueSoonParams{AssignmentID: a, Lead: email.LeadDay}
	hour := email.AssignmentDueSoonParams{AssignmentID: a, Lead: email.LeadHour}
	for _, c := range []struct {
		name  string
		p     email.AssignmentDueSoonParams
		after time.Duration
		sent  bool
		hours int
	}{
		{"the day's reminder on time", day, 0, true, 24},
		{"the day's reminder ten minutes late", day, 10 * time.Minute, true, 24},
		{"the day's reminder held to the next morning", day, 15 * time.Hour, true, 9},
		{"the day's reminder held until the hour's is due", day, 23 * time.Hour, false, 0},
		{"the hour's reminder on time", hour, 23 * time.Hour, true, 1},
		{"the hour's reminder forty minutes late", hour, 23*time.Hour + 40*time.Minute, true, 0},
		{"the hour's reminder of a close that moved to tomorrow", hour, 0, false, 0},
	} {
		got, sent, err := store.DueSoon(ctx, w.student, c.p, far.Add(c.after))
		if err != nil || sent != c.sent || sent && got.HoursLeft != c.hours {
			t.Errorf("%s: sent %v with %d hours left (%v), want %v with %d", c.name, sent, got.HoursLeft, err, c.sent, c.hours)
		}
	}
	w.exec(`UPDATE app.assignments SET closes_at = $2 WHERE id = $1`, a, far.Add(72*time.Hour))
	if _, sent, _ := store.DueSoon(ctx, w.student, day, far); sent {
		t.Error("the day's reminder of a close that moved two days away is still sent")
	}

	closing := email.AssignmentClosingParams{AssignmentID: a}
	if _, sent, _ := store.Closing(ctx, w.creator, closing, far.Add(71*time.Hour)); !sent {
		t.Error("a teacher's warning an hour before the close is dropped")
	}
	if _, sent, _ := store.Closing(ctx, w.creator, closing, far.Add(23*time.Hour)); sent {
		t.Error("a teacher is warned that an assignment closes within the hour two days before it does")
	}

	opened := email.AssignmentOpenedParams{AssignmentID: a}
	if got, sent, err := store.Opened(ctx, w.student, opened, far); err != nil || !sent || got.Title == "" || !got.ClosesAt.Equal(far.Add(72*time.Hour)) {
		t.Errorf("an opening reads %+v (%v %v)", got, sent, err)
	}
	if _, sent, _ := store.Opened(ctx, w.user("student"), opened, far); sent {
		t.Error("a student it is not given to is told that it opened")
	}
	w.exec(`UPDATE app.assignments SET opens_at = $2 WHERE id = $1`, a, far.Add(time.Hour))
	if _, sent, _ := store.Opened(ctx, w.student, opened, far); sent {
		t.Error("a test moved to open in an hour is still announced as open")
	}
	w.attempt(a, w.student, "in_progress", far.Add(3*time.Hour))
	if _, sent, _ := store.Opened(ctx, w.student, opened, far.Add(2*time.Hour)); sent {
		t.Error("a student who has begun is still told that it opened")
	}
}
