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
	zone, err := time.LoadLocation(CentreZone)
	if err != nil {
		zone = time.FixedZone(CentreZone, 7*60*60)
	}
	return DateOf(now.In(zone))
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
