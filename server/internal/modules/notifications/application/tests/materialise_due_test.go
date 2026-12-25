package application_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"quizzivy/internal/modules/notifications/application/command"
	"quizzivy/internal/modules/notifications/application/ports"
	"quizzivy/internal/modules/notifications/domain"
)

var morning = time.Date(2026, 10, 10, 8, 0, 0, 0, time.UTC)

func dueNotice() domain.Notice {
	return domain.Notice{
		UserID:    reader,
		Kind:      domain.AssignmentOpened,
		Params:    domain.Opened{Title: "Đề giữa kỳ", ClosesAt: morning.Add(48 * time.Hour)},
		Target:    &domain.Target{Route: domain.RouteStudentAssignment, AssignmentID: assignment},
		DedupeKey: domain.OpenedKey(assignment),
		Merge:     domain.Replace,
	}
}

func materialise(t *testing.T, store *fakeStore, user string, at time.Time) (int, error) {
	t.Helper()
	return over(store).Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: user, Now: at})
}

func TestMaterialisingReadsTheUsersDueItemsAtTheGivenMomentAndWritesThem(t *testing.T) {
	store := only(t, "Due", "InsertAbsent")
	store.due = []domain.Notice{dueNotice()}
	written, err := materialise(t, store, reader, morning)
	if err != nil || written != 1 {
		t.Fatalf("wrote %d, %v; want 1", written, err)
	}
	if store.userID != reader || !store.dueAt.Equal(morning) {
		t.Errorf("the store was asked for %s at %v, want %s at %v", store.userID, store.dueAt, reader, morning)
	}
	if len(store.inserted) != 1 || store.inserted[0].DedupeKey != domain.OpenedKey(assignment) {
		t.Errorf("the store was handed %+v", store.inserted)
	}
}

func TestMaterialisingRunsAtMostOnceInFiveMinutesPerUser(t *testing.T) {
	cases := []struct {
		name  string
		after time.Duration
		runs  bool
	}{
		{"straight away", 0, false},
		{"four minutes and fifty-nine seconds on", 5*time.Minute - time.Second, false},
		{"exactly five minutes on", 5 * time.Minute, true},
		{"an hour on", time.Hour, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			store := only(t, "Due", "InsertAbsent")
			store.due = []domain.Notice{dueNotice()}
			app := over(store)
			handle := func(at time.Time) {
				t.Helper()
				if _, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: at}); err != nil {
					t.Fatal(err)
				}
			}
			handle(morning)
			before := store.calls
			handle(morning.Add(c.after))
			if ran := store.calls > before; ran != c.runs {
				t.Errorf("the second call ran = %v, want %v", ran, c.runs)
			}
		})
	}
}

func TestOneUsersRunDoesNotThrottleAnother(t *testing.T) {
	store := only(t, "Due", "InsertAbsent")
	store.due = []domain.Notice{dueNotice()}
	app := over(store)
	for _, user := range []string{reader, "01935000-0000-7000-8000-0000000000c4"} {
		if _, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: user, Now: morning}); err != nil {
			t.Fatal(err)
		}
	}
	if store.calls != 4 {
		t.Errorf("the store was called %d times for two users, want a read and a write each", store.calls)
	}
}

func TestAFailedRunDoesNotHoldTheUserOffForFiveMinutes(t *testing.T) {
	store := only(t, "Due", "InsertAbsent")
	store.due = []domain.Notice{dueNotice()}
	app := over(store)
	run := func() error {
		_, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning})
		return err
	}

	store.dueErr = errors.New("the database is away")
	if err := run(); !errors.Is(err, store.dueErr) {
		t.Fatalf("a failed read answered %v", err)
	}
	store.dueErr = nil
	store.insertErr = errors.New("the write was refused")
	if err := run(); !errors.Is(err, store.insertErr) {
		t.Fatalf("a failed write answered %v", err)
	}
	store.insertErr = nil
	before := store.calls
	if err := run(); err != nil || store.calls == before {
		t.Errorf("the run after two failures did not go ahead: %v, %d calls", err, store.calls-before)
	}
}

func TestANoticeTheStoreWouldRefuseIsReportedAndTheOthersStillWritten(t *testing.T) {
	broken := dueNotice()
	broken.Params = domain.Opened{Title: "", ClosesAt: morning}
	broken.DedupeKey = "opened:broken"
	store := only(t, "Due", "InsertAbsent")
	store.due = []domain.Notice{broken, dueNotice()}
	app := over(store)
	written, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning})
	if !errors.Is(err, domain.ErrInvalidParams) {
		t.Errorf("err = %v, want the refusal reported", err)
	}
	if written != 1 || len(store.inserted) != 1 || store.inserted[0].DedupeKey != domain.OpenedKey(assignment) {
		t.Errorf("wrote %d of %+v, want only the valid notice", written, store.inserted)
	}

	before := store.calls
	if _, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning.Add(time.Minute)}); err != nil || store.calls != before {
		t.Errorf("a refusal released the throttle: %v, %d more calls", err, store.calls-before)
	}
}

