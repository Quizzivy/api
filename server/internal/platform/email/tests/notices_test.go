package email_test

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"quizzivy/internal/platform/email"
)

var update = flag.Bool("update", false, "rewrite the golden renders of the notification emails")

const (
	someAttempt    = "0192a7c0-0000-7000-8000-000000000011"
	someAssignment = "0192a7c0-0000-7000-8000-000000000012"
	someClass      = "0192a7c0-0000-7000-8000-000000000013"
	someStudent    = "0192a7c0-0000-7000-8000-000000000014"
	someTeacher    = "0192a7c0-0000-7000-8000-000000000015"
	someThread     = "0192a7c0-0000-7000-8000-000000000016"
	someTest       = "0192a7c0-0000-7000-8000-000000000017"
	someRequest    = "0192a7c0-0000-7000-8000-000000000018"
)

var november = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

var closesAt = time.Date(2026, 11, 20, 14, 30, 0, 0, time.UTC)

// studentURL is the student host's origin, as appURL is the staff host's.
const studentURL = "https://my.quizzivy.com"

// noticeLinks is the page each notification email's fixture links to, on the
// host the dispatcher sends it from.
var noticeLinks = map[email.Template]string{
	email.AttemptFlagged:         "/teacher/attempts/" + someAttempt,
	email.AssignmentExtended:     "/assignments/" + someAssignment,
	email.AssignmentOpened:       "/assignments/" + someAssignment,
	email.AssignmentDueSoon:      "/assignments/" + someAssignment,
	email.AssignmentClosing:      "/teacher/assignments/" + someAssignment,
	email.ResultReady:            "/attempts/" + someAttempt + "/result",
	email.ContentShared:          "/teacher/shared-with-me",
	email.ClassTeacherChanged:    "/teacher/classes/" + someClass,
	email.SubmissionsDigest:      "/teacher/assignments/" + someAssignment,
	email.MessageReceived:        "/teacher/messages/student/" + someStudent,
	email.WeeklySummary:          "/teacher",
	email.AIAllowanceWarning:     "/teacher/settings/ai",
	email.AICreditRequest:        "/admin/ai",
	email.AICreditRequestDecided: "/teacher/settings/ai",
}

// noticeFixture is tmpl's params as its Preparer fills them, for a recipient
// called name.
func noticeFixture(t *testing.T, tmpl email.Template, name string) email.Params {
	t.Helper()
	switch tmpl {
	case email.AttemptFlagged:
		return email.AttemptFlaggedParams{AttemptID: someAttempt, FullName: name, StudentName: "Lê Hoàng Nam", Title: "Đề giữa kỳ", FocusLost: 3}
	case email.AssignmentExtended:
		return email.AssignmentExtendedParams{AssignmentID: someAssignment, FullName: name, Title: "Đề giữa kỳ", ClosesAt: closesAt}
	case email.AssignmentOpened:
		return email.AssignmentOpenedParams{AssignmentID: someAssignment, FullName: name, Title: "Đề giữa kỳ", ClosesAt: closesAt}
	case email.AssignmentDueSoon:
		return email.AssignmentDueSoonParams{AssignmentID: someAssignment, Lead: email.LeadDay, FullName: name, Title: "Đề giữa kỳ", ClosesAt: closesAt, HoursLeft: 24}
	case email.AssignmentClosing:
		return email.AssignmentClosingParams{AssignmentID: someAssignment, FullName: name, Title: "Đề giữa kỳ", ClosesAt: closesAt, NotSubmitted: 4}
	case email.ResultReady:
		return email.ResultReadyParams{AttemptID: someAttempt, FullName: name, Title: "Đề giữa kỳ"}
	case email.ContentShared:
		return email.ContentSharedParams{Kind: email.SharedTest, ResourceID: someTest, FullName: name, SharerName: "Nguyễn Thị Lan", Name: "Đề giữa kỳ", Access: email.SharedEdit}
	case email.ClassTeacherChanged:
		return email.ClassTeacherChangedParams{ClassID: someClass, FullName: name, ClassName: "IELTS Foundation A"}
	case email.SubmissionsDigest:
		return email.SubmissionsDigestParams{AssignmentID: someAssignment, From: time.Date(2026, 11, 20, 7, 0, 0, 0, time.UTC), FullName: name, Title: "Đề giữa kỳ", Count: 6, ToGrade: 2}
	case email.MessageReceived:
		return email.MessageReceivedParams{ConversationID: someThread, StudentID: someStudent, FullName: name, SenderName: "Lê Hà My", Count: 1}
	case email.WeeklySummary:
		return email.WeeklySummaryParams{WeekOf: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), Count: 12, ToGrade: 3, Flagged: 1, ClassNames: []string{"IELTS Foundation A", "TOEIC 2"},
			Attendance: []email.WeeklyAttendance{{ClassName: "IELTS Foundation A", Rate: 92, Sessions: 3}, {ClassName: "TOEIC 2", Rate: 100, Sessions: 1}}, FullName: name}
	case email.AIAllowanceWarning:
		return email.AIAllowanceWarningParams{Month: november, FullName: name, Used: 16_500, Allowance: 20_000}
	case email.AICreditRequest:
		return email.AICreditRequestParams{RequestID: someRequest, FullName: name, TeacherName: "Nguyễn Thị Lan", Credits: 5_000}
	case email.AICreditRequestDecided:
		return email.AICreditRequestDecidedParams{RequestID: someRequest, FullName: name, Credits: 5_000, Decision: email.CreditsApproved, Month: november}
	}
	t.Fatalf("no fixture for template %q", tmpl)
	return nil
}

