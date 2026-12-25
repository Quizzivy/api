package domain

import (
	"encoding/json"
	"time"
	"unicode/utf8"
)

const (
	maxTitle      = 300
	maxName       = 200
	maxClassNames = 5
	maxMessage    = 500
	maxExcerpt    = 80
	maxMinutes    = 600
	maxScore      = 999999.99
)

// Params is what one kind's sentence is built from: plain values under the
// contract's NotificationParams names, never markup, a band or an answer, and
// never a score but in MarkChanged. Only this package's types implement it, one for each Kind, so a
// producer cannot store a field the contract does not have.
type Params interface {
	Kind() Kind
	fields() fields
}

type fields struct {
	Title        *string    `json:"title,omitempty"`
	Count        *int       `json:"count,omitempty"`
	ToGrade      *int       `json:"toGrade,omitempty"`
	FocusLost    *int       `json:"focusLost,omitempty"`
	NotSubmitted *int       `json:"notSubmitted,omitempty"`
	StudentName  *string    `json:"studentName,omitempty"`
	ClassName    *string    `json:"className,omitempty"`
	ClassNames   *[]string  `json:"classNames,omitempty"`
	ClosesAt     *time.Time `json:"closesAt,omitempty"`
	Used         *int       `json:"used,omitempty"`
	Allowance    *int       `json:"allowance,omitempty"`
	Credits      *int       `json:"credits,omitempty"`
	TeacherName  *string    `json:"teacherName,omitempty"`
	Decision     *string    `json:"decision,omitempty"`
	SharerName   *string    `json:"sharerName,omitempty"`
	ContentKind  *string    `json:"contentKind,omitempty"`
	Name         *string    `json:"name,omitempty"`
	Access       *string    `json:"access,omitempty"`
	Message      *string    `json:"message,omitempty"`
	EditorName   *string    `json:"editorName,omitempty"`
	Version      *int       `json:"version,omitempty"`
	SenderName   *string    `json:"senderName,omitempty"`
	Excerpt      *string    `json:"excerpt,omitempty"`
	Flagged      *int       `json:"flagged,omitempty"`

	OpensAt       *time.Time      `json:"opensAt,omitempty"`
	Minutes       *int            `json:"minutes,omitempty"`
	PreviousScore *float64        `json:"previousScore,omitempty"`
	Score         *float64        `json:"score,omitempty"`
	MaxScore      *float64        `json:"maxScore,omitempty"`
	Changes       []SessionChange `json:"changes,omitempty"`
	UnitCount     *int            `json:"unitCount,omitempty"`
	UnitName      *string         `json:"unitName,omitempty"`
	// uncounted says that ClassNames are not Count's classes, as for the
	// weekly summary, whose Count is papers.
	uncounted bool
	// empty says that a list the kind is about has nothing in it.
	empty bool
}

// Encode returns p as the object the store keeps and the reader is sent. It
// answers ErrInvalidParams when a value is outside the bounds the contract
// gives its field: an empty or overlong title or name, a negative count, no
// class name or more than five, a count below the number of names, or a zero
// time.
func Encode(p Params) ([]byte, error) {
	f := p.fields()
	if !f.valid() {
		return nil, ErrInvalidParams
	}
	return json.Marshal(f)
}

func (f fields) valid() bool {
	return within(f.Title, maxTitle) && within(f.StudentName, maxName) && within(f.ClassName, maxName) &&
		within(f.TeacherName, maxName) && decided(f.Decision) &&
		counted(f.Count) && counted(f.ToGrade) && counted(f.FocusLost) && counted(f.NotSubmitted) &&
		counted(f.Used) && counted(f.Allowance) && counted(f.Credits) && counted(f.Flagged) &&
		named(f.ClassNames, f.classes()) && dated(f.ClosesAt) && dated(f.OpensAt) && f.sharing() && f.marked() && f.scheduled()
}

