package domain

import "time"

// Taken is a course as a student has it: its published lessons, and one Taking
// for each of their classes that has it.
type Taken struct {
	Units   []UnitOutline
	Takings []Taking
}

// Open answers whether the lesson is open to the student at now through any of
// their classes. One that is not published is open to nobody.
func (t Taken) Open(lessonID string, now time.Time) bool {
	for _, taking := range t.Takings {
		for i, unit := range Release(t.Units, taking, now) {
			for j, state := range unit.Lessons {
				if t.Units[i].Lessons[j].ID == lessonID && state != LessonLocked {
					return true
				}
			}
		}
	}
	return false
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
