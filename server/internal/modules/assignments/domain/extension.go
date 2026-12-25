package domain

import "time"

// Extension is who a teacher's change of an assignment's window reached,
// and the close each of them now has: the title and the teacher the
// notification names, and the students it is for. OpensAt is when the
// assignment opens, or opened, for all of them.
type Extension struct {
	Title       string
	TeacherName string
	OpensAt     time.Time
	Students    []StudentClose
}

// StudentClose is one student's close as it now stands, their override and
// an early close included.
type StudentClose struct {
	StudentID string
	ClosesAt  time.Time
}

// Window is when an assignment opens and closes, its students' overrides left
// out.
type Window struct {
	OpensAt  time.Time
	ClosesAt time.Time
}

// Updated is an assignment as an update left it. MovedFrom is the window it had
// before, when the update moved it under students who have the assignment, and
// nil otherwise.
type Updated struct {
	Assignment
	MovedFrom *Window
}

// MovedFrom answers Updated.MovedFrom for an update of an assignment that was
// published and stays so: w, when next closes at another time, or opens at
// another and one of the two moments is still ahead of now. Students read these
// times to the minute, so a form that drops the seconds moves nothing.
func (w Window) MovedFrom(next Window, now time.Time) *Window {
	opening := !sameMinute(w.OpensAt, next.OpensAt) && (w.OpensAt.After(now) || next.OpensAt.After(now))
	if !opening && sameMinute(w.ClosesAt, next.ClosesAt) {
		return nil
	}
	return &w
}

func sameMinute(a, b time.Time) bool {
	return a.Truncate(time.Minute).Equal(b.Truncate(time.Minute))
}