func (f fields) marked() bool {
	return scored(f.PreviousScore) && scored(f.Score) && scored(f.MaxScore) &&
		(f.Minutes == nil || *f.Minutes >= 1 && *f.Minutes <= maxMinutes)
}

func (f fields) scheduled() bool {
	if f.empty || len(f.Changes) > MaxSessionChanges || len(f.Changes) > 0 && (f.Count == nil || *f.Count < len(f.Changes)) {
		return false
	}
	for _, change := range f.Changes {
		if !change.valid() {
			return false
		}
	}
	return within(f.UnitName, maxName) && (f.UnitCount == nil || *f.UnitCount >= 1) && (f.UnitCount == nil) == (f.UnitName == nil)
}

func dated(at *time.Time) bool { return at == nil || !at.IsZero() }

func scored(points *float64) bool { return points == nil || *points >= 0 && *points <= maxScore }

func (f fields) classes() *int {
	if f.uncounted {
		return nil
	}
	return f.Count
}

func (f fields) sharing() bool {
	return within(f.SharerName, maxName) && within(f.Name, maxTitle) && within(f.Message, maxMessage) &&
		within(f.EditorName, maxName) && oneOf(f.ContentKind, ShareTest, ShareQuestionSet, ShareWordList, ShareCourse) &&
		oneOf(f.Access, ShareUse, ShareEdit) && (f.Version == nil || *f.Version >= 1) &&
		within(f.SenderName, maxName) && within(f.Excerpt, maxExcerpt)
}

func oneOf(value *string, allowed ...string) bool {
	if value == nil {
		return true
	}
	for _, a := range allowed {
		if *value == a {
			return true
		}
	}
	return false
}

func named(names *[]string, count *int) bool {
	if names == nil {
		return true
	}
	if len(*names) < 1 || len(*names) > maxClassNames || count != nil && *count < len(*names) {
		return false
	}
	for _, name := range *names {
		if !within(&name, maxName) {
			return false
		}
	}
	return true
}

func within(text *string, limit int) bool {
	if text == nil {
		return true
	}
	n := utf8.RuneCountInString(*text)
	return n >= 1 && n <= limit
}

func decided(decision *string) bool {
	return decision == nil || *decision == DecisionApproved || *decision == DecisionDeclined
}

func counted(n *int) bool {
	return n == nil || *n >= 0
}

func moment(at time.Time) *time.Time {
	utc := at.UTC()
	return &utc
}

// Submitted is AttemptSubmitted's params: the test's title, how many papers
// were handed in on the assignment, and how many of them wait for a mark.
type Submitted struct {
	Title   string
	Count   int
	ToGrade int
}

func (Submitted) Kind() Kind { return AttemptSubmitted }

func (p Submitted) fields() fields {
	return fields{Title: &p.Title, Count: &p.Count, ToGrade: &p.ToGrade}
}

// Flagged is AttemptFlagged's params: who was flagged, on which test, and
// how many times they left it.
type Flagged struct {
	StudentName string
	Title       string
	FocusLost   int
}

func (Flagged) Kind() Kind { return AttemptFlagged }

func (p Flagged) fields() fields {
	return fields{StudentName: &p.StudentName, Title: &p.Title, FocusLost: &p.FocusLost}
}

// LateAnswers is AttemptLateAnswers's params: whose answers arrived after the
// time ran out, on which test, and how many.
type LateAnswers struct {
	StudentName string
	Title       string
	Count       int
}

func (LateAnswers) Kind() Kind { return AttemptLateAnswers }

func (p LateAnswers) fields() fields {
	return fields{StudentName: &p.StudentName, Title: &p.Title, Count: &p.Count}
}

// Closing is AssignmentClosing's params: the test's title and how many
// students have not handed in.
type Closing struct {
	Title        string
	NotSubmitted int
}

func (Closing) Kind() Kind { return AssignmentClosing }

