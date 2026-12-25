package adapters_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"quizzivy/internal/core/adapters"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	timetabledomain "quizzivy/internal/modules/timetable/domain"
	"quizzivy/internal/platform/email"
)

type facts struct {
	adapters.NotificationFacts
	on, found bool
	err       error
	asked     *notificationsdomain.Event
}

func (f *facts) Recipient(_ context.Context, _ string, sw *notificationsdomain.Event) (string, bool, error) {
	f.asked = sw
	return "Cô Lan", f.on, f.err
}

func (f *facts) AllowanceWarning(_ context.Context, _ string, p email.AIAllowanceWarningParams, _ time.Time) (email.AIAllowanceWarningParams, bool, error) {
	p.Used, p.Allowance = 16_500, 20_000
	return p, f.found, nil
}

func (f *facts) CreditRequest(_ context.Context, _ string, p email.AICreditRequestParams, _ time.Time) (email.AICreditRequestParams, bool, error) {
	p.TeacherName, p.Credits = "Nguyễn Thị Lan", 5_000
	return p, f.found, nil
}

func (f *facts) CreditDecision(_ context.Context, _ string, p email.AICreditRequestDecidedParams, _ time.Time) (email.AICreditRequestDecidedParams, bool, error) {
	p.Credits, p.Decision = 5_000, email.CreditsApproved
	return p, f.found, nil
}

func (f *facts) Flagged(_ context.Context, _ string, p email.AttemptFlaggedParams, _ time.Time) (email.AttemptFlaggedParams, bool, error) {
	p.Title, p.StudentName = "Đề", "Nam"
	return p, f.found, nil
}

// TestANotificationEmailIsSentOnlyWhileItIsOnAndStillTrue fails when a
// Preparer sends an email NOTIFY_EMAIL_EVENTS turned off, one whose switch
// the recipient turned off since, or one its read no longer finds true, or
// hides a failed read, which the dispatcher must retry.
func TestANotificationEmailIsSentOnlyWhileItIsOnAndStillTrue(t *testing.T) {
	draft := email.Draft{ToUserID: "0192a7c0-0000-7000-8000-0000000000a1", Params: email.AttemptFlaggedParams{AttemptID: "0192a7c0-0000-7000-8000-0000000000a2"}}
	for name, c := range map[string]struct {
		f     *facts
		sends func(string) bool
		send  bool
		err   bool
	}{
		"on and true":                      {&facts{on: true, found: true}, nil, true, false},
		"turned off by NOTIFY_EMAIL_EVENT": {&facts{on: true, found: true}, func(string) bool { return false }, false, false},
		"its switch is off":                {&facts{on: false, found: true}, nil, false, false},
		"no longer true":                   {&facts{on: true, found: false}, nil, false, false},
		"the read failed":                  {&facts{err: errors.New("database gone")}, nil, false, true},
	} {
		p, send, err := adapters.NotificationPreparers(c.f, c.sends)[email.AttemptFlagged].Prepare(context.Background(), draft)
		if send != c.send || (err != nil) != c.err {
			t.Errorf("%s: send %v, err %v", name, send, err)
		}
		if send {
			if got := p.(email.AttemptFlaggedParams); got.FullName != "Cô Lan" || got.Title != "Đề" || got.AttemptID != "0192a7c0-0000-7000-8000-0000000000a2" {
				t.Errorf("%s: the prepared params are %+v", name, got)
			}
			if c.f.asked == nil || *c.f.asked != notificationsdomain.EventAttemptFlagged {
				t.Errorf("%s: the switch asked about is %v", name, c.f.asked)
			}
		}
	}
}

