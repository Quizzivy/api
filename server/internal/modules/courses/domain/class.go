package domain

import "time"

// CentreZone is the zone a class's start day and weeks are counted in when no
// student's own zone is at hand.
const CentreZone = "Asia/Ho_Chi_Minh"

// ClassSettings is how a class takes a course. A nil field is left as it is.
type ClassSettings struct {
	StartsOn *Date
	Pace     *Pace
}

// CourseClass is a class that has a course.
type CourseClass struct {
	Class    Ref
	StartsOn Date
	Pace     Pace
}

// Today is the day now falls on at the centre.
func Today(now time.Time) Date {
	return DateOf(now.In(ZoneOf("")))
}

// Started counts the units, from the first, that a start day and a pace have let
// through by today, of a course that has units of them.
func Started(startsOn Date, pace Pace, units int, today Date) int {
	days := int(today.Time().Sub(startsOn.Time()).Hours() / 24)
	switch {
	case days < 0:
		return 0
	case pace == UnitPerWeek:
		return min(units, days/7+1)
	default:
		return units
	}
}

// Given is a course as the students of the classes it was just given to are told
// of it: its title and who gave it.
type Given struct {
	Title       string
	TeacherName string
	Students    []GivenTo
}

// GivenTo is a student a course reached, and the first by name of their classes
// that got it.
type GivenTo struct {
	StudentID string
	ClassName string
}
