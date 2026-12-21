package domain

import (
	"context"
	"time"

	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/paging"
)

// Write is who changes what, and when, as the audit log records it.
type Write struct {
	actor.Actor
	Now time.Time
}

// ListFilter is a page of the caller's own lists. Figures adds how much of each
// the caller's students know.
type ListFilter struct {
	UserID  string
	Query   string
	Page    int
	Limit   int
	Figures bool
}

// WordFilter is a page of a list's words. Figures adds how each is going, which
// Band needs.
type WordFilter struct {
	ListID  string
	Query   string
	Band    Band
	Page    int
	Limit   int
	Figures bool
}

// StudentFilter is a page of a class's students as they stand with a list.
// Query is part of a student's name.
type StudentFilter struct {
	ListID    string
	ClassID   string
	Query     string
	Practised *bool
	Page      int
	Limit     int
}

// Imported is what an import did, or would do, and the list the words went to,
// empty when there is none.
type Imported struct {
	Import
	ListID string
}

// Repository keeps the lists and their words. Every write is audited in its own
// transaction. A read or a write of a list the scope cannot read is
// ErrListNotFound; a figure covers the active students of the classes the
// caller teaches that practise the list, under scope.all too.
type Repository interface {
	Lists(ctx context.Context, filter ListFilter) ([]ListCard, paging.Page, error)
	List(ctx context.Context, scope access.Scope, id string) (List, error)
	CreateList(ctx context.Context, w Write, fields ListFields) (List, error)
	UpdateList(ctx context.Context, w Write, id string, fields ListFields) (List, error)
	// DeleteList is an InUseError while a class practises the list or a lesson
	// uses it.
	DeleteList(ctx context.Context, w Write, id string) error
	// CopyList copies a list the scope can read, with its words and the
	// recordings they name, into a new one of the actor's.
	CopyList(ctx context.Context, w Write, id string) (List, error)

	Words(ctx context.Context, scope access.Scope, filter WordFilter) ([]WordRow, paging.Page, error)
	AddWord(ctx context.Context, w Write, listID string, fields WordFields) (Word, error)
	UpdateWord(ctx context.Context, w Write, id string, fields WordFields) (Word, error)
	DeleteWord(ctx context.Context, w Write, id string) error
	BulkWords(ctx context.Context, w Write, listID string, bulk Bulk) (BulkResult, error)

	// ImportWords adds the sheet's words to a list. With preview it answers the
	// same and writes nothing.
	ImportWords(ctx context.Context, w Write, listID string, sheet []SheetRow, preview bool) (Imported, error)
	// ImportNewList makes a list of the sheet's words, or none when it has no
	// word to add. With preview it answers the same and writes nothing.
	ImportNewList(ctx context.Context, w Write, fields ListFields, sheet []SheetRow, preview bool) (Imported, error)

	// Stats covers the caller's classes that have the list, or classID alone,
	// which is ErrClassNotFound when it is not one of them.
	Stats(ctx context.Context, scope access.Scope, listID, classID string) (ListStats, error)
	Classes(ctx context.Context, scope access.Scope, listID string, now time.Time) ([]ClassProgress, error)
	Students(ctx context.Context, scope access.Scope, filter StudentFilter, now time.Time) ([]StudentProgress, paging.Page, error)

	// AddClasses gives a list the caller can read to classes they teach, and
	// answers those classes. One that has it keeps its settings. Nothing is
	// given when a class is ErrClassNotFound or ErrClassArchived.
	AddClasses(ctx context.Context, w Write, listID string, classIDs []string, settings ClassSettings) ([]ClassProgress, error)
	UpdateClass(ctx context.Context, w Write, listID, classID string, settings ClassSettings) (ClassProgress, error)
	// RemoveClass takes the list away from the class; its students keep their
	// reviews.
	RemoveClass(ctx context.Context, w Write, listID, classID string) error

	Practice
}

// Practice keeps what each student knows. A student practises the live lists of
// the classes they are in that are not archived.
type Practice interface {
	Home(ctx context.Context, studentID string, now time.Time) (PracticeHome, error)
	// Today is the student's own day at now.
	Today(ctx context.Context, studentID string, now time.Time) (Day, error)
	// Practises is whether the asset is the recording of a word in a list the
	// student practises.
	Practises(ctx context.Context, studentID, assetID string) (bool, error)
	// Session is the cards of every list of the student's, or of listID alone,
	// which is ErrListNotFound when it is not one of them.
	Session(ctx context.Context, studentID, listID string, now time.Time) (Session, error)
	// LessonSession is the cards of a flashcards lesson's list, every word the
	// student has not met among them.
	LessonSession(ctx context.Context, studentID, listID string, now time.Time) (Session, error)
	// Review grades a word of one of the student's lists, or of lessonListID when
	// the grade names a lesson, and is ErrWordNotFound for any other. A grade
	// sent again answers as it first did.
	Review(ctx context.Context, grade Graded, lessonListID string) (Scheduled, error)
}
