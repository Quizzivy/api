package email

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The templates of the notification emails (T-R7.13). Each is written for one
// event of the recipient's notification switches, or for one that has none,
// and each is Prepared: its outbox row holds ids, and the template's Preparer
// reads what the message says, and whether it is still worth sending, when
// the dispatcher is about to send it. No params type here carries a message
// body, a join code or a password, and ResultChangedParams alone a score.
const (
	AttemptFlagged      Template = "attempt_flagged"
	AssignmentExtended  Template = "assignment_extended"
	AssignmentOpened    Template = "assignment_opened"
	AssignmentDueSoon   Template = "assignment_due_soon"
	AssignmentClosing   Template = "assignment_closing"
	ResultReady         Template = "result_ready"
	ContentShared       Template = "content_shared"
	ClassTeacherChanged Template = "class_teacher_changed"
	SessionChanged      Template = "session_changed"
	SubmissionsDigest   Template = "submissions_digest"
	MessageReceived     Template = "message_received"
	WeeklySummary       Template = "weekly_summary"
	// What a teacher does to one student's work, or time to a test they did not
	// hand in (T-V11.14).
	AssignmentRescheduled Template = "assignment_rescheduled"
	AssignmentReopened    Template = "assignment_reopened"
	AssignmentDeleted     Template = "assignment_deleted"
	AssignmentMissed      Template = "assignment_missed"
	AttemptExtended       Template = "attempt_extended"
	AttemptReset          Template = "attempt_reset"
	AttemptVoided         Template = "attempt_voided"
	ResultChanged         Template = "result_changed"
	// SessionChangedByColleague is SessionChanged for the class's own teacher.
	SessionChangedByColleague Template = "session_changed_by_colleague"
	// The AI assistant's three (T-R7.23), which no switch governs.
	AIAllowanceWarning     Template = "ai_allowance_warning"
	AICreditRequest        Template = "ai_credit_request"
	AICreditRequestDecided Template = "ai_credit_request_decided"
)

// The values of ContentSharedParams.Kind and .Access, as the contract's
// ShareKind and ShareAccess.
const (
	SharedTest        = "test"
	SharedQuestionSet = "question_set"
	SharedWordList    = "word_list"
	SharedCourse      = "course"
	SharedUse         = "use"
	SharedEdit        = "edit"
)

// The values of AICreditRequestDecidedParams.Decision, as the contract's
// NotificationParams.decision.
const (
	CreditsApproved = "approved"
	CreditsDeclined = "declined"
)

// The leads of AssignmentDueSoonParams, as the notifications module's.
const (
	LeadDay  = "24h"
	LeadHour = "1h"
)

// AttemptFlaggedParams tell a teacher that the integrity policy flagged a
// student's attempt. The outbox holds AttemptID; FullName (the recipient's),
// StudentName, Title and FocusLost are read when it is sent.
type AttemptFlaggedParams struct {
	AttemptID   string `json:"attemptId"`
	FullName    string `json:"fullName,omitempty"`
	StudentName string `json:"studentName,omitempty"`
	Title       string `json:"title,omitempty"`
	FocusLost   int    `json:"focusLost,omitempty"`
}

// AssignmentExtendedParams tell a student that a teacher moved their close.
// The outbox holds AssignmentID; FullName, Title, TeacherName and ClosesAt, the
// student's own close, are read when it is sent.
type AssignmentExtendedParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AssignmentRescheduledParams tell a student that a teacher moved the window of
// an assignment. The outbox holds AssignmentID; FullName, Title, TeacherName,
// OpensAt, zero once it has opened, and ClosesAt, the student's own close, are
// read when it is sent.
type AssignmentRescheduledParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	OpensAt      time.Time `json:"opensAt,omitzero"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AssignmentReopenedParams tell a student that a teacher opened a closed
// assignment again. The outbox holds AssignmentID; the rest is read when it is
// sent, as for AssignmentExtendedParams.
type AssignmentReopenedParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AssignmentDeletedParams tell a student that a teacher deleted an assignment
// that had opened to them. The outbox holds AssignmentID, which names nothing
// any more; FullName, Title and TeacherName are read from the student's own
// notification when it is sent.
type AssignmentDeletedParams struct {
	AssignmentID string `json:"assignmentId"`
	FullName     string `json:"fullName,omitempty"`
	Title        string `json:"title,omitempty"`
	TeacherName  string `json:"teacherName,omitempty"`
}

// AssignmentMissedParams tell a student, the morning after, that a test closed
// without a paper of theirs. The outbox holds AssignmentID; FullName, Title,
// TeacherName, whose assignment it is, and ClosesAt, when it closed for the
// student, are read when it is sent.
type AssignmentMissedParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AttemptExtendedParams tell a student that a teacher gave the attempt they are
// taking more time. The outbox holds AttemptID and Minutes; AssignmentID, whose
// page it links to, FullName, Title, TeacherName and Deadline are read when it
// is sent.
type AttemptExtendedParams struct {
	AttemptID    string    `json:"attemptId"`
	Minutes      int       `json:"minutes"`
	AssignmentID string    `json:"assignmentId,omitempty"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	Deadline     time.Time `json:"deadline,omitzero"`
}

