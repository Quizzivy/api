package domain

import (
	"strconv"
	"strings"
	"time"
)

// EmailTemplate names a notification email as R5's outbox stores it (its
// template column). Each is one of platform/email's templates of the same
// name; a test holds the two lists to each other.
type EmailTemplate string

// The notification emails (T-R7.13).
const (
	EmailAttemptFlagged      EmailTemplate = "attempt_flagged"
	EmailAssignmentExtended  EmailTemplate = "assignment_extended"
	EmailAssignmentOpened    EmailTemplate = "assignment_opened"
	EmailAssignmentDueSoon   EmailTemplate = "assignment_due_soon"
	EmailAssignmentClosing   EmailTemplate = "assignment_closing"
	EmailResultReady         EmailTemplate = "result_ready"
	EmailContentShared       EmailTemplate = "content_shared"
	EmailClassTeacherChanged EmailTemplate = "class_teacher_changed"
	EmailSessionChanged      EmailTemplate = "session_changed"
	EmailSessionByColleague  EmailTemplate = "session_changed_by_colleague"
	EmailSubmissionsDigest   EmailTemplate = "submissions_digest"
	EmailMessageReceived     EmailTemplate = "message_received"
	EmailWeeklySummary       EmailTemplate = "weekly_summary"
)

// What a teacher does to one student's work, and a test they did not hand in
// (T-V11.14).
const (
	EmailAssignmentRescheduled EmailTemplate = "assignment_rescheduled"
	EmailAssignmentReopened    EmailTemplate = "assignment_reopened"
	EmailAssignmentDeleted     EmailTemplate = "assignment_deleted"
	EmailAssignmentMissed      EmailTemplate = "assignment_missed"
	EmailAttemptExtended       EmailTemplate = "attempt_extended"
	EmailAttemptReset          EmailTemplate = "attempt_reset"
	EmailAttemptVoided         EmailTemplate = "attempt_voided"
	EmailResultChanged         EmailTemplate = "result_changed"
)

// The AI assistant's notification emails (T-R7.23). No switch governs them.
const (
	EmailAIAllowanceWarning     EmailTemplate = "ai_allowance_warning"
	EmailAICreditRequest        EmailTemplate = "ai_credit_request"
	EmailAICreditRequestDecided EmailTemplate = "ai_credit_request_decided"
)

var killSwitch = map[EmailTemplate]string{
	EmailAttemptFlagged: "attempt.flagged", EmailAssignmentExtended: "assignment.extended",
	EmailAssignmentOpened: "assignment.opened", EmailAssignmentDueSoon: "assignment.due_soon", EmailAssignmentClosing: "assignment.closing",
	EmailResultReady: "result.ready", EmailContentShared: "content.shared",
	EmailClassTeacherChanged: "class.teacher_changed", EmailSubmissionsDigest: "attempt.submitted",
	EmailSessionChanged: "session.changed", EmailSessionByColleague: "session.changed_by_colleague",
	EmailMessageReceived: "message.received", EmailWeeklySummary: "summary.weekly",
	EmailAIAllowanceWarning: "ai.allowance_warning", EmailAICreditRequest: "ai.credit_request",
	EmailAICreditRequestDecided: "ai.credit_request.decided",
	EmailAssignmentRescheduled:  "assignment.rescheduled", EmailAssignmentReopened: "assignment.reopened",
	EmailAssignmentDeleted: "assignment.deleted", EmailAssignmentMissed: "assignment.missed",
	EmailAttemptExtended: "attempt.extended", EmailAttemptReset: "attempt.reset", EmailAttemptVoided: "attempt.voided",
	EmailResultChanged: "result.changed",
}

// Event is the NOTIFY_EMAIL_EVENTS name that turns t off for everyone.
func (t EmailTemplate) Event() string { return killSwitch[t] }

const (
	// MessageEmailDelay is how long a message's email waits, so that a reader
	// who opens the thread in the meantime gets none.
	MessageEmailDelay = 10 * time.Minute
	// MessageEmailSpacing is the least time between two emails about one
	// thread to one reader.
	MessageEmailSpacing = 30 * time.Minute
	// SessionsEmailDelay is how long the email about a class's sessions waits,
	// so that it tells every change made in the ten minutes after the first
	// (the timetable's NoticeWindow).
	SessionsEmailDelay = 10 * time.Minute
)

// EmailIDs are what a notification email's outbox row holds: ids, and the
// five facts that are not names (the bucket's start, whether a teacher is the
// one a class left, a reminder's lead, an allowance warning's month, the
// minutes an attempt was given). Everything the email says is read when
// it is sent. A digest's AttemptID is the paper its notice announced; the
// store adds each later paper of the bucket to the row.
type EmailIDs struct {
	AttemptID      string
	AssignmentID   string
	ConversationID string
	StudentID      string
	ColleagueID    string
	TeacherID      string
	ClassID        string
	ContentKind    string
	ResourceID     string
	RequestID      string
	NoticeID       string
	From           time.Time
	Month          time.Time
	Previous       bool
	Lead           Lead
	Minutes        int
}