// TestAnEmailFollowsTheSwitchThatSaysItDoes fails when an email that offers
// "Change which emails you get" asks about no switch, as a share and a change
// of teacher did before T-V11.5, or when a new test's opening follows the
// reminder's switch. facts answers what they are asked before any read.
func TestAnEmailFollowsTheSwitchThatSaysItDoes(t *testing.T) {
	const someone, thing = "0192a7c0-0000-7000-8000-0000000000a1", "0192a7c0-0000-7000-8000-0000000000a2"
	for _, c := range []struct {
		params email.Params
		want   notificationsdomain.Event
	}{
		{email.ContentSharedParams{ResourceID: thing}, notificationsdomain.EventContentShared},
		{email.ClassTeacherChangedParams{ClassID: thing}, notificationsdomain.EventContentShared},
		{email.SessionChangedByColleagueParams{NoticeID: thing}, notificationsdomain.EventContentShared},
		{email.SessionChangedParams{NoticeID: thing}, notificationsdomain.EventSessionChanged},
		{email.AssignmentOpenedParams{AssignmentID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AssignmentExtendedParams{AssignmentID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AssignmentDueSoonParams{AssignmentID: thing}, notificationsdomain.EventAssignmentDueSoon},
		{email.AssignmentRescheduledParams{AssignmentID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AssignmentReopenedParams{AssignmentID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AssignmentDeletedParams{AssignmentID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AttemptExtendedParams{AttemptID: thing}, notificationsdomain.EventAssignmentOpened},
		{email.AssignmentMissedParams{AssignmentID: thing}, notificationsdomain.EventAssignmentDueSoon},
		{email.ResultChangedParams{AttemptID: thing}, notificationsdomain.EventResultReady},
	} {
		f := &facts{on: false}
		_, send, err := adapters.NotificationPreparers(f, nil)[c.params.Template()].Prepare(context.Background(), email.Draft{ToUserID: someone, Params: c.params})
		if err != nil || send {
			t.Errorf("%s with its switch off: send %v, err %v", c.params.Template(), send, err)
		}
		if f.asked == nil || *f.asked != c.want {
			t.Errorf("%s asks about the switch %v, want %s", c.params.Template(), f.asked, c.want)
		}
	}
}

// TestAnAttemptThatNoLongerCountsAndTheDigestAskNoSwitch fails when a student
// can turn off being told that an attempt of theirs was voided or reset, or
// when a switch or NOTIFY_EMAIL_EVENTS stops the digest itself, whose lines
// each answer to their own.
func TestAnAttemptThatNoLongerCountsAndTheDigestAskNoSwitch(t *testing.T) {
	for _, tmpl := range []email.Template{email.AttemptReset, email.AttemptVoided, email.StudentDigest} {
		params, err := email.DecodeParams(tmpl, []byte(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		f := &facts{on: false}
		off := func(string) bool { return tmpl != email.StudentDigest }
		if _, _, err := adapters.NotificationPreparers(f, off)[tmpl].Prepare(context.Background(), email.Draft{ToUserID: "0192a7c0-0000-7000-8000-0000000000a1", Params: params}); err != nil {
			t.Fatal(err)
		}
		if f.asked != nil {
			t.Errorf("%s asked about the switch %v, want none", tmpl, *f.asked)
		}
	}
	digest, send, err := adapters.NotificationPreparers(&facts{on: true}, func(string) bool { return false })[email.StudentDigest].
		Prepare(context.Background(), email.Draft{ToUserID: "0192a7c0-0000-7000-8000-0000000000a1", Params: email.StudentDigestParams{}})
	if err != nil || !send || digest.(email.StudentDigestParams).FullName != "Cô Lan" {
		t.Errorf("with every email turned off the digest prepares as %+v (send %v, err %v)", digest, send, err)
	}
}

// TestEveryNotificationEmailHasAPreparerAndTheModulesName fails when a
// Prepared template has no Preparer, so that no dispatcher would ever send
// it, or when the notifications module's list of emails, kill-switch names
// or bucket drift from the email platform's.
func TestEveryNotificationEmailHasAPreparerAndTheModulesName(t *testing.T) {
	preparers := adapters.NotificationPreparers(&facts{}, nil)
	var prepared []string
	for _, tmpl := range email.Templates() {
		if !email.Prepared(tmpl) {
			continue
		}
		prepared = append(prepared, string(tmpl))
		if preparers[tmpl] == nil {
			t.Errorf("%s has no Preparer", tmpl)
		}
		if got := notificationsdomain.EmailTemplate(tmpl).Event(); got != email.Event(tmpl) {
			t.Errorf("%s is turned off by %q in the module and %q in the platform", tmpl, got, email.Event(tmpl))
		}
	}
	module := []string{
		string(notificationsdomain.EmailAttemptFlagged), string(notificationsdomain.EmailAssignmentExtended), string(notificationsdomain.EmailAssignmentOpened), string(notificationsdomain.EmailAssignmentDueSoon),
		string(notificationsdomain.EmailAssignmentClosing), string(notificationsdomain.EmailResultReady), string(notificationsdomain.EmailContentShared),
		string(notificationsdomain.EmailClassTeacherChanged), string(notificationsdomain.EmailSessionChanged), string(notificationsdomain.EmailSessionByColleague), string(notificationsdomain.EmailSubmissionsDigest), string(notificationsdomain.EmailMessageReceived),
		string(notificationsdomain.EmailWeeklySummary), string(notificationsdomain.EmailAIAllowanceWarning),
		string(notificationsdomain.EmailAICreditRequest), string(notificationsdomain.EmailAICreditRequestDecided),
		string(notificationsdomain.EmailAssignmentRescheduled), string(notificationsdomain.EmailAssignmentReopened), string(notificationsdomain.EmailAssignmentDeleted),
		string(notificationsdomain.EmailAssignmentMissed), string(notificationsdomain.EmailAttemptExtended), string(notificationsdomain.EmailAttemptReset),
		string(notificationsdomain.EmailAttemptVoided), string(notificationsdomain.EmailResultChanged), string(email.StudentDigest),
	}
	if !slices.Equal(prepared, module) {
		t.Errorf("the platform's notification emails are %v, the module's %v", prepared, module)
	}
	if notificationsdomain.SessionsEmailDelay != timetabledomain.NoticeWindow {
		t.Errorf("the email about a class's sessions waits %v, and they join its notice for %v", notificationsdomain.SessionsEmailDelay, timetabledomain.NoticeWindow)
	}
	if email.DigestBucket != notificationsdomain.SubmittedBucket {
		t.Errorf("the digest's bucket is %v, the in-app item's %v", email.DigestBucket, notificationsdomain.SubmittedBucket)
	}
}

// TestTheAIEmailsAskNoSwitchAndDropWhatIsNoLongerTrue fails when one of the
// AI assistant's emails (T-R7.23) is held to a switch, which none of them
// has, is sent once its read no longer finds it true or NOTIFY_EMAIL_EVENTS
// names it off, or is sent without what its read filled in.
func TestTheAIEmailsAskNoSwitchAndDropWhatIsNoLongerTrue(t *testing.T) {
	const reader, request = "0192a7c0-0000-7000-8000-0000000000a1", "0192a7c0-0000-7000-8000-0000000000a3"
	november := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		params email.Params
		filled func(email.Params) bool
	}{
		{email.AIAllowanceWarningParams{Month: november}, func(p email.Params) bool {
			w := p.(email.AIAllowanceWarningParams)
			return w.Used == 16_500 && w.Allowance == 20_000 && w.Month.Equal(november)
		}},
		{email.AICreditRequestParams{RequestID: request}, func(p email.Params) bool {
			r := p.(email.AICreditRequestParams)
			return r.TeacherName == "Nguyễn Thị Lan" && r.Credits == 5_000 && r.RequestID == request
		}},
		{email.AICreditRequestDecidedParams{RequestID: request}, func(p email.Params) bool {
			d := p.(email.AICreditRequestDecidedParams)
			return d.Decision == email.CreditsApproved && d.Credits == 5_000 && d.RequestID == request
		}},
	} {
		tmpl := c.params.Template()
		draft := email.Draft{ToUserID: reader, Params: c.params}
		f := &facts{on: true, found: true}
		p, send, err := adapters.NotificationPreparers(f, nil)[tmpl].Prepare(context.Background(), draft)
		if err != nil || !send || p.Template() != tmpl || !c.filled(p) {
			t.Errorf("%s prepares as %+v (send %v, err %v)", tmpl, p, send, err)
			continue
		}
		if f.asked != nil {
			t.Errorf("%s asked about the switch %v, want none", tmpl, *f.asked)
		}
		if _, send, _ := adapters.NotificationPreparers(&facts{on: true, found: false}, nil)[tmpl].Prepare(context.Background(), draft); send {
			t.Errorf("%s is sent once its read finds it no longer true", tmpl)
		}
		off := func(event string) bool { return event != email.Event(tmpl) }
		if _, send, _ := adapters.NotificationPreparers(&facts{on: true, found: true}, off)[tmpl].Prepare(context.Background(), draft); send {
			t.Errorf("%s is sent while NOTIFY_EMAIL_EVENTS leaves %s out", tmpl, email.Event(tmpl))
		}
	}
}
