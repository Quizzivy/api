// Package domain is the gradebook's read model: a class's assignments for a
// term as columns, its students as rows, and each cell as the student's
// counted attempt. Nothing here is stored: every value is read from the
// results other modules write, and Final is computed from the cells.
package domain

import (
	"errors"
	"time"

	"quizzivy/internal/shared/access"
)

// DefaultZone is the zone dates are read in when an account names none.
const DefaultZone = "Asia/Ho_Chi_Minh"

// Page sizes of the gradebook's rows (O-20).
const (
	DefaultLimit = 25
	MaxLimit     = 100
)

// ErrNotFound answers a class outside the caller's class scope, an unknown
// class and an unknown term alike.
var ErrNotFound = errors.New("gradebook: no such class or term")

// ErrExportTooLarge answers an export past one of its caps.
var ErrExportTooLarge = errors.New("gradebook: the export is too large")

// ExportCaps bound one export (T-R9.3): classes in it, columns in a class and
// cells (students times columns) in a class.
type ExportCaps struct {
	Classes, Columns, Cells int
}

// DefaultExportCaps are the caps the API enforces.
var DefaultExportCaps = ExportCaps{Classes: 40, Columns: 200, Cells: 20_000}

// Category is an assignment's gradebook category (T-R9.1).
type Category string

const (
	CategoryTest     Category = "test"
	CategoryHomework Category = "homework"
)

// Class is a class as a tab names it; Archived is set on the class shown
// when it is archived, which is read-only.
type Class struct {
	ID       string
	Name     string
	Archived bool
}

// Term is one of the centre's terms (R8), its days inclusive.
type Term struct {
	ID       string
	Name     string
	StartsOn time.Time
	EndsOn   time.Time
}

// Holds reports whether day, a calendar date, is one of the term's days.
func (t Term) Holds(day time.Time) bool {
	return !day.Before(t.StartsOn) && !day.After(t.EndsOn)
}

// Column is one assignment of the gradebook.
type Column struct {
	AssignmentID string
	Title        string
	Category     Category
	Weight       int
	ClosesAt     time.Time
}

// CellState is what a cell shows.
type CellState string

const (
	// Graded: the student has a graded attempt; the best one counts.
	Graded CellState = "graded"
	// Pending: nothing is graded yet and a handed-in attempt waits.
	Pending CellState = "pending"
	// Missing: nothing is handed in.
	Missing CellState = "missing"
)

// Cell is one student's result on one column. Score, Max and Ratio are set
// only when State is Graded; Ratio is nil for a graded attempt worth nothing
// (a total of 0), which no Final counts.
type Cell struct {
	AssignmentID    string
	State           CellState
	AttemptID       string
	SubmittedAt     *time.Time
	Score, Max      float64
	Ratio           *float64
	AwaitingGrading bool
	// Note is the attempt's teacher note, for the export's comments.
	Note string
}

// Row is one student and their cells, in the columns' order.
type Row struct {
	StudentID string
	FullName  string
	Email     string
	Cells     []Cell
}

// Shares is each category's share of the total weight, in percent.
type Shares struct {
	Test, Homework float64
}

// Gradebook is one class's gradebook for one term (nil Term: every
// assignment), with one page of its rows. Class is nil when the caller
// teaches no class.
type Gradebook struct {
	Classes []Class
	Class   *Class
	Term    *Term
	Terms   []Term
	Columns []Column
	Rows    []Row
	Page    int
	Limit   int
	Total   int
}

// CategoryShares is each category's share of the columns' total weight, in
// percent with one decimal; both 0 when every weight is 0.
func (g Gradebook) CategoryShares() Shares {
	var test, total int
	for _, c := range g.Columns {
		total += c.Weight
		if c.Category == CategoryTest {
			test += c.Weight
		}
	}
	if total == 0 {
		return Shares{}
	}
	share := Round1(100 * float64(test) / float64(total))
	return Shares{Test: share, Homework: Round1(100 - share)}
}

// Final is the row's final grade over the gradebook's columns (see Final).
func (g Gradebook) Final(r Row) *float64 {
	weights := make([]int, len(g.Columns))
	for i, c := range g.Columns {
		weights[i] = c.Weight
	}
	return Final(r.Cells, weights)
}

// Query asks for a gradebook as Scope reaches it: class ClassID, else the
// first class by name; every assignment when AllTerms, else term TermID,
// else the term that holds today in Zone, else the latest past term, else
// every assignment.
type Query struct {
	Scope    access.Scope
	ClassID  string
	TermID   string
	AllTerms bool
	Page     int
	Limit    int
}

// ColumnsQuery asks for the published assignments targeting ClassID whose
// close, read in Zone, falls in Term (nil: every one).
type ColumnsQuery struct {
	ClassID string
	Term    *Term
	Zone    string
}

// RowsQuery asks for one page of ClassID's current, enabled, student-like
// members by name, with their cells on AssignmentIDs.
type RowsQuery struct {
	ClassID       string
	AssignmentIDs []string
	Offset, Limit int
}
