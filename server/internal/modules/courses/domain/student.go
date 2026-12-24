package domain

import "time"

// Taken is a course as a student has it: its published lessons, and how the
// class they take it with has it. With several classes on the course that is the
// one that starts first. Taking is nil when none of their classes has it.
type Taken struct {
	Units  []UnitOutline
	Taking *Taking
}

// StudentCourse is a published course as one of its students has it, with the
// class they take it with and that class's teacher. Lessons holds its published
// lessons by id, where a read asks for more of them than the outline.
type StudentCourse struct {
	Taken
	ID      string
	Title   string
	Level   string
	Class   Ref
	Teacher string
	Lessons map[string]Lesson
}

// Counts is how many of the published lessons the student has done, of how many.
func (t Taken) Counts() (done, total int) {
	for _, unit := range t.Units {
		for _, lesson := range unit.Lessons {
			total++
			if t.Taking != nil && !t.Taking.Finished[lesson.ID].IsZero() {
				done++
			}
		}
	}
	return done, total
}

// Place is where a lesson stands in a course: its unit as the student sees them
// numbered, its own number there out of Of, and the lesson after it, whichever
// unit that is in.
type Place struct {
	UnitNo    int
	UnitTitle string
	LessonNo  int
	Of        int
	Next      *Ref
}

// Place finds the lesson, and is false when the course has no such lesson
// published.
func (t Taken) Place(lessonID string) (Place, bool) {
	i, j, ok := t.find(lessonID)
	if !ok {
		return Place{}, false
	}
	unit := t.Units[i]
	place := Place{UnitNo: UnitNos(t.Units)[i], UnitTitle: unit.Title, LessonNo: j + 1, Of: len(unit.Lessons)}
	following := append([]LessonOutline{}, unit.Lessons[j+1:]...)
	for _, later := range t.Units[i+1:] {
		following = append(following, later.Lessons...)
	}
	if len(following) > 0 {
		place.Next = &Ref{ID: following[0].ID, Name: following[0].Title}
	}
	return place, true
}

// Current is the lesson the student is at, or empty.
func (t Taken) Current(now time.Time) Ref {
	for i, unit := range Release(t.Units, *t.Taking, now) {
		for j, lesson := range unit.Lessons {
			if lesson.State == LessonCurrent {
				return Ref{ID: t.Units[i].Lessons[j].ID, Name: t.Units[i].Lessons[j].Title}
			}
		}
	}
	return Ref{}
}

// OpenedToday is the title of each unit with lessons left that the day now falls
// on, in the student's zone, opened by coming: its own date, its week or the
// class's start. A unit that opened because the student finished the one before,
// or as the course was given, is left out: they were there.
func (t Taken) OpenedToday(now time.Time) []string {
	year, month, day := now.In(t.Taking.Zone).Date()
	midnight := Date{year, month, day}.in(t.Taking.Zone)
	var opened []string
	for i, unit := range Release(t.Units, *t.Taking, now) {
		if unit.State == UnitOpen && len(unit.Lessons) > 0 && unit.OpenedAt.Equal(midnight) {
			opened = append(opened, t.Units[i].Title)
		}
	}
	return opened
}

// Refusal is the error for a lesson that lock keeps closed.
func (c StudentCourse) Refusal(lock Lock) *LockedError {
	refused := &LockedError{CourseID: c.ID, Lock: lock}
	if i, j, ok := c.find(lock.LessonID); ok {
		refused.Lesson = &Ref{ID: lock.LessonID, Name: c.Units[i].Lessons[j].Title}
	}
	return refused
}

// SittingStatus is how far a student is with a test lesson's test.
type SittingStatus string

const (
	SittingNotStarted SittingStatus = "not_started"
	SittingInProgress SittingStatus = "in_progress"
	SittingSubmitted  SittingStatus = "submitted"
	SittingGraded     SittingStatus = "graded"
)

// Sitting is a student's hold on the assignment that delivers a test lesson.
// Score is nil until their result page shows it.
type Sitting struct {
	AssignmentID string
	Status       SittingStatus
	Score        *Score
}

// Score is what a paper earned out of Total, with the answers still to mark, and
// its band when it is scored by one.
type Score struct {
	Earned, Total float64
	PendingManual int
	Band          *float64
}

// StudentLesson is one lesson open to a student.
type StudentLesson struct {
	Lesson
	Place   Place
	Done    bool
	Sitting *Sitting
}

// Open answers whether the lesson is open to the student at now. One that is not
// published is open to nobody.
func (t Taken) Open(lessonID string, now time.Time) bool {
	if t.Taking == nil {
		return false
	}
	unit, lesson, ok := t.find(lessonID)
	return ok && Release(t.Units, *t.Taking, now)[unit].Lessons[lesson].State != LessonLocked
}

func (t Taken) find(lessonID string) (unit, lesson int, ok bool) {
	for i := range t.Units {
		for j := range t.Units[i].Lessons {
			if t.Units[i].Lessons[j].ID == lessonID {
				return i, j, true
			}
		}
	}
	return 0, 0, false
}

// ZoneOf is the named zone, or the centre's when the name is of none.
func ZoneOf(name string) *time.Location {
	if name != "" {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	zone, err := time.LoadLocation(CentreZone)
	if err != nil {
		return time.FixedZone(CentreZone, 7*60*60)
	}
	return zone
}
