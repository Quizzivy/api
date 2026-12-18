package domain

import "time"

// Taken is a course as a student has it: its published lessons, and how the
// class they take it with has it. With several classes on the course that is the
// one that starts first. Taking is nil when none of their classes has it.
type Taken struct {
	Units  []UnitOutline
	Taking *Taking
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
