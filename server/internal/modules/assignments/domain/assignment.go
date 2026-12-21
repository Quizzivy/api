// Package domain is the assignment context: the Assignment aggregate (one
// published version given to classes and students for a window), its review and
// integrity policies as value objects, the student's view of it, and
// ScheduleManager for everything the window decides.
package domain

import (
	"quizzivy/internal/shared/schedule"
	"strings"
	"time"
)

type Assignment struct {
	ID             string
	TestID         string
	TestVersionID  string
	TestVersion    int
	TestTitle      string
	Classes        []ClassRef
	Students       []StudentRef
	OpensAt        time.Time
	ClosesAt       time.Time
	ClosedAt       *time.Time
	PublishedAt    *time.Time
	UpdatedAt      time.Time
	Mode           Mode
	Gradebook      Gradebook
	DurationMin    int
	MaxAttempts    int
	ShuffleQ       bool
	ShuffleO       bool
	Review         Review
	Integrity      Integrity
	StudentNote    *string
	SubmittedCount int
	TargetCount    int
	QuestionCount  int
	// CourseLesson is nil for an assignment a teacher made by hand.
	CourseLesson        *CourseLesson
	FlaggedCount        int
	PendingGradingCount int
	PendingManualCount  int
}

// GradebookCategory is the column group an assignment counts in (R9).
type GradebookCategory string

const (
	GradebookTest     GradebookCategory = "test"
	GradebookHomework GradebookCategory = "homework"
)

// Valid reports whether c names a category.
func (c GradebookCategory) Valid() bool {
	return c == GradebookTest || c == GradebookHomework
}

// MaxGradebookWeight is the largest weight an assignment may carry.
const MaxGradebookWeight = 100

// Gradebook is how an assignment counts in the gradebook (T-R9.1, DG-93): its
// category and its weight. The weight is the source of truth; a category's
// share of a term is derived from the term's weights, never stored. A weight
// of 0 keeps the column visible and out of the Final.
type Gradebook struct {
	Category GradebookCategory
	Weight   int
}

// DefaultGradebook is what a create without one stores, and what every
// assignment made before R9 reads: equal weights give the plain average.
var DefaultGradebook = Gradebook{Category: GradebookTest, Weight: 10}

// Mode is how the assignment times an attempt (schedule.Mode, F1).
type Mode = schedule.Mode

// ModeLocked reports whether changing the stored mode current to next is
// refused: while the assignment is open, or once any attempt exists, so that
// an attempt never changes mode under a student. An empty next names no
// mode and keeps current.
func ModeLocked(current, next Mode, status Status, started bool) bool {
	return next != "" && next != current && (status == Open || started)
}

type Status string

const (
	Draft     Status = "draft"
	Scheduled Status = "scheduled"
	Open      Status = "open"
	Closed    Status = "closed"
)

// Review is what an assignment lets a student see afterwards, and when.
type Review struct {
	ShowScore, ShowCorrectAnswers, ShowExplanations bool
	Release                                         Release
	ShowClassAverage                                bool
}

// Release is when a student's result is released: as soon as they hand in, or
// once the assignment has closed for them.
type Release string

const (
	ReleaseOnSubmit   Release = "on_submit"
	ReleaseAfterClose Release = "after_close"
)

// Valid reports whether r is one of the two releases.
func (r Release) Valid() bool { return r == ReleaseOnSubmit || r == ReleaseAfterClose }

// MaxStudentNote is the longest note for students, in characters.
const MaxStudentNote = 500

const noteWhitespace = "\u0009\u000A\u000B\u000C\u000D\u0020\u00A0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200A\u2028\u2029\u202F\u205F\u3000\uFEFF"

// StudentNoteOf is the note as it is stored: trimmed of the whitespace
// JavaScript's trim() removes, which is the set the answered rule and the
// assignments_student_note_check use, and none at all when nothing is left.
func StudentNoteOf(raw *string) *string {
	if raw == nil {
		return nil
	}
	note := strings.Trim(*raw, noteWhitespace)
	if note == "" {
		return nil
	}
	return &note
}

type Integrity struct {
	RequireFullscreen bool
	BlockCopyPaste    bool
	MaxFocusLoss      int
	OnLimitExceeded   string
	MinAwayMs         int
}

// CourseLesson is the course lesson an assignment delivers. LessonNo is its
// place in the course, counted from 1 over every unit.
type CourseLesson struct {
	CourseID    string `json:"courseId"`
	CourseTitle string `json:"courseTitle"`
	LessonNo    int    `json:"lessonNo"`
}

// ClassRef is a targeted class, its name and its live member count.
type ClassRef struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	StudentCount int    `json:"studentCount"`
}

// StudentRef is a student targeted by name.
type StudentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Facets are the list's tab counts: every assignment by its status right now,
// ignoring the status filter, so picking one tab does not zero the others.
type Facets struct {
	All, Draft, Scheduled, Open, Closed int
}
