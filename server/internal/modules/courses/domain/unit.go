package domain

import (
	"slices"
	"time"
)

// Unit is one unit of a course with its lessons, in order. ReleaseOn is the zero
// Date except for ReleaseOnDate.
type Unit struct {
	ID        string
	Title     string
	Rule      ReleaseRule
	ReleaseOn Date
	Lessons   []Lesson
}

// UnitFields is what a write gives for a unit: a nil field is unchanged.
type UnitFields struct {
	Title     *string
	Rule      *ReleaseRule
	ReleaseOn *Date
}

var releaseRules = []ReleaseRule{ReleaseOpen, ReleaseAfterPrevious, ReleaseOnDate}

// Apply returns unit with the fields it is given, or a ValidationError. Leaving
// ReleaseOnDate clears the date; a date beside another rule is refused, and so
// is ReleaseOnDate without one.
func (f UnitFields) Apply(unit Unit) (Unit, error) {
	invalid := &ValidationError{}
	if title := cleanTitle(invalid, f.Title); title != nil {
		unit.Title = *title
	}
	if f.Rule != nil {
		unit.Rule = *f.Rule
	}
	if !slices.Contains(releaseRules, unit.Rule) {
		invalid.AddIn("releaseRule", "Cách mở chương không hợp lệ.", "The release rule is not one of the known ones.")
	}
	if unit.Rule != ReleaseOnDate {
		unit.ReleaseOn = Date{}
	}
	if f.ReleaseOn != nil {
		if unit.Rule != ReleaseOnDate {
			invalid.AddIn("releaseOn", "Chỉ đặt ngày khi chương mở theo ngày.", "A date goes only with a unit that opens on a date.")
		}
		unit.ReleaseOn = *f.ReleaseOn
	}
	if unit.Rule == ReleaseOnDate && unit.ReleaseOn == (Date{}) {
		invalid.AddIn("releaseOn", "Hãy chọn ngày mở chương.", "Choose the day the unit opens.")
	}
	if err := invalid.OrNil(); err != nil {
		return Unit{}, err
	}
	return unit, nil
}

// DateOf is the calendar day of t, read in t's own zone.
func DateOf(t time.Time) Date {
	year, month, day := t.Date()
	return Date{year, month, day}
}

// Time is the day's midnight in UTC, and the zero Time for no day.
func (d Date) Time() time.Time {
	if d == (Date{}) {
		return time.Time{}
	}
	return d.in(time.UTC)
}

// UnitOrder is a unit with its lessons in order, as an outline names them.
type UnitOrder struct {
	ID        string
	LessonIDs []string
}

// CheckOutline is ErrOutlineMismatch unless wanted names every unit and every
// lesson of held exactly once, in whatever order and under whatever unit.
func CheckOutline(held, wanted []UnitOrder) error {
	if !slices.Equal(named(held), named(wanted)) {
		return ErrOutlineMismatch
	}
	return nil
}

// SameOrder is whether two outlines name the same units and lessons in the same
// places.
func SameOrder(a, b []UnitOrder) bool {
	return slices.EqualFunc(a, b, func(x, y UnitOrder) bool { return x.ID == y.ID && slices.Equal(x.LessonIDs, y.LessonIDs) })
}

func named(outline []UnitOrder) []string {
	var ids []string
	for _, unit := range outline {
		ids = append(ids, "unit "+unit.ID)
		for _, lesson := range unit.LessonIDs {
			ids = append(ids, "lesson "+lesson)
		}
	}
	slices.Sort(ids)
	return ids
}