// AttemptResetParams tell a student that they may take a test again. The outbox
// holds AttemptID, the attempt that no longer counts; the rest is read when it
// is sent, ClosesAt being the student's own close.
type AttemptResetParams struct {
	AttemptID    string    `json:"attemptId"`
	AssignmentID string    `json:"assignmentId,omitempty"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	TeacherName  string    `json:"teacherName,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AttemptVoidedParams tell a student that an attempt of theirs no longer
// counts. The outbox holds AttemptID; the rest is read when it is sent. It does
// not carry the teacher's reason.
type AttemptVoidedParams struct {
	AttemptID    string `json:"attemptId"`
	AssignmentID string `json:"assignmentId,omitempty"`
	FullName     string `json:"fullName,omitempty"`
	Title        string `json:"title,omitempty"`
	TeacherName  string `json:"teacherName,omitempty"`
}

// ResultChangedParams tell a student that a teacher changed a mark they had
// been shown. The outbox holds AttemptID; FullName, Title, TeacherName, the
// mark before, the mark now and the most the paper can earn are read when it is
// sent, while the review policy shows them the score.
type ResultChangedParams struct {
	AttemptID     string `json:"attemptId"`
	FullName      string `json:"fullName,omitempty"`
	Title         string `json:"title,omitempty"`
	TeacherName   string `json:"teacherName,omitempty"`
	PreviousScore Points `json:"previousScore,omitempty"`
	Score         Points `json:"score,omitempty"`
	MaxScore      Points `json:"maxScore,omitempty"`
}

// Points is a mark, which an email writes as the app does: with no zeros past
// the ones it needs, and at most two decimals.
type Points float64

// With writes p with point between its whole and its decimals: "," in
// Vietnamese, "." in English.
func (p Points) With(point string) string {
	return strings.Replace(strconv.FormatFloat(math.Round(float64(p)*100)/100, 'f', -1, 64), ".", point, 1)
}

// AssignmentOpenedParams tell a student that an assignment they were given is
// open. The outbox holds AssignmentID; FullName, Title and ClosesAt, the
// student's own close, are read when it is sent.
type AssignmentOpenedParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
}

// AssignmentDueSoonParams remind a student, LeadDay or LeadHour before their
// close, of an assignment they have not handed in. The outbox holds
// AssignmentID and Lead; FullName, Title, ClosesAt and HoursLeft, the time
// left to the nearest hour, are read when it is sent: the email tells
// HoursLeft, since the daily limit can hold it past its lead.
type AssignmentDueSoonParams struct {
	AssignmentID string    `json:"assignmentId"`
	Lead         string    `json:"lead"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
	HoursLeft    int       `json:"hoursLeft,omitempty"`
}

// AssignmentClosingParams warn a teacher that an assignment closes within the
// hour with students still to hand in. The outbox holds AssignmentID;
// FullName, Title, ClosesAt and NotSubmitted are read when it is sent.
type AssignmentClosingParams struct {
	AssignmentID string    `json:"assignmentId"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	ClosesAt     time.Time `json:"closesAt,omitzero"`
	NotSubmitted int       `json:"notSubmitted,omitempty"`
}

