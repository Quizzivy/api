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
)

// Params is what one kind's sentence is built from: plain values under the
// contract's NotificationParams names, never markup, never a score, a band or
// an answer. Only this package's types implement it, one for each Kind, so a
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
	// uncounted says that ClassNames are not Count's classes, as for the
	// weekly summary, whose Count is papers.
	uncounted bool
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
		named(f.ClassNames, f.classes()) && (f.ClosesAt == nil || !f.ClosesAt.IsZero()) && f.sharing()
}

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

// CodesRotated is JoinCodesRotated's params: how many classes had their join
// code replaced, and the names of at least one and at most five of them.
type CodesRotated struct {
	Count      int
	ClassNames []string
}

func (CodesRotated) Kind() Kind { return JoinCodesRotated }

func (p CodesRotated) fields() fields {
	return fields{Count: &p.Count, ClassNames: &p.ClassNames}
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

// Extended is AssignmentExtended's params: the test's title and the time the
// assignment now closes.
type Extended struct {
	Title    string
	ClosesAt time.Time
}

func (Extended) Kind() Kind { return AssignmentExtended }

func (p Extended) fields() fields {
	return fields{Title: &p.Title, ClosesAt: moment(p.ClosesAt)}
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

// Practice is PracticeReminder's params: the flashcards due today, at least
// one.
type Practice struct{ Count int }

func (Practice) Kind() Kind { return PracticeReminder }

func (p Practice) fields() fields { return fields{Count: &p.Count} }
