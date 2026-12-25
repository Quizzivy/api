package domain

import (
	"context"
	"time"
)

// Milestones names what one write to an attempt brought about that people
// other than the student are told of. The zero value is a write that brought
// nothing about.
type Milestones struct {
	AttemptID string
	// HandedIn is set when the write closed the paper: the student submitted
	// it, its time ran out, or the integrity limit closed it.
	HandedIn bool
	// Flagged is set when the integrity policy, and not a teacher, flagged
	// the paper in this write for the first time.
	Flagged bool
	// AbsentAgain is set when, under a flexible assignment, the write counted
	// another absence on a paper that was already flagged. Each teacher who
	// reaches the paper holds one notice item for the attempt per
	// FlaggedBucket of announcement time (FlaggedAgainKey): the first such
	// absence in the bucket writes it, and each later one in the same bucket
	// updates it and marks it unread again. The flag email goes to each
	// teacher at most once per bucket.
	AbsentAgain bool
	// Graded is set when a teacher declared the paper graded, and not when it
	// already was: a mark that changes on such a paper is told on its own.
	Graded bool
	// LateAnswers is how many answers the write kept that arrived after the
	// paper's time ran out.
	LateAnswers int
}

// Any reports whether the write brought something about.
func (m Milestones) Any() bool {
	return m.HandedIn || m.Flagged || m.AbsentAgain || m.Graded || m.LateAnswers > 0
}

// Briefing is what a notice about a paper says that the paper does not: who
// sat it, which test, who may read it, and whether the student's score is
// shown now.
type Briefing struct {
	AssignmentID string
	StudentID    string
	StudentName  string
	Title        string
	FocusLost    int
	// ToGrade is set while an answer waits for a mark.
	ToGrade bool
	// ShowsResult is set when the assignment's review policy shows the
	// student's score at the time the briefing was read.
	ShowsResult bool
	// Readers are the teachers who reach the paper (visibility.PaperReaders)
	// and are enabled.
	Readers []string
}

// StudentBriefing is what a notice to a student about what a teacher did to one
// of their attempts says that the attempt does not: whose it is, which test,
// and who did it.
type StudentBriefing struct {
	AssignmentID string
	StudentID    string
	Title        string
	TeacherName  string
	// Open is set while the assignment takes attempts of the student's.
	Open bool
	// ShowsResult is Briefing.ShowsResult.
	ShowsResult bool
}

// Briefings reads the briefing of an attempt as of now. It answers
// ErrNotFound for an attempt that does not exist or was voided, and
// StudentBriefing, which reads what actorID did to an attempt, voided or not,
// for one that does not exist or whose student's account is disabled.
type Briefings interface {
	Briefing(ctx context.Context, attemptID string, now time.Time) (Briefing, error)
	StudentBriefing(ctx context.Context, attemptID, actorID string, now time.Time) (StudentBriefing, error)
}