func (p AssignmentOpenedParams) readBy(time.Time) time.Time { return p.ClosesAt }

func (p AssignmentDueSoonParams) readBy(time.Time) time.Time { return p.ClosesAt }

func (p AssignmentExtendedParams) readBy(time.Time) time.Time { return p.ClosesAt }

func (p AssignmentReopenedParams) readBy(time.Time) time.Time { return p.ClosesAt }

func (p AttemptExtendedParams) readBy(time.Time) time.Time { return p.Deadline }

func (p AttemptResetParams) readBy(time.Time) time.Time { return p.ClosesAt }

func (p AssignmentRescheduledParams) readBy(time.Time) time.Time {
	if p.OpensAt.IsZero() {
		return p.ClosesAt
	}
	return p.OpensAt
}

// readBy is the earliest time still to come that a change names, the one a
// session had among them: a student who reads of it later has gone to a class
// that is not there, or missed one.
func (p SessionChangedParams) readBy(now time.Time) time.Time {
	var first time.Time
	for _, change := range p.Changes {
		for _, at := range []time.Time{change.StartsAt, change.PreviousStartsAt} {
			if at.After(now) && (first.IsZero() || at.Before(first)) {
				first = at
			}
		}
	}
	return first
}

// ResultReadyParams tell a student that their result can be seen. The outbox
// holds AttemptID; FullName and Title are read when it is sent. It names no
// score: the result page shows it under the review policy in force.
type ResultReadyParams struct {
	AttemptID string `json:"attemptId"`
	FullName  string `json:"fullName,omitempty"`
	Title     string `json:"title,omitempty"`
}

// ContentSharedParams tell a teacher that a colleague shared a test or a
// question set with them. The outbox holds Kind and ResourceID; FullName,
// SharerName, Name, Access and the sharer's optional Message are read from
// the grant when it is sent.
type ContentSharedParams struct {
	Kind       string  `json:"kind"`
	ResourceID string  `json:"resourceId"`
	FullName   string  `json:"fullName,omitempty"`
	SharerName string  `json:"sharerName,omitempty"`
	Name       string  `json:"name,omitempty"`
	Access     string  `json:"access,omitempty"`
	Message    *string `json:"message,omitempty"`
}

// ClassTeacherChangedParams tell a teacher that an Admin gave a class to
// another teacher: the new teacher, or with Previous the one who taught it
// before. The outbox holds ClassID and Previous; FullName, ClassName and, for
// the previous teacher, TeacherName, who teaches it now, are read when it is
// sent.
type ClassTeacherChangedParams struct {
	ClassID     string `json:"classId"`
	Previous    bool   `json:"previous,omitempty"`
	FullName    string `json:"fullName,omitempty"`
	ClassName   string `json:"className,omitempty"`
	TeacherName string `json:"teacherName,omitempty"`
}

// SessionNotice is what an email says of the changes to one class's sessions
// (T-V11.4): the class, who made them, how many there are and the first of them,
// by when each session meets, and Day, the date of the first in the recipient's
// own zone as 00:00 UTC, whose week the link opens. The times are written in the
// centre's zone, as in every email: a weekly session keeps its time there. All
// of it is read when the email is sent, so that it tells how the sessions then
// stand.
type SessionNotice struct {
	FullName    string        `json:"fullName,omitempty"`
	ClassName   string        `json:"className,omitempty"`
	TeacherName string        `json:"teacherName,omitempty"`
	Count       int           `json:"count,omitempty"`
	Changes     []SessionLine `json:"changes,omitempty"`
	Day         time.Time     `json:"day,omitzero"`
}

// More is how many changes the email leaves out.
func (n SessionNotice) More() int { return n.Count - len(n.Changes) }

// Others counts the changes past the first one, which is all a digest says.
func (n SessionNotice) Others() int { return n.Count - 1 }

// SessionLine is one change, in the words of the contract's SessionChange.
type SessionLine struct {
	Change           string     `json:"change"`
	StartsAt         time.Time  `json:"startsAt"`
	DurationMinutes  int        `json:"durationMinutes"`
	Room             *string    `json:"room,omitempty"`
	PreviousStartsAt time.Time  `json:"previousStartsAt,omitzero"`
	PreviousRoom     *string    `json:"previousRoom,omitempty"`
	Fields           []string   `json:"fields,omitempty"`
	LastDate         *time.Time `json:"lastDate,omitempty"`
	Note             *string    `json:"note,omitempty"`
}