func (p Closing) fields() fields {
	return fields{Title: &p.Title, NotSubmitted: &p.NotSubmitted}
}

// Joined is ClassJoined's params: who joined which class.
type Joined struct {
	StudentName string
	ClassName   string
}

func (Joined) Kind() Kind { return ClassJoined }

func (p Joined) fields() fields {
	return fields{StudentName: &p.StudentName, ClassName: &p.ClassName}
}

// Opened is AssignmentOpened's params: the test's title and when the
// assignment closes.
type Opened struct {
	Title    string
	ClosesAt time.Time
}

func (Opened) Kind() Kind { return AssignmentOpened }

func (p Opened) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt)}
}

// DueSoon is AssignmentDueSoon's params: the test's title and when the
// assignment closes.
type DueSoon struct {
	Title    string
	ClosesAt time.Time
}

func (DueSoon) Kind() Kind { return AssignmentDueSoon }

func (p DueSoon) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt)}
}

// Extended is AssignmentExtended's params: the test's title, the time the
// assignment now closes for the student and who gave it.
type Extended struct {
	Title       string
	ClosesAt    time.Time
	TeacherName string
}

func (Extended) Kind() Kind { return AssignmentExtended }

func (p Extended) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt), TeacherName: &p.TeacherName}
}

// Rescheduled is AssignmentRescheduled's params: the test's title, the window
// the student now has and who moved it.
type Rescheduled struct {
	Title       string
	OpensAt     time.Time
	ClosesAt    time.Time
	TeacherName string
}

func (Rescheduled) Kind() Kind { return AssignmentRescheduled }

func (p Rescheduled) fields() fields {
	return fields{Title: &p.Title, OpensAt: moment(p.OpensAt), ClosesAt: moment(p.ClosesAt), TeacherName: &p.TeacherName}
}

// Reopened is AssignmentReopened's params: the test's title, the time it now
// closes for the student and who opened it again.
type Reopened struct {
	Title       string
	ClosesAt    time.Time
	TeacherName string
}

func (Reopened) Kind() Kind { return AssignmentReopened }

func (p Reopened) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt), TeacherName: &p.TeacherName}
}

// Deleted is AssignmentDeleted's params: the title of the test an assignment
// that had opened gave, and who deleted it.
type Deleted struct {
	Title       string
	TeacherName string
}

func (Deleted) Kind() Kind { return AssignmentDeleted }

func (p Deleted) fields() fields {
	return fields{Title: &p.Title, TeacherName: &p.TeacherName}
}

// Missed is AssignmentMissed's params: the test the student did not hand in,
// when it closed for them, and whose assignment it is.
type Missed struct {
	Title       string
	ClosesAt    time.Time
	TeacherName string
}

func (Missed) Kind() Kind { return AssignmentMissed }

func (p Missed) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt), TeacherName: &p.TeacherName}
}

// MoreTime is AttemptExtended's params: the test's title, the minutes given to
// the student's own attempt and who gave them.
type MoreTime struct {
	Title       string
	Minutes     int
	TeacherName string
}

func (MoreTime) Kind() Kind { return AttemptExtended }

func (p MoreTime) fields() fields {
	return fields{Title: &p.Title, Minutes: &p.Minutes, TeacherName: &p.TeacherName}
}

// Reset is AttemptReset's params: the test the student may take again, and who
// reset their attempt.
type Reset struct {
	Title       string
	TeacherName string
}

func (Reset) Kind() Kind { return AttemptReset }

func (p Reset) fields() fields {
	return fields{Title: &p.Title, TeacherName: &p.TeacherName}
}

// Voided is AttemptVoided's params: the test whose attempt no longer counts,
// and who voided it.
type Voided struct {
	Title       string
	TeacherName string
}

func (Voided) Kind() Kind { return AttemptVoided }

func (p Voided) fields() fields {
	return fields{Title: &p.Title, TeacherName: &p.TeacherName}
}

