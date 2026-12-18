// Package query holds the vocabulary module's reads.
package query

import (
	"context"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/paging"
)

// Lists is a page of the caller's own lists.
type Lists struct{ Filter domain.ListFilter }

// ListPage is the page Lists answers.
type ListPage struct {
	Items []domain.ListCard
	Page  paging.Page
}

type ListsHandler struct{ *support.Service }

func (h ListsHandler) Handle(ctx context.Context, q Lists) (ListPage, error) {
	items, page, err := h.Repo.Lists(ctx, q.Filter)
	return ListPage{Items: items, Page: page}, err
}

// GetList is one list the scope can read.
type GetList struct {
	Scope access.Scope
	ID    string
}

type GetListHandler struct{ *support.Service }

func (h GetListHandler) Handle(ctx context.Context, q GetList) (domain.List, error) {
	return h.Repo.List(ctx, q.Scope, q.ID)
}

// Words is a page of a list's words.
type Words struct {
	Scope  access.Scope
	Filter domain.WordFilter
}

// WordPage is the page Words answers.
type WordPage struct {
	Items []domain.WordRow
	Page  paging.Page
}

type WordsHandler struct{ *support.Service }

func (h WordsHandler) Handle(ctx context.Context, q Words) (WordPage, error) {
	items, page, err := h.Repo.Words(ctx, q.Scope, q.Filter)
	return WordPage{Items: items, Page: page}, err
}

// Stats is how a list is going with the caller's classes that practise it, or
// with ClassID alone.
type Stats struct {
	Scope   access.Scope
	ListID  string
	ClassID string
}

type StatsHandler struct{ *support.Service }

func (h StatsHandler) Handle(ctx context.Context, q Stats) (domain.ListStats, error) {
	return h.Repo.Stats(ctx, q.Scope, q.ListID, q.ClassID)
}

// Classes is the caller's classes that practise a list.
type Classes struct {
	Scope  access.Scope
	ListID string
}

type ClassesHandler struct{ *support.Service }

func (h ClassesHandler) Handle(ctx context.Context, q Classes) ([]domain.ClassProgress, error) {
	return h.Repo.Classes(ctx, q.Scope, q.ListID, h.Now())
}

// Students is a page of a class's students as they stand with a list.
type Students struct {
	Scope  access.Scope
	Filter domain.StudentFilter
}

// StudentPage is the page Students answers.
type StudentPage struct {
	Items []domain.StudentProgress
	Page  paging.Page
}

type StudentsHandler struct{ *support.Service }

func (h StudentsHandler) Handle(ctx context.Context, q Students) (StudentPage, error) {
	items, page, err := h.Repo.Students(ctx, q.Scope, q.Filter, h.Now())
	return StudentPage{Items: items, Page: page}, err
}