// In is l with its times in zone, for a template that names their weekday.
func (l SessionLine) In(zone *time.Location) SessionLine {
	l.StartsAt, l.PreviousStartsAt = l.StartsAt.In(zone), l.PreviousStartsAt.In(zone)
	return l
}

// Altered reports whether an edit altered field, as the contract names it.
func (l SessionLine) Altered(field string) bool { return slices.Contains(l.Fields, field) }

// SessionChangedParams tell a student that a teacher cancelled, moved, added or
// restored sessions of their class. The outbox holds NoticeID.
type SessionChangedParams struct {
	NoticeID string `json:"noticeId"`
	SessionNotice
}

// SessionChangedByColleagueParams tell a class's teacher that somebody else
// changed its sessions. The outbox holds NoticeID.
type SessionChangedByColleagueParams struct {
	NoticeID string `json:"noticeId"`
	SessionNotice
}

// SubmissionsDigestParams tell a teacher how many papers were handed in on an
// assignment during one fifteen-minute bucket, sent at its end. The outbox
// holds AssignmentID, From, the bucket's start, and AttemptIDs, the papers
// announced during it, which are the ones it counts: a paper whose time ran
// out is announced when it is closed, later than its submitted_at.
// FullName, Title, Count and ToGrade are read when it is sent.
type SubmissionsDigestParams struct {
	AssignmentID string    `json:"assignmentId"`
	From         time.Time `json:"from"`
	AttemptIDs   []string  `json:"attemptIds,omitempty"`
	FullName     string    `json:"fullName,omitempty"`
	Title        string    `json:"title,omitempty"`
	Count        int       `json:"count,omitempty"`
	ToGrade      int       `json:"toGrade,omitempty"`
}

// MessageReceivedParams tell a reader that a thread holds messages they have
// not read. It never carries a message's body or a file's name: it names the
// sender and the class and links to the thread (D17). The outbox holds
// ConversationID and the thread's route: StudentID for a staff reader's
// direct thread, ColleagueID for a staff reader's colleague thread (F2),
// TeacherID for a student's, ClassID for an announcement. FullName,
// SenderName, ClassName and Count are read when it is sent; a colleague
// thread has no class.
type MessageReceivedParams struct {
	ConversationID string `json:"conversationId"`
	StudentID      string `json:"studentId,omitempty"`
	ColleagueID    string `json:"colleagueId,omitempty"`
	TeacherID      string `json:"teacherId,omitempty"`
	ClassID        string `json:"classId,omitempty"`
	FullName       string `json:"fullName,omitempty"`
	SenderName     string `json:"senderName,omitempty"`
	ClassName      string `json:"className,omitempty"`
	Count          int    `json:"count,omitempty"`
}

// WeeklySummaryParams are a teacher's Monday summary of the week that began
// on WeekOf, the Monday's date in the teacher's own zone as 00:00 UTC of
// that day, so that a teacher in another zone than the centre's reads their
// own Monday: papers handed in, answers waiting for a mark and flagged
// attempts on the classes ClassNames names (at most five), and the week's
// attendance on each class that had a session marked (T-R8.9), none on a
// summary written before it. T-R7.14's scheduler writes the figures; FullName
// is read when it is sent.
type WeeklySummaryParams struct {
	WeekOf     time.Time          `json:"weekOf"`
	Count      int                `json:"count"`
	ToGrade    int                `json:"toGrade"`
	Flagged    int                `json:"flagged"`
	ClassNames []string           `json:"classNames"`
	Attendance []WeeklyAttendance `json:"attendance,omitempty"`
	FullName   string             `json:"fullName,omitempty"`
}

// WeeklyAttendance is one class's line in a weekly summary: Rate, a whole
// percent, across its Sessions marked sessions of the week.
type WeeklyAttendance struct {
	ClassName string `json:"className"`
	Rate      int    `json:"rate"`
	Sessions  int    `json:"sessions"`
}

// Credits is a number of AI credits, which an email writes with its
// thousands grouped, as the app does.
type Credits int64