func notices() []email.Template {
	var out []email.Template
	for _, tmpl := range email.Templates() {
		if email.Prepared(tmpl) {
			out = append(out, tmpl)
		}
	}
	return out
}

// TestEveryNotificationEmailIsPreparedAndHasItsKillSwitch fails when a
// notification email is added without being Prepared (its row holds ids, so it
// cannot render without its Preparer), or when the names NOTIFY_EMAIL_EVENTS
// takes drift from the plan's: T-R7.13's ten, the AI assistant's three of
// T-R7.23, and the opening of T-V11.5.
func TestEveryNotificationEmailIsPreparedAndHasItsKillSwitch(t *testing.T) {
	want := []email.Template{
		email.AttemptFlagged, email.AssignmentExtended, email.AssignmentOpened, email.AssignmentDueSoon, email.AssignmentClosing, email.ResultReady,
		email.ContentShared, email.ClassTeacherChanged, email.SubmissionsDigest, email.MessageReceived, email.WeeklySummary,
		email.AIAllowanceWarning, email.AICreditRequest, email.AICreditRequestDecided,
	}
	if got := notices(); !slices.Equal(got, want) {
		t.Errorf("the Prepared templates are %v, want %v", got, want)
	}
	events := []string{
		"attempt.flagged", "assignment.extended", "assignment.opened", "assignment.due_soon", "assignment.closing", "result.ready",
		"content.shared", "class.teacher_changed", "attempt.submitted", "message.received", "summary.weekly",
		"ai.allowance_warning", "ai.credit_request", "ai.credit_request.decided",
	}
	if got := email.NotifyEvents(); !slices.Equal(got, events) {
		t.Errorf("NOTIFY_EMAIL_EVENTS takes %v, want %v", got, events)
	}
	for _, tmpl := range []email.Template{email.AccountInvite, email.PasswordResetLink, email.SignInInvite, email.DataExportReady, email.LeadReceived} {
		if email.Prepared(tmpl) || email.Event(tmpl) != "" {
			t.Errorf("R5's %s changed: prepared %v, event %q", tmpl, email.Prepared(tmpl), email.Event(tmpl))
		}
	}
	for _, tmpl := range want {
		if email.NeedsSecret(tmpl) {
			t.Errorf("%s carries a secret", tmpl)
		}
	}
	for _, tmpl := range []email.Template{email.AIAllowanceWarning, email.AICreditRequest, email.AICreditRequestDecided} {
		if !email.StaffOnly(tmpl) {
			t.Errorf("%s links into the student host", tmpl)
		}
	}
}

// noSwitch are the notification emails that no switch turns off: a link that
// offered one would lead to a page without it.
var noSwitch = []email.Template{email.AIAllowanceWarning, email.AICreditRequest, email.AICreditRequestDecided}

