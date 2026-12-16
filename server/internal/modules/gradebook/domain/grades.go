package domain

import (
	"context"
	"time"
)

// Grades are a student's own results (T-R9.5): a projection apart from the
// gradebook's, with types of its own, so a field added for teachers cannot
// reach a student.

// GradeDisplay is what an item may show the student now.
type GradeDisplay string

const (
	// DisplayScore: the result page shows the score now (the assignment
	// shows scores, and one released after the close is past the student's
	// own close); the item holds the best graded attempt.
	DisplayScore GradeDisplay = "score"
	// DisplayPending: no score shown, and a manual answer still waits.
	DisplayPending GradeDisplay = "pending"
	// DisplaySubmitted: no score shown, nothing waits.
	DisplaySubmitted GradeDisplay = "submitted"
)

// Page sizes of a student's grades.
const (
	DefaultGradesLimit = 20
	MaxGradesLimit     = 50
)

// StudentGradeItem is one assignment the student handed in. Score, Max,
// Percent and Band mean something only when Display is DisplayScore; when it
// is not, AttemptID is the latest handed-in attempt, never the best graded,
// so the choice reveals nothing.
type StudentGradeItem struct {
	AssignmentID string
	AttemptID    string
	Title        string
	Class        *Class
	SubmittedAt  time.Time
	Display      GradeDisplay
	Score, Max   float64
	Percent      *float64
	Band         *float64
}

// StudentSkill is earned over possible for one skill, in percent.
type StudentSkill struct {
	Skill   string
	Percent float64
}

// StudentGrades is the Grades page: the student's classes with results, the
// average and skills over the items showing a score, and one page of items.
type StudentGrades struct {
	Classes    []Class
	Average    *float64
	Skills     []StudentSkill
	Items      []StudentGradeItem
	NextBefore *time.Time
}

// GradesQuery asks for StudentID's grades at Now, only those given through
// ClassID when it is set, handed in before Before when it is set.
type GradesQuery struct {
	StudentID string
	ClassID   string
	Before    *time.Time
	Limit     int
	Now       time.Time
}

// MemberClass is a class the student is a member of, and whether they have
// a result through it.
type MemberClass struct {
	Class
	HasResults bool
}

// GradesRepository reads a student's own results in three statements.
type GradesRepository interface {
	// MemberClasses lists the student's classes by name.
	MemberClasses(ctx context.Context, studentID string) ([]MemberClass, error)
	// GradeItems reads up to q.Limit+1 items, newest first.
	GradeItems(ctx context.Context, q GradesQuery) ([]StudentGradeItem, error)
	// GradeSummary reads the average and the skills over the items showing a
	// score.
	GradeSummary(ctx context.Context, q GradesQuery) (*float64, []StudentSkill, error)
}