// Grouped writes c with sep between each group of three digits: "." in
// Vietnamese, "," in English.
func (c Credits) Grouped(sep string) string {
	digits := strconv.FormatInt(int64(c), 10)
	sign := ""
	if c < 0 {
		sign, digits = "-", digits[1:]
	}
	out := digits[:len(digits)%3]
	for i := len(digits) % 3; i < len(digits); i += 3 {
		if out != "" {
			out += sep
		}
		out += digits[i : i+3]
	}
	return sign + out
}

// AIAllowanceWarningParams tell a teacher that they have used the share of
// their month's AI allowance the centre warns at, once a month. The outbox
// holds Month, the month's first day as 00:00 UTC; FullName, Used and
// Allowance are read when it is sent.
type AIAllowanceWarningParams struct {
	Month     time.Time `json:"month"`
	FullName  string    `json:"fullName,omitempty"`
	Used      Credits   `json:"used,omitempty"`
	Allowance Credits   `json:"allowance,omitempty"`
}

// AICreditRequestParams tell a holder of ai.credits.manage that a teacher
// asked for more AI credits. The outbox holds RequestID; FullName,
// TeacherName and Credits are read when it is sent. It does not carry the
// teacher's reason, which the Admin page shows.
type AICreditRequestParams struct {
	RequestID   string  `json:"requestId"`
	FullName    string  `json:"fullName,omitempty"`
	TeacherName string  `json:"teacherName,omitempty"`
	Credits     Credits `json:"credits,omitempty"`
}

// AICreditRequestDecidedParams tell a teacher how their request for more AI
// credits was decided, as CreditsApproved or CreditsDeclined. The outbox
// holds RequestID; FullName, Credits, Decision and Month, the month whose
// allowance an approval raised (its first day as 00:00 UTC), are read when it
// is sent.
type AICreditRequestDecidedParams struct {
	RequestID string    `json:"requestId"`
	FullName  string    `json:"fullName,omitempty"`
	Credits   Credits   `json:"credits,omitempty"`
	Decision  string    `json:"decision,omitempty"`
	Month     time.Time `json:"month,omitzero"`
}

// DigestBucket is how long the papers one SubmissionsDigestParams counts
// were announced over: the notifications module's fifteen-minute bucket.
const DigestBucket = 15 * time.Minute

// Until is the end of the digest's bucket, when it is sent.
func (p SubmissionsDigestParams) Until() time.Time { return p.From.Add(DigestBucket) }

func (AttemptFlaggedParams) Template() Template { return AttemptFlagged }

func (AssignmentExtendedParams) Template() Template { return AssignmentExtended }

func (AssignmentOpenedParams) Template() Template { return AssignmentOpened }

func (AssignmentRescheduledParams) Template() Template { return AssignmentRescheduled }

func (AssignmentReopenedParams) Template() Template { return AssignmentReopened }

func (AssignmentDeletedParams) Template() Template { return AssignmentDeleted }

func (AssignmentMissedParams) Template() Template { return AssignmentMissed }

func (AttemptExtendedParams) Template() Template { return AttemptExtended }

func (AttemptResetParams) Template() Template { return AttemptReset }

func (AttemptVoidedParams) Template() Template { return AttemptVoided }

func (ResultChangedParams) Template() Template { return ResultChanged }

func (AssignmentDueSoonParams) Template() Template { return AssignmentDueSoon }

func (AssignmentClosingParams) Template() Template { return AssignmentClosing }

func (ResultReadyParams) Template() Template { return ResultReady }

func (ContentSharedParams) Template() Template { return ContentShared }

func (ClassTeacherChangedParams) Template() Template { return ClassTeacherChanged }

func (SessionChangedParams) Template() Template { return SessionChanged }

func (SessionChangedByColleagueParams) Template() Template { return SessionChangedByColleague }

func (SubmissionsDigestParams) Template() Template { return SubmissionsDigest }

func (MessageReceivedParams) Template() Template { return MessageReceived }

func (WeeklySummaryParams) Template() Template { return WeeklySummary }

func (AIAllowanceWarningParams) Template() Template { return AIAllowanceWarning }

func (AICreditRequestParams) Template() Template { return AICreditRequest }

