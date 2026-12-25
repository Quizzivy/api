package domain

import (
	"time"

	"github.com/google/uuid"
)

// Route is the page a notification opens. The client resolves it, so it is
// one of the contract's NotificationTarget routes and never a URL.
type Route string

const (
	RouteAssignment        Route = "assignment"
	RouteAttempt           Route = "attempt"
	RouteGrading           Route = "grading"
	RouteClass             Route = "class"
	RouteClasses           Route = "classes"
	RouteCalendar          Route = "calendar"
	RouteResult            Route = "result"
	RouteStudentAssignment Route = "studentAssignment"
	RouteStudentClasses    Route = "studentClasses"
	RouteStudentWeek       Route = "studentWeek"
	RouteSharedWithMe      Route = "sharedWithMe"
	RouteTest              Route = "test"
	RouteMessages          Route = "messages"
	RouteStudentMessages   Route = "studentMessages"
	RouteDashboard         Route = "dashboard"
	RouteCourse            Route = "course"
	RouteFlashcards        Route = "flashcards"
	RouteAIUsage           Route = "aiUsage"
	RouteAICredits         Route = "aiCredits"
)

type requirement struct {
	assignment bool
	attempt    bool
	test       bool
	class      bool
	course     bool
	date       bool
	// peer is a staff member's thread: a student's direct thread or a
	// colleague's, exactly one of the two.
	peer bool
	// thread is a student's thread: a teacher's direct thread or a class's
	// channel, exactly one of the two.
	thread bool
}

var routes = map[Route]requirement{
	RouteAssignment:        {assignment: true},
	RouteAttempt:           {attempt: true},
	RouteGrading:           {},
	RouteClass:             {class: true},
	RouteClasses:           {},
	RouteCalendar:          {date: true},
	RouteResult:            {attempt: true},
	RouteStudentAssignment: {assignment: true},
	RouteStudentClasses:    {},
	RouteStudentWeek:       {date: true},
	RouteSharedWithMe:      {},
	RouteTest:              {test: true},
	RouteMessages:          {peer: true},
	RouteStudentMessages:   {thread: true},
	RouteDashboard:         {},
	RouteCourse:            {course: true},
	RouteFlashcards:        {},
	RouteAIUsage:           {},
	RouteAICredits:         {},
}

// Target is where a click on a notification goes, stored as the contract's
// NotificationTarget. RouteAssignment and RouteStudentAssignment need
// AssignmentID, RouteAttempt and RouteResult need AttemptID, RouteTest needs
// TestID, RouteClass needs ClassID, RouteCourse needs CourseID, RouteCalendar
// and RouteStudentWeek need Date, a day of the week to open (2006-01-02) in the
// reader's zone, RouteMessages needs one of StudentID and ColleagueID (a colleague
// thread, F2), RouteStudentMessages needs one of TeacherID and ClassID, and
// any of them may accompany any other route.
type Target struct {
	Route        Route  `json:"route"`
	AssignmentID string `json:"assignmentId,omitempty"`
	AttemptID    string `json:"attemptId,omitempty"`
	TestID       string `json:"testId,omitempty"`
	StudentID    string `json:"studentId,omitempty"`
	ColleagueID  string `json:"colleagueId,omitempty"`
	TeacherID    string `json:"teacherId,omitempty"`
	ClassID      string `json:"classId,omitempty"`
	CourseID     string `json:"courseId,omitempty"`
	Date         string `json:"date,omitempty"`
}

// Validate answers ErrInvalidTarget for an unknown route, for an id that is
// not a uuid, for a date that is not a day, and for a route without what it
// needs.
func (t Target) Validate() error {
	if needs, known := routes[t.Route]; !known || !dayOrNone(t.Date) || t.lacks(needs) {
		return ErrInvalidTarget
	}
	for _, id := range []string{t.AssignmentID, t.AttemptID, t.TestID, t.StudentID, t.ColleagueID, t.TeacherID, t.ClassID, t.CourseID} {
		if !idOrNone(id) {
			return ErrInvalidTarget
		}
	}
	return nil
}

// lacks reports whether t leaves out what its route needs.
func (t Target) lacks(needs requirement) bool {
	missing := func(needed bool, id string) bool { return needed && id == "" }
	return missing(needs.assignment, t.AssignmentID) || missing(needs.attempt, t.AttemptID) || missing(needs.test, t.TestID) ||
		missing(needs.class, t.ClassID) || missing(needs.course, t.CourseID) || missing(needs.date, t.Date) ||
		needs.peer && !oneSet(t.StudentID, t.ColleagueID) || needs.thread && !oneSet(t.TeacherID, t.ClassID)
}

func oneSet(a, b string) bool { return (a == "") != (b == "") }

func dayOrNone(date string) bool {
	if date == "" {
		return true
	}
	_, err := time.Parse(time.DateOnly, date)
	return err == nil
}

func idOrNone(id string) bool {
	if id == "" {
		return true
	}
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}
