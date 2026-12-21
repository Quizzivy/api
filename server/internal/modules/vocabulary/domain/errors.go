package domain

import (
	"errors"

	"quizzivy/internal/shared/validation"
)

// ValidationError names the fields of a request that are outside their bounds.
type ValidationError = validation.Error

var (
	// ErrListNotFound is a list that is missing, deleted or not readable by the
	// caller, answered alike.
	ErrListNotFound = errors.New("vocabulary: word list not found")
	// ErrWordNotFound is a word that is missing, or whose list is.
	ErrWordNotFound = errors.New("vocabulary: word not found")
	// ErrClassNotFound is a class that is not one of the caller's that have the
	// list.
	ErrClassNotFound = errors.New("vocabulary: no such class has the list")
	// ErrClassArchived is a list given to an archived class.
	ErrClassArchived = errors.New("vocabulary: the class is archived")
	// ErrLessonNotFound is a lesson that is missing, not a flashcards lesson or
	// not open to the student, answered alike.
	ErrLessonNotFound = errors.New("vocabulary: lesson not found")
	// ErrReadOnly is a change by a caller who may read the list but not edit it.
	ErrReadOnly = errors.New("vocabulary: the list can be read but not changed")
	// ErrOwnerOnly is an owner's action by a caller who holds a grant.
	ErrOwnerOnly = errors.New("vocabulary: only the list's owner may do this")
	// ErrWordExists is a term its list has already, whatever its letter case.
	ErrWordExists = errors.New("vocabulary: the list has this word already")
	// ErrListFull is a write that would leave a list with more than MaxListWords.
	ErrListFull = errors.New("vocabulary: the list would hold too many words")
	// ErrRecordingNotFound is a recording that is missing, not readable by the
	// caller, removed from storage or not audio, answered alike.
	ErrRecordingNotFound = errors.New("vocabulary: recording not found")
)

// Use is a class that practises a list, or a lesson that uses it.
type Use struct {
	ID   string
	Name string
}

// InUseError refuses to delete a list a class practises or a lesson uses. It
// names those the caller can read and counts the others.
type InUseError struct {
	Classes []Use
	Lessons []Use
	Others  int
}

func (e *InUseError) Error() string { return "vocabulary: the list is in use" }
