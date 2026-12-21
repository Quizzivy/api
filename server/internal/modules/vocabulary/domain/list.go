package domain

import (
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"quizzivy/internal/shared/validation"
)

// The bounds of a list's name and description, in characters after trimming.
const (
	MaxListName        = 120
	MaxListDescription = 500
)

// Access is what a caller may do with a word list: Owner for its owner and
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

// List is a teacher's list of words. Level and Description are empty when the
// list has none; Access is the reader's. SharedWith counts the grants to it, and
// is 0 for a grantee.
type List struct {
	ID          string
	OwnerID     string
	OwnerName   string
	Name        string
	Level       string
	Description string
	Access      Access
	SharedWith  int
	WordCount   int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ListCard is a list with the caller's classes that practise it, by name, and
// how much of it their students know, nil when there is nothing to average.
type ListCard struct {
	List
	Classes         []Use
	MasteredPercent *int
}

// ListFields is what a write gives for a list: a nil field is unchanged, and an
// empty Level or Description removes it.
type ListFields struct {
	Name        *string
	Level       *string
	Description *string
}

var levels = []string{"pre_a1", "a1", "a2", "b1", "b2", "c1", "c2"}

// Clean returns the fields as they are stored, or a ValidationError naming each
// one outside its bounds.
func (f ListFields) Clean() (ListFields, error) {
	invalid := &ValidationError{}
	out := ListFields{Level: f.Level}
	if f.Name != nil {
		name := CleanText(*f.Name)
		switch {
		case !validation.HasGlyph(name):
			invalid.AddIn("name", "Tên danh sách không được để trống.", "The list's name cannot be empty.")
		case utf8.RuneCountInString(name) > MaxListName:
			invalid.AddIn("name", fmt.Sprintf("Tên danh sách không được dài quá %d ký tự.", MaxListName),
				fmt.Sprintf("The list's name cannot be longer than %d characters.", MaxListName))
		}
		out.Name = &name
	}
	if f.Level != nil && *f.Level != "" && !slices.Contains(levels, *f.Level) {
		invalid.AddIn("level", "Trình độ không hợp lệ.", "The level is not one of the known ones.")
	}
	if f.Description != nil {
		description := validation.Tidy(*f.Description)
		if utf8.RuneCountInString(description) > MaxListDescription {
			invalid.AddIn("description", fmt.Sprintf("Mô tả không được dài quá %d ký tự.", MaxListDescription),
				fmt.Sprintf("The description cannot be longer than %d characters.", MaxListDescription))
		}
		out.Description = &description
	}
	if err := invalid.OrNil(); err != nil {
		return ListFields{}, err
	}
	return out, nil
}

// Capacity is ErrListFull when adding adding words to a list that holds held
// would leave it holding more than MaxListWords.
func Capacity(held, adding int) error {
	if held+adding > MaxListWords {
		return ErrListFull
	}
	return nil
}