// TestEveryNotificationEmailEndsWithALinkToTheRecipientsOwnSettings fails
// when a notification email loses its footer, or links a teacher to the
// student's settings or a student to the teacher workspace's, and when an email
// without a switch offers to change which emails its reader gets.
func TestEveryNotificationEmailEndsWithALinkToTheRecipientsOwnSettings(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	words := map[string]string{"vi": "Chọn loại email bạn muốn nhận", "en": "Change which emails you get"}
	for _, tmpl := range notices() {
		for _, locale := range email.Locales {
			for _, staff := range []bool{true, false} {
				l := letterFor(t, tmpl, locale, "An")
				l.Staff = staff
				got, err := r.Render(l)
				if err != nil {
					t.Fatalf("%s/%s: %v", tmpl, locale, err)
				}
				settings := appURL + "/settings/notifications"
				if staff {
					settings = appURL + "/teacher/settings/notifications"
				}
				if slices.Contains(noSwitch, tmpl) {
					if strings.Contains(got.Text+got.HTML, "/settings/notifications") || strings.Contains(got.Text+got.HTML, words[locale]) {
						t.Errorf("%s/%s offers a switch it does not have:\n%s", tmpl, locale, got.Text)
					}
					continue
				}
				if !strings.HasSuffix(got.Text, words[locale]+":\n"+settings+"\n") {
					t.Errorf("%s/%s (staff %v): the text part does not end with the footer to %s:\n%s", tmpl, locale, staff, settings, got.Text)
				}
				if !strings.Contains(got.HTML, `<a href="`+settings+`">`+words[locale]+`</a>`) {
					t.Errorf("%s/%s (staff %v): the HTML part has no footer link to %s", tmpl, locale, staff, settings)
				}
			}
		}
	}
}

// forbidden are the fields no notification email's params may have: a
// message's body or excerpt, a file's name, a join code, a password or a
// score (77-r7.md, T-R7.13).
var forbidden = []string{"body", "excerpt", "filename", "joincode", "code", "password", "secret", "token", "score", "percent", "points", "band", "answer"}

func TestNoNotificationEmailCanCarryABodyACodeAPasswordOrAScore(t *testing.T) {
	for _, tmpl := range notices() {
		typ := reflect.TypeOf(noticeFixture(t, tmpl, "An"))
		for i := range typ.NumField() {
			name := strings.ToLower(typ.Field(i).Name)
			for _, word := range forbidden {
				if strings.Contains(name, word) {
					t.Errorf("%s's params have the field %s", tmpl, typ.Field(i).Name)
				}
			}
		}
	}
}

func TestAMessageEmailNamesTheSenderAndTheClassAndLinksToTheThread(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		params email.MessageReceivedParams
		link   string
		says   map[string]string
	}{
		{email.MessageReceivedParams{ConversationID: someThread, StudentID: someStudent, SenderName: "Lê Hà My", Count: 3},
			"/teacher/messages/student/" + someStudent,
			map[string]string{"vi": "Bạn có 3 tin nhắn chưa đọc", "en": "You have 3 unread messages"}},
		{email.MessageReceivedParams{ConversationID: someThread, ColleagueID: someTeacher, SenderName: "Thầy Khoa", Count: 1},
			"/teacher/messages/colleagues/" + someTeacher,
			map[string]string{"vi": "Thầy Khoa đã gửi tin nhắn cho bạn.", "en": "Thầy Khoa sent you a message."}},
		{email.MessageReceivedParams{ConversationID: someThread, TeacherID: someTeacher, SenderName: "Cô Thương", Count: 1},
			"/messages/teacher/" + someTeacher,
			map[string]string{"vi": "Cô Thương đã gửi tin nhắn cho bạn.", "en": "Cô Thương sent you a message."}},
		{email.MessageReceivedParams{ConversationID: someThread, ClassID: someClass, ClassName: "IELTS Foundation A", SenderName: "Cô Thương", Count: 1},
			"/messages/class/" + someClass,
			map[string]string{"vi": "thông báo mới trong lớp IELTS Foundation A", "en": "new announcement in IELTS Foundation A"}},
	} {
		for _, locale := range email.Locales {
			got, err := r.Render(email.Letter{Locale: locale, Org: "Trung tâm", AppURL: appURL, Params: c.params})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.Text, appURL+c.link+"\n") || !strings.Contains(got.Text, c.says[locale]) {
				t.Errorf("%s: the message email lacks %q or the link %s:\n%s", locale, c.says[locale], c.link, got.Text)
			}
			if !strings.Contains(got.Subject, c.params.SenderName) && !strings.Contains(got.Subject, c.params.ClassName) {
				t.Errorf("%s: the subject %q names neither the sender nor the class", locale, got.Subject)
			}
		}
	}
}

