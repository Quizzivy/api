package domain

import (
	"context"

	"quizzivy/internal/shared/access"
)

// Repository reads the gradebook in a fixed number of statements, whatever
// the class's size, a student's grades and Reports.
type Repository interface {
	GradesRepository
	ReportsRepository

	// Classes lists the classes scope reaches, by name: those not archived,
	// and class classID when it is archived. One statement.
	Classes(ctx context.Context, scope access.Scope, classID string) ([]Class, error)
	// Terms lists every term, newest first. One statement.
	Terms(ctx context.Context) ([]Term, error)
	// Columns lists q's columns by close. One statement.
	Columns(ctx context.Context, q ColumnsQuery) ([]Column, error)
	// Rows reads one page of rows with their cells. One statement.
	Rows(ctx context.Context, q RowsQuery) ([]Row, error)
	// Students counts the rows over all pages. One statement.
	Students(ctx context.Context, classID string) (int, error)
}