func (AICreditRequestDecidedParams) Template() Template { return AICreditRequestDecided }

// The paths of the app's pages the notification emails link to: the teacher
// workspace on the staff host and the student's pages on the student host.
// The AI emails open Settings › AI assistant and Admin › AI credits, both on
// the staff host.
const (
	staffSettingsPath   = "/teacher/settings/notifications"
	studentSettingsPath = "/settings/notifications"
	aiSettingsPath      = "/teacher/settings/ai"
	aiCreditsPath       = "/admin/ai"
)

func idPath(prefix string, id func(Params) string) func(string, Params, string) string {
	return func(appURL string, p Params, _ string) string {
		return appURL + prefix + url.PathEscape(id(p))
	}
}

func resultLink(id func(Params) string) func(string, Params, string) string {
	return func(appURL string, p Params, _ string) string {
		return appURL + "/attempts/" + url.PathEscape(id(p)) + "/result"
	}
}

func messageLink(appURL string, p Params, _ string) string {
	m := p.(MessageReceivedParams)
	switch {
	case m.StudentID != "":
		return appURL + "/teacher/messages/student/" + url.PathEscape(m.StudentID)
	case m.ColleagueID != "":
		return appURL + "/teacher/messages/colleagues/" + url.PathEscape(m.ColleagueID)
	case m.TeacherID != "":
		return appURL + "/messages/teacher/" + url.PathEscape(m.TeacherID)
	default:
		return appURL + "/messages/class/" + url.PathEscape(m.ClassID)
	}
}

func teacherChangedLink(appURL string, p Params, _ string) string {
	c := p.(ClassTeacherChangedParams)
	if c.Previous {
		return appURL + "/teacher/classes"
	}
	return appURL + "/teacher/classes/" + url.PathEscape(c.ClassID)
}

func weekLink(appURL string, p Params, _ string) string {
	return appURL + "/week?start=" + p.(SessionChangedParams).Day.Format(time.DateOnly)
}

func calendarLink(appURL string, p Params, _ string) string {
	year, week := p.(SessionChangedByColleagueParams).Day.ISOWeek()
	return appURL + fmt.Sprintf("/teacher/calendar?week=%04d-W%02d", year, week)
}

func fixedLink(path string) func(string, Params, string) string {
	return func(appURL string, _ Params, _ string) string { return appURL + path }
}