// Email is one notification email to enqueue for UserID: its template and
// ids, the switch whose email column governs it (nil for an email no switch
// governs: the AI assistant's), its dedupe key,
// and when it falls due (zero is now). Thread is a message email's conversation: it is sent at
// most once per MessageEmailSpacing per thread and reader, so the store adds
// to DedupeKey the last such email it closed and holds DeliverAfter until
// MessageEmailSpacing after the last one sent. Again marks an email about a
// thing that can happen to its reader more than once: while one under DedupeKey
// waits the store writes none beside it, since that one says how things stand
// when it is sent, and otherwise adds to DedupeKey the last one it closed.
// Summary is a weekly summary's figures, which the scheduler computes once and
// the row holds (T-R7.14).
type Email struct {
	UserID       string
	Template     EmailTemplate
	IDs          EmailIDs
	Switch       *Event
	DedupeKey    string
	DeliverAfter time.Time
	Thread       string
	Again        bool
	Summary      *WeeklyFigures
}

// PlanEmail is the email n calls for when Notify writes it at now, and false
// for a notice that sends none: the flag on a paper, a moved close, a result
// shown when it is graded, a share, a change of teacher, the AI assistant's
// warning, request and decision (T-R7.23), a class's sessions, due
// SessionsEmailDelay later and written once per notice, what a teacher did to
// one student's work (workEmail), the papers of a
// fifteen-minute bucket, due at its end, and a message, due
// MessageEmailDelay later. A paper falls in the bucket its in-app item does
// (the notice's SubmittedKey, the moment it was announced), not the one its
// submitted_at names: a paper whose time ran out is closed, and announced,
// when someone next touches it, with submitted_at its deadline. The digest
// counts the papers its bucket's notices named (EmailIDs.AttemptID), so the
// bell and the email agree. The items of a moment that came never go through
// Notify and send nothing here: the scheduler writes their emails.
func PlanEmail(n Notice, now time.Time) (Email, bool) {
	e := Email{UserID: n.UserID}
	if event, ok := n.Kind.Event(); ok {
		e.Switch = &event
	}
	var t Target
	if n.Target != nil {
		t = *n.Target
	}
	switch n.Kind {
	case AttemptFlagged:
		key := "flagged:" + t.AttemptID + ":" + n.UserID
		if bucket, again := FlaggedAgainBucket(n.DedupeKey); again {
			key += ":" + bucket
		}
		return e.of(EmailAttemptFlagged, EmailIDs{AttemptID: t.AttemptID}, t.AttemptID, key)
	case AssignmentExtended:
		extended, _ := n.Params.(Extended)
		return e.of(EmailAssignmentExtended, EmailIDs{AssignmentID: t.AssignmentID}, t.AssignmentID,
			"extended:"+t.AssignmentID+":"+n.UserID+":"+unix(extended.ClosesAt))
	case ResultReady:
		return e.of(EmailResultReady, EmailIDs{AttemptID: t.AttemptID}, t.AttemptID, "ready:"+t.AttemptID)
	case AttemptSubmitted:
		from, ok := SubmittedFrom(n.DedupeKey)
		if !ok {
			from = SubmittedBucketOf(now)
		}
		if n.AttemptID == "" {
			return Email{}, false
		}
		e.DeliverAfter = from.Add(SubmittedBucket)
		return e.of(EmailSubmissionsDigest, EmailIDs{AssignmentID: t.AssignmentID, AttemptID: n.AttemptID, From: from}, t.AssignmentID,
			"submitted:"+t.AssignmentID+":"+n.UserID+":"+unix(from))
	case SessionChanged, SessionChangedByColleague:
		return sessionsEmail(e, n, now)
	case MessageReceived, MessageFromTeacher:
		id, _ := ConversationOf(n.DedupeKey)
		e.DeliverAfter, e.Thread = now.Add(MessageEmailDelay), id
		return e.of(EmailMessageReceived, EmailIDs{ConversationID: id, StudentID: t.StudentID, ColleagueID: t.ColleagueID, TeacherID: t.TeacherID, ClassID: t.ClassID},
			id, "message:"+id+":"+n.UserID)
	}
	return switchlessEmail(e, n, now)
}

// sessionsEmail is the email of a notice about a class's sessions. The switch
// of a student's stops the email and leaves the item (Kind.Event).
func sessionsEmail(e Email, n Notice, now time.Time) (Email, bool) {
	id, _ := SessionsOf(n.DedupeKey)
	e.DeliverAfter = now.Add(SessionsEmailDelay)
	template := EmailSessionByColleague
	if n.Kind == SessionChanged {
		event := EventSessionChanged
		e.Switch, template = &event, EmailSessionChanged
	}
	return e.of(template, EmailIDs{NoticeID: id}, id, "sessions:"+id+":"+n.UserID)
}