// MarkChanged is ResultChanged's params: the test's title, the mark the student
// had been shown and the one they have now, out of MaxScore, and who changed
// it. It is written only while the review policy shows them the score.
type MarkChanged struct {
	Title         string
	PreviousScore float64
	Score         float64
	MaxScore      float64
	TeacherName   string
}

func (MarkChanged) Kind() Kind { return ResultChanged }

func (p MarkChanged) fields() fields {
	return fields{Title: &p.Title, PreviousScore: &p.PreviousScore, Score: &p.Score, MaxScore: &p.MaxScore, TeacherName: &p.TeacherName}
}

// CourseGiven is CourseAssigned's params: the course's title, the class it was
// given to and who gave it.
type CourseGiven struct {
	Name        string
	ClassName   string
	TeacherName string
}

func (CourseGiven) Kind() Kind { return CourseAssigned }

func (p CourseGiven) fields() fields {
	return fields{Name: &p.Name, ClassName: &p.ClassName, TeacherName: &p.TeacherName}
}

// Enrolled is ClassEnrolled's params: the class a student was added to, and who
// added them.
type Enrolled struct {
	ClassName   string
	TeacherName string
}

func (Enrolled) Kind() Kind { return ClassEnrolled }

func (p Enrolled) fields() fields {
	return fields{ClassName: &p.ClassName, TeacherName: &p.TeacherName}
}

// Removed is ClassRemoved's params: the class a student was taken out of, and
// who did it.
type Removed struct {
	ClassName   string
	TeacherName string
}

func (Removed) Kind() Kind { return ClassRemoved }

func (p Removed) fields() fields {
	return fields{ClassName: &p.ClassName, TeacherName: &p.TeacherName}
}

// Ready is ResultReady's params: the test's title and nothing else. The
// reader's console shows the score from the result itself, under the review
// policy in force when it is read.
type Ready struct {
	Title string
}

func (Ready) Kind() Kind { return ResultReady }

func (p Ready) fields() fields {
	return fields{Title: &p.Title}
}

// The decisions a CreditRequestDecided notice reports.
const (
	DecisionApproved = "approved"
	DecisionDeclined = "declined"
)

// AllowanceWarning is AIAllowanceWarning's params: the credits a teacher has used this month and the allowance they were measured against.
type AllowanceWarning struct {
	Used      int
	Allowance int
}

func (AllowanceWarning) Kind() Kind { return AIAllowanceWarning }

func (p AllowanceWarning) fields() fields {
	return fields{Used: &p.Used, Allowance: &p.Allowance}
}

// CreditRequest is AICreditRequest's params: the teacher who asked and how many credits they asked for.
type CreditRequest struct {
	TeacherName string
	Credits     int
}

func (CreditRequest) Kind() Kind { return AICreditRequest }

func (p CreditRequest) fields() fields {
	return fields{TeacherName: &p.TeacherName, Credits: &p.Credits}
}

// CreditRequestDecided is AICreditRequestDecided's params: how many credits the teacher asked for and whether an Admin approved or declined them, as DecisionApproved or DecisionDeclined.
type CreditRequestDecided struct {
	Credits  int
	Decision string
}

func (CreditRequestDecided) Kind() Kind { return AICreditRequestDecided }

func (p CreditRequestDecided) fields() fields {
	return fields{Credits: &p.Credits, Decision: &p.Decision}
}

// Transferred is ContentTransferred's params: the disabled teacher whose content was handed over and how many items moved.
type Transferred struct {
	TeacherName string
	Count       int
}

func (Transferred) Kind() Kind { return ContentTransferred }

func (p Transferred) fields() fields {
	return fields{TeacherName: &p.TeacherName, Count: &p.Count}
}

// TeacherChanged is ClassTeacherChanged's params: the class an Admin gave to
// another teacher and, on the previous teacher's item only, the teacher who
// teaches it now. The new teacher's item names no teacher.
type TeacherChanged struct {
	ClassName   string
	TeacherName *string
}