var noticeDefinitions = map[Template]definition{
	AttemptFlagged: {staff: true, prepared: true, event: "attempt.flagged", decode: decoder[AttemptFlaggedParams](),
		link: idPath("/teacher/attempts/", func(p Params) string { return p.(AttemptFlaggedParams).AttemptID })},
	AssignmentExtended: {prepared: true, event: "assignment.extended", decode: decoder[AssignmentExtendedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentExtendedParams).AssignmentID })},
	AssignmentOpened: {prepared: true, event: "assignment.opened", decode: decoder[AssignmentOpenedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentOpenedParams).AssignmentID })},
	AssignmentDueSoon: {prepared: true, event: "assignment.due_soon", decode: decoder[AssignmentDueSoonParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentDueSoonParams).AssignmentID })},
	AssignmentClosing: {staff: true, prepared: true, event: "assignment.closing", decode: decoder[AssignmentClosingParams](),
		link: idPath("/teacher/assignments/", func(p Params) string { return p.(AssignmentClosingParams).AssignmentID })},
	AssignmentRescheduled: {prepared: true, event: "assignment.rescheduled", decode: decoder[AssignmentRescheduledParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentRescheduledParams).AssignmentID })},
	AssignmentReopened: {prepared: true, event: "assignment.reopened", decode: decoder[AssignmentReopenedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentReopenedParams).AssignmentID })},
	AssignmentDeleted: {prepared: true, event: "assignment.deleted", decode: decoder[AssignmentDeletedParams](), link: fixedLink("/")},
	AssignmentMissed: {prepared: true, event: "assignment.missed", decode: decoder[AssignmentMissedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AssignmentMissedParams).AssignmentID })},
	AttemptExtended: {prepared: true, event: "attempt.extended", decode: decoder[AttemptExtendedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AttemptExtendedParams).AssignmentID })},
	AttemptReset: {prepared: true, event: "attempt.reset", decode: decoder[AttemptResetParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AttemptResetParams).AssignmentID })},
	AttemptVoided: {prepared: true, event: "attempt.voided", decode: decoder[AttemptVoidedParams](),
		link: idPath("/assignments/", func(p Params) string { return p.(AttemptVoidedParams).AssignmentID })},
	ResultChanged: {prepared: true, event: "result.changed", decode: decoder[ResultChangedParams](),
		link: resultLink(func(p Params) string { return p.(ResultChangedParams).AttemptID })},
	StudentDigest: {prepared: true, decode: decoder[StudentDigestParams](), link: fixedLink("/")},
	ResultReady: {prepared: true, event: "result.ready", decode: decoder[ResultReadyParams](),
		link: resultLink(func(p Params) string { return p.(ResultReadyParams).AttemptID })},
	ContentShared: {staff: true, prepared: true, event: "content.shared", decode: decoder[ContentSharedParams](),
		link: fixedLink("/teacher/shared-with-me")},
	ClassTeacherChanged: {staff: true, prepared: true, event: "class.teacher_changed", decode: decoder[ClassTeacherChangedParams](),
		link: teacherChangedLink},
	SessionChanged: {prepared: true, event: "session.changed", decode: decoder[SessionChangedParams](), link: weekLink},
	SessionChangedByColleague: {staff: true, prepared: true, event: "session.changed_by_colleague", decode: decoder[SessionChangedByColleagueParams](),
		link: calendarLink},
	SubmissionsDigest: {staff: true, prepared: true, event: "attempt.submitted", decode: decoder[SubmissionsDigestParams](),
		link: idPath("/teacher/assignments/", func(p Params) string { return p.(SubmissionsDigestParams).AssignmentID })},
	MessageReceived: {prepared: true, event: "message.received", decode: decoder[MessageReceivedParams](), link: messageLink},
	WeeklySummary: {staff: true, prepared: true, event: "summary.weekly", decode: decoder[WeeklySummaryParams](),
		link: fixedLink("/teacher")},
	AIAllowanceWarning: {staff: true, prepared: true, event: "ai.allowance_warning", decode: decoder[AIAllowanceWarningParams](),
		link: fixedLink(aiSettingsPath)},
	AICreditRequest: {staff: true, prepared: true, event: "ai.credit_request", decode: decoder[AICreditRequestParams](),
		link: fixedLink(aiCreditsPath)},
	AICreditRequestDecided: {staff: true, prepared: true, event: "ai.credit_request.decided", decode: decoder[AICreditRequestDecidedParams](),
		link: fixedLink(aiSettingsPath)},
}

// noticeTemplates lists the notification emails in the order Templates
// answers them.
var noticeTemplates = []Template{
	AttemptFlagged, AssignmentExtended, AssignmentOpened, AssignmentDueSoon, AssignmentClosing, ResultReady,
	ContentShared, ClassTeacherChanged, SessionChanged, SessionChangedByColleague, SubmissionsDigest, MessageReceived, WeeklySummary,
	AIAllowanceWarning, AICreditRequest, AICreditRequestDecided,
	AssignmentRescheduled, AssignmentReopened, AssignmentDeleted, AssignmentMissed, AttemptExtended, AttemptReset, AttemptVoided, ResultChanged,
	StudentDigest,
}

// Prepared reports whether t's outbox rows hold ids alone, so that a
// dispatcher sends one only through t's Preparer: a dispatcher without one
// leaves the row pending for one that has it.
func Prepared(t Template) bool { return definitions[t].prepared }

// Event is the name NOTIFY_EMAIL_EVENTS turns t's email off by, and empty for
// a template no such name governs: R5's account and export mail, and a
// student's digest, whose lines each have their own.
func Event(t Template) string { return definitions[t].event }

// NotifyEvents lists the names NOTIFY_EMAIL_EVENTS takes, one per
// notification email but the student's digest, in Templates' order.
func NotifyEvents() []string {
	out := make([]string, 0, len(noticeTemplates))
	for _, t := range noticeTemplates {
		if event := definitions[t].event; event != "" {
			out = append(out, event)
		}
	}
	return out
}