// TestASharersMessageIsEscapedAndShownOnlyWhenWritten fails when the
// sharer's own words, which the share email carries (DG-90), reach the HTML
// part unescaped, or when an empty paragraph stands where there is none.
func TestASharersMessageIsEscapedAndShownOnlyWhenWritten(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	message := `Dùng cho lớp tối <b>nhé</b>`
	shared := noticeFixture(t, email.ContentShared, "An").(email.ContentSharedParams)
	shared.Message = &message
	got, err := r.Render(email.Letter{Locale: "vi", Org: "Trung tâm", AppURL: appURL, Params: shared, Staff: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Text, "\n\nLời nhắn: "+message+"\n\n") || strings.Contains(got.HTML, "<b>nhé</b>") || !strings.Contains(got.HTML, "&lt;b&gt;nhé&lt;/b&gt;") {
		t.Errorf("the sharer's message is missing or unescaped:\n%s\n%s", got.Text, got.HTML)
	}
	shared.Message = nil
	got, err = r.Render(email.Letter{Locale: "vi", Org: "Trung tâm", AppURL: appURL, Params: shared, Staff: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Text, "Lời nhắn") || strings.Contains(got.Text, "\n\n\n") || strings.Contains(got.HTML, "<p></p>") {
		t.Errorf("a share without a message renders a gap or a label:\n%s", got.Text)
	}
}

// golden lists the renders kept in testdata/golden: every notification
// email with its fixture, and the variants whose wording differs.
func golden(t *testing.T) map[string]email.Letter {
	t.Helper()
	saigon, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]email.Letter{}
	add := func(name string, p email.Params, staff bool) {
		host := studentURL
		if staff {
			host = appURL
		}
		for _, locale := range email.Locales {
			out[name+"."+locale] = email.Letter{Locale: locale, Org: "Trung tâm Ánh Dương", AppURL: host, Params: p, Zone: saigon, Staff: staff}
		}
	}
	for _, tmpl := range notices() {
		add(string(tmpl), noticeFixture(t, tmpl, "Nguyễn Văn An"), email.StaffOnly(tmpl) || tmpl == email.MessageReceived)
	}
	soon := noticeFixture(t, email.AssignmentDueSoon, "Nguyễn Văn An").(email.AssignmentDueSoonParams)
	soon.Lead, soon.HoursLeft = email.LeadHour, 1
	add("assignment_due_soon.hour", soon, false)
	soon.HoursLeft = 0
	add("assignment_due_soon.minutes", soon, false)
	soon.Lead, soon.HoursLeft = email.LeadDay, 9
	add("assignment_due_soon.held", soon, false)
	previous := noticeFixture(t, email.ClassTeacherChanged, "Nguyễn Văn An").(email.ClassTeacherChangedParams)
	previous.Previous, previous.TeacherName = true, "Trần Minh Khoa"
	add("class_teacher_changed.previous", previous, true)
	message := "Cô dùng bộ này cho lớp tối nhé."
	set := noticeFixture(t, email.ContentShared, "Nguyễn Văn An").(email.ContentSharedParams)
	set.Kind, set.Access, set.Message = email.SharedQuestionSet, email.SharedUse, &message
	add("content_shared.set", set, true)
	for name, kind := range map[string]string{"word_list": email.SharedWordList, "course": email.SharedCourse} {
		shared := noticeFixture(t, email.ContentShared, "Nguyễn Văn An").(email.ContentSharedParams)
		shared.Kind = kind
		add("content_shared."+name, shared, true)
	}
	announcement := email.MessageReceivedParams{ConversationID: someThread, ClassID: someClass, FullName: "Nguyễn Văn An", SenderName: "Cô Thương", ClassName: "IELTS Foundation A", Count: 2}
	add("message_received.announcement", announcement, false)
	one := noticeFixture(t, email.SubmissionsDigest, "Nguyễn Văn An").(email.SubmissionsDigestParams)
	one.Count, one.ToGrade = 1, 0
	add("submissions_digest.one", one, true)
	unmarked := noticeFixture(t, email.WeeklySummary, "Nguyễn Văn An").(email.WeeklySummaryParams)
	unmarked.Attendance = nil
	add("weekly_summary.unmarked", unmarked, true)
	declined := noticeFixture(t, email.AICreditRequestDecided, "Nguyễn Văn An").(email.AICreditRequestDecidedParams)
	declined.Decision = email.CreditsDeclined
	add("ai_credit_request_decided.declined", declined, true)
	return out
}

// TestNotificationEmailsMatchTheirGoldenRenders fails when a notification
// email's subject, text or HTML changes in either language. A deliberate
// change is made with go test -run TestNotificationEmailsMatchTheirGoldenRenders
// -update, and the new files are read in review: they are the copy the owner
// signs off.
func TestNotificationEmailsMatchTheirGoldenRenders(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join("testdata", "golden")
	if *update {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for name, letter := range golden(t) {
		got, err := r.Render(letter)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		rendered := "Subject: " + got.Subject + "\n\n" + got.Text + "\n----- html -----\n" + got.HTML
		path := filepath.Join(dir, name+".golden")
		if *update {
			if err := os.WriteFile(path, []byte(rendered), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%s: %v (run with -update to write it)", name, err)
		}
		if string(want) != rendered {
			t.Errorf("%s renders differently from %s:\n%s", name, path, rendered)
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.golden"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(golden(t)) {
		t.Errorf("%d golden files for %d renders: remove the files no render writes", len(files), len(golden(t)))
	}
}

func TestCreditsAreGroupedByThousands(t *testing.T) {
	for c, want := range map[email.Credits]string{0: "0", 7: "7", 999: "999", 1_000: "1.000", 16_500: "16.500", 100_000: "100.000", 20_000_000: "20.000.000", -1_500: "-1.500"} {
		if got := c.Grouped("."); got != want {
			t.Errorf("%d is written %q, want %q", c, got, want)
		}
	}
}

// TestTheAIEmailsWriteTheirFiguresAndMonthInTheReadersLanguage fails when an
// AI email writes a number of credits without its thousands grouped as the
// reader's language groups them, names the wrong month, or tells a declined
// teacher that their allowance grew.
func TestTheAIEmailsWriteTheirFiguresAndMonthInTheReadersLanguage(t *testing.T) {
	r, err := email.NewRenderer()
	if err != nil {
		t.Fatal(err)
	}
	render := func(p email.Params, locale string) email.Rendered {
		t.Helper()
		got, err := r.Render(email.Letter{Locale: locale, Org: "Trung tâm", AppURL: appURL, Params: p, Staff: true})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	warning := noticeFixture(t, email.AIAllowanceWarning, "An")
	for locale, says := range map[string][]string{
		"vi": {"16.500 trên 20.000 tín dụng AI trong tháng 11/2026"},
		"en": {"16,500 of your 20,000 AI credits for November 2026"},
	} {
		got := render(warning, locale)
		for _, want := range says {
			if !strings.Contains(got.Subject, want) || !strings.Contains(got.Text, want) {
				t.Errorf("%s: the warning lacks %q:\n%s\n%s", locale, want, got.Subject, got.Text)
			}
		}
	}
	request := noticeFixture(t, email.AICreditRequest, "An")
	for locale, want := range map[string]string{"vi": "Nguyễn Thị Lan xin thêm 5.000 tín dụng AI", "en": "Nguyễn Thị Lan asked for 5,000 more AI credits"} {
		if got := render(request, locale); !strings.Contains(got.Subject, want) {
			t.Errorf("%s: the request's subject is %q, want %q", locale, got.Subject, want)
		}
	}
	decided := noticeFixture(t, email.AICreditRequestDecided, "An").(email.AICreditRequestDecidedParams)
	for _, c := range []struct {
		decision, locale, says, never string
	}{
		{email.CreditsApproved, "vi", "đã được cộng vào hạn mức tháng 11/2026", "không thay đổi"},
		{email.CreditsApproved, "en", "added to your allowance for November 2026", "has not changed"},
		{email.CreditsDeclined, "vi", "đã bị từ chối. Hạn mức của bạn không thay đổi.", "được cộng"},
		{email.CreditsDeclined, "en", "was declined. Your allowance has not changed.", "added"},
	} {
		decided.Decision = c.decision
		got := render(decided, c.locale)
		if !strings.Contains(got.Text, c.says) || strings.Contains(got.Text, c.never) {
			t.Errorf("%s/%s: the decision email does not say %q, or says %q:\n%s", c.decision, c.locale, c.says, c.never, got.Text)
		}
	}
}