func (TeacherChanged) Kind() Kind { return ClassTeacherChanged }

func (p TeacherChanged) fields() fields {
	return fields{ClassName: &p.ClassName, TeacherName: p.TeacherName}
}

// The values ContentShared's ContentKind and Access take, as the contract's
// ShareKind and ShareAccess.
const (
	ShareTest        = "test"
	ShareQuestionSet = "question_set"
	ShareWordList    = "word_list"
	ShareCourse      = "course"
	ShareUse         = "use"
	ShareEdit        = "edit"
)

// Shared is ContentShared's params: who shared, what kind of content and its
// name, the access given and, when the sharer wrote one, their message.
type Shared struct {
	SharerName  string
	ContentKind string
	Name        string
	Access      string
	Message     *string
}

func (Shared) Kind() Kind { return ContentShared }

func (p Shared) fields() fields {
	return fields{SharerName: &p.SharerName, ContentKind: &p.ContentKind, Name: &p.Name, Access: &p.Access, Message: p.Message}
}

// PublishedByCollaborator is TestPublishedByCollaborator's params: the
// co-editor who published, the test's title and the version they published.
type PublishedByCollaborator struct {
	EditorName string
	Title      string
	Version    int
}

func (PublishedByCollaborator) Kind() Kind { return TestPublishedByCollaborator }

func (p PublishedByCollaborator) fields() fields {
	return fields{EditorName: &p.EditorName, Title: &p.Title, Version: &p.Version}
}

// MessageNotice is MessageReceived's params: who wrote the newest message of
// a thread the teacher has not read, how many are unread, and the newest one's
// first 80 characters or its file's name. The messaging module writes it
// under MessageKey.
type MessageNotice struct {
	SenderName string
	Count      int
	Excerpt    string
}

func (MessageNotice) Kind() Kind { return MessageReceived }

func (p MessageNotice) fields() fields {
	return fields{SenderName: &p.SenderName, Count: &p.Count, Excerpt: &p.Excerpt}
}

// TeacherMessageNotice is MessageFromTeacher's params: MessageNotice's, and
// for a class announcement the class's name. The messaging module writes it
// under MessageKey.
type TeacherMessageNotice struct {
	SenderName string
	Count      int
	Excerpt    string
	ClassName  *string
}

func (TeacherMessageNotice) Kind() Kind { return MessageFromTeacher }

func (p TeacherMessageNotice) fields() fields {
	return fields{SenderName: &p.SenderName, Count: &p.Count, Excerpt: &p.Excerpt, ClassName: p.ClassName}
}

// Weekly is SummaryWeekly's params: last week's papers handed in on the
// teacher's classes, how many answers wait for a mark, how many attempts were
// flagged, and the names of at least one and at most five of the classes.
// T-R7.14's scheduler writes it.
type Weekly struct {
	Count      int
	ToGrade    int
	Flagged    int
	ClassNames []string
}

func (Weekly) Kind() Kind { return SummaryWeekly }

func (p Weekly) fields() fields {
	return fields{Count: &p.Count, ToGrade: &p.ToGrade, Flagged: &p.Flagged, ClassNames: &p.ClassNames, uncounted: true}
}

// Practice is PracticeReminder's params: the flashcards due today and, when
// units of the student's courses opened that day, how many and the first one's
// title. At least one of the two is there.
type Practice struct {
	Count int
	Units *OpenedUnits
}

// OpenedUnits are the course units that opened for a student on one day.
type OpenedUnits struct {
	Count int
	Name  string
}

func (Practice) Kind() Kind { return PracticeReminder }

func (p Practice) fields() fields {
	f := fields{Count: &p.Count}
	if p.Units != nil {
		f.UnitCount, f.UnitName = &p.Units.Count, &p.Units.Name
	}
	return f
}
