package domain

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"quizzivy/internal/shared/validation"
)

// The bounds of a title and of a course's description, in characters after
// trimming, and of what one course holds.
const (
	MaxTitle       = 160
	MaxDescription = 500
	MaxUnits       = 60
	MaxLessons     = 500
)

// Access is what a caller may do with a course: Owner for its owner and
// scope.all, Edit and Use for a share's two levels (D4).
type Access string

const (
	AccessOwner Access = "owner"
	AccessEdit  Access = "edit"
	AccessUse   Access = "use"
)

// CanEdit is nil for the owner and an edit grantee, and ErrReadOnly otherwise.
func (a Access) CanEdit() error {
	if a == AccessOwner || a == AccessEdit {
		return nil
	}
	return ErrReadOnly
}

// CanDelete is nil for the owner, and ErrOwnerOnly otherwise.
func (a Access) CanDelete() error {
	if a == AccessOwner {
		return nil
	}
	return ErrOwnerOnly
}

// Status is whether students may see a course or a lesson. They see a lesson
// when both it and its course are Published.
type Status string

const (
	Draft     Status = "draft"
	Published Status = "published"
)

// Course is a course with its units, in order. Level and Description are empty
// when it has none; Access is the reader's. SharedWith counts the grants to it,
// and is 0 for a grantee.
type Course struct {
	ID          string
	OwnerID     string
	OwnerName   string
	Title       string
	Level       string
	Description string
	Status      Status
	Access      Access
	SharedWith  int
	Units       []Unit
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CourseCard is a course without its units, with how many it holds, the
// caller's classes that have it, by name, and how much of it their students
// have finished, nil when there is nothing to average.
type CourseCard struct {
	Course
	UnitCount   int
	LessonCount int
	Classes     []Ref
	Completion  *int
}

// Counts is how many courses a teacher has of each status.
type Counts struct {
	All       int
	Published int
	Draft     int
}

// CourseFields is what a write gives for a course: a nil field is unchanged, and
// an empty Level or Description removes it.
type CourseFields struct {
	Title       *string
	Level       *string
	Description *string
}

var levels = []string{"pre_a1", "a1", "a2", "b1", "b2", "c1", "c2"}

// Clean returns the fields as they are stored, or a ValidationError naming each
// one outside its bounds.
func (f CourseFields) Clean() (CourseFields, error) {
	invalid := &ValidationError{}
	out := CourseFields{Title: cleanTitle(invalid, f.Title), Level: f.Level}
	if f.Level != nil && *f.Level != "" && !slices.Contains(levels, *f.Level) {
		invalid.AddIn("level", "Trình độ không hợp lệ.", "The level is not one of the known ones.")
	}
	if f.Description != nil {
		description := validation.Tidy(*f.Description)
		if utf8.RuneCountInString(description) > MaxDescription {
			invalid.AddIn("description", fmt.Sprintf("Mô tả không được dài quá %d ký tự.", MaxDescription),
				fmt.Sprintf("The description cannot be longer than %d characters.", MaxDescription))
		}
		out.Description = &description
	}
	if err := invalid.OrNil(); err != nil {
		return CourseFields{}, err
	}
	return out, nil
}

func cleanTitle(invalid *ValidationError, title *string) *string {
	if title == nil {
		return nil
	}
	clean := validation.Tidy(*title)
	switch {
	case !validation.HasGlyph(clean):
		invalid.AddIn("title", "Tên không được để trống.", "The title cannot be empty.")
	case utf8.RuneCountInString(clean) > MaxTitle:
		invalid.AddIn("title", fmt.Sprintf("Tên không được dài quá %d ký tự.", MaxTitle),
			fmt.Sprintf("The title cannot be longer than %d characters.", MaxTitle))
	}
	return &clean
}

// Completion is how much of a course its students have finished, in percent:
// done lessons out of every published lesson of every student, and nil when
// there is no student or no lesson.
func Completion(done, students, lessons int) *int {
	if students == 0 || lessons == 0 {
		return nil
	}
	percent := (done*100 + students*lessons/2) / (students * lessons)
	return &percent
}

// Outline is the course's units and lessons, in order.
func (c Course) Outline() []UnitOrder {
	outline := make([]UnitOrder, len(c.Units))
	for i, unit := range c.Units {
		outline[i].ID = unit.ID
		for _, lesson := range unit.Lessons {
			outline[i].LessonIDs = append(outline[i].LessonIDs, lesson.ID)
		}
	}
	return outline
}

// ToPublish is the draft lessons that publishing the course publishes with it:
// every whole one with withDrafts, and none without. It is ErrNoLesson when the
// course would then show no lesson.
func (c Course) ToPublish(withDrafts bool) ([]Lesson, error) {
	var drafts []Lesson
	published := 0
	for _, unit := range c.Units {
		for _, lesson := range unit.Lessons {
			switch {
			case lesson.Status == Published:
				published++
			case withDrafts && lesson.Whole:
				drafts = append(drafts, lesson)
			}
		}
	}
	if published+len(drafts) == 0 {
		return nil, ErrNoLesson
	}
	return drafts, nil
}