func TestNothingDueWritesNothing(t *testing.T) {
	store := only(t, "Due")
	written, err := materialise(t, store, reader, morning)
	if err != nil || written != 0 {
		t.Errorf("wrote %d, %v; want nothing", written, err)
	}
	if store.calls != 1 {
		t.Errorf("%d store calls, want only the read", store.calls)
	}
}

type waiting struct {
	due   int
	units *domain.OpenedUnits
	err   error
}

const course = "018f5a00-0000-7000-8000-00000000c001"

func (w *waiting) Waiting(context.Context, string, time.Time) (ports.Evening, error) {
	evening := ports.Evening{Day: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC), Due: w.due, Units: w.units}
	if w.units != nil {
		evening.CourseID = course
	}
	return evening, w.err
}

func TestAStudentWithFlashcardsWaitingIsRemindedOncePerDay(t *testing.T) {
	practice := &waiting{due: 12}
	store := only(t, "Due", "InsertAbsent")
	app := over(store).WithPractice(practice)
	run := func() (int, error) {
		return app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning})
	}
	practice.err = errors.New("the lists are away")
	if _, err := run(); !errors.Is(err, practice.err) || len(store.inserted) != 0 {
		t.Fatalf("a failed read of the flashcards answered %v", err)
	}
	practice.err = nil
	if written, err := run(); err != nil || written != 1 {
		t.Fatalf("wrote %d, %v; want the reminder, at once after a failure", written, err)
	}
	got := store.inserted[0]
	if got.Kind != domain.PracticeReminder || got.Params != (domain.Practice{Count: 12}) || got.Target.Route != domain.RouteFlashcards ||
		got.DedupeKey != "practice:"+reader+":2026-10-10" || got.UserID != reader {
		t.Errorf("the reminder is %+v", got)
	}

	none := only(t, "Due")
	if written, err := over(none).WithPractice(&waiting{}).Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning}); err != nil || written != 0 {
		t.Errorf("with nothing waiting it wrote %d, %v", written, err)
	}
}

func TestTheEveningsReminderNamesTheUnitsThatOpened(t *testing.T) {
	units := &domain.OpenedUnits{Count: 2, Name: "Chương 3"}
	for name, c := range map[string]struct {
		due    int
		target domain.Target
	}{
		"with flashcards due": {due: 4, target: domain.Target{Route: domain.RouteFlashcards}},
		"alone":               {target: domain.Target{Route: domain.RouteCourse, CourseID: course}},
	} {
		t.Run(name, func(t *testing.T) {
			store := only(t, "Due", "InsertAbsent")
			app := over(store).WithPractice(&waiting{due: c.due, units: units})
			if written, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: reader, Now: morning}); err != nil || written != 1 {
				t.Fatalf("wrote %d, %v; want one reminder", written, err)
			}
			got := store.inserted[0]
			if got.Kind != domain.PracticeReminder || got.Params != (domain.Practice{Count: c.due, Units: units}) || *got.Target != c.target {
				t.Errorf("the reminder is %+v to %+v", got, *got.Target)
			}
		})
	}
}

func TestMaterialisingNamesAUser(t *testing.T) {
	store := only(t, "")
	if _, err := materialise(t, store, "", morning); !errors.Is(err, domain.ErrNoRecipient) {
		t.Errorf("err = %v, want ErrNoRecipient", err)
	}
	if store.calls != 0 {
		t.Errorf("the store was called %d times for no one", store.calls)
	}
}

func TestSweepingTheThrottleKeepsWhatHasNotExpired(t *testing.T) {
	store := only(t, "Due")
	app := over(store)
	run := func(user int, at time.Time) {
		t.Helper()
		if _, err := app.Commands.MaterialiseDue.Handle(context.Background(), command.MaterialiseDue{UserID: fmt.Sprintf("user-%d", user), Now: at}); err != nil {
			t.Fatal(err)
		}
	}
	for user := range 4100 {
		run(user, morning)
	}

	run(4100, morning.Add(time.Minute))
	before := store.calls
	run(0, morning.Add(time.Minute))
	if store.calls != before {
		t.Error("a sweep forgot a user who had run a minute before, and let them run again")
	}

	run(4101, morning.Add(6*time.Minute))
	before = store.calls
	run(0, morning.Add(6*time.Minute))
	if store.calls != before+1 {
		t.Errorf("a user whose five minutes were over did not run again: %d calls", store.calls-before)
	}
}