func switchlessEmail(e Email, n Notice, now time.Time) (Email, bool) {
	minute := strconv.FormatInt(now.Unix()/60, 10)
	switch n.Kind {
	case ContentShared:
		kind, id, _ := SharedOf(n.DedupeKey)
		return e.of(EmailContentShared, EmailIDs{ContentKind: kind, ResourceID: id}, id,
			"shared:"+kind+":"+id+":"+n.UserID+":"+minute)
	case ClassTeacherChanged:
		id, _ := TeacherChangedOf(n.DedupeKey)
		changed, _ := n.Params.(TeacherChanged)
		return e.of(EmailClassTeacherChanged, EmailIDs{ClassID: id, Previous: changed.TeacherName != nil}, id,
			"teacher_changed:"+id+":"+n.UserID+":"+minute)
	}
	if about, ok := workEmail(e, n, now); ok {
		return about, true
	}
	return aiEmail(e, n)
}

// workEmail is the email of what a teacher did to one student's work
// (T-V11.14). A moved window and a changed mark wait ChangeWindow, so that one
// email tells every change of those minutes; the others go at once.
func workEmail(e Email, n Notice, now time.Time) (Email, bool) {
	var t Target
	if n.Target != nil {
		t = *n.Target
	}
	after := func(kind, id string) string { return kind + ":" + id + ":" + n.UserID }
	switch n.Kind {
	case AssignmentRescheduled:
		e.Again, e.DeliverAfter = true, now.Add(ChangeWindow)
		return e.of(EmailAssignmentRescheduled, EmailIDs{AssignmentID: t.AssignmentID}, t.AssignmentID, after("rescheduled", t.AssignmentID))
	case AssignmentReopened:
		e.Again = true
		return e.of(EmailAssignmentReopened, EmailIDs{AssignmentID: t.AssignmentID}, t.AssignmentID, after("reopened", t.AssignmentID))
	case AssignmentDeleted:
		id, _ := strings.CutPrefix(n.DedupeKey, DeletedKey(""))
		return e.of(EmailAssignmentDeleted, EmailIDs{AssignmentID: id}, id, after("deleted", id))
	case AttemptExtended:
		given, _ := n.Params.(MoreTime)
		e.Again = true
		return e.of(EmailAttemptExtended, EmailIDs{AttemptID: n.AttemptID, Minutes: given.Minutes}, n.AttemptID, after("more_time", n.AttemptID))
	case AttemptReset:
		return e.of(EmailAttemptReset, EmailIDs{AttemptID: n.AttemptID}, n.AttemptID, after("reset", n.AttemptID))
	case AttemptVoided:
		return e.of(EmailAttemptVoided, EmailIDs{AttemptID: n.AttemptID}, n.AttemptID, after("voided", n.AttemptID))
	case ResultChanged:
		e.Again, e.DeliverAfter = true, now.Add(ChangeWindow)
		return e.of(EmailResultChanged, EmailIDs{AttemptID: t.AttemptID}, t.AttemptID, after("mark_changed", t.AttemptID))
	}
	return Email{}, false
}

// aiEmail is the email of the AI assistant's three notices, which no switch
// governs (T-R7.23): the allowance warning, once a month per teacher as its
// item is; a request, to each holder of ai.credits.manage its item goes to;
// a decision, to the teacher who asked.
func aiEmail(e Email, n Notice) (Email, bool) {
	switch n.Kind {
	case AIAllowanceWarning:
		month, ok := AllowanceWarningOf(n.DedupeKey)
		if !ok {
			return Email{}, false
		}
		day := month.Format(time.DateOnly)
		return e.of(EmailAIAllowanceWarning, EmailIDs{Month: month}, day, "ai_warning:"+n.UserID+":"+day)
	case AICreditRequest:
		if id, ok := CreditRequestOf(n.DedupeKey); ok {
			return e.of(EmailAICreditRequest, EmailIDs{RequestID: id}, id, "ai_request:"+id+":"+n.UserID)
		}
	case AICreditRequestDecided:
		if id, ok := CreditDecisionOf(n.DedupeKey); ok {
			return e.of(EmailAICreditRequestDecided, EmailIDs{RequestID: id}, id, "ai_decision:"+id+":"+n.UserID)
		}
	}
	return Email{}, false
}

// of completes e as template's email about the thing whose id is about,
// keyed by key, and refuses one about nothing.
func (e Email) of(template EmailTemplate, ids EmailIDs, about, key string) (Email, bool) {
	if about == "" {
		return Email{}, false
	}
	e.Template, e.IDs, e.DedupeKey = template, ids, "email:"+key
	return e, true
}

func unix(at time.Time) string { return strconv.FormatInt(at.Unix(), 10) }
