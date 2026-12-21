// Package query holds the courses module's reads.
package query

import (
	"context"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/paging"
)

// Courses is a page of the caller's own courses.
type Courses struct{ Filter domain.CourseFilter }

// CoursePage is the page Courses answers.
type CoursePage struct {
	Items  []domain.CourseCard
	Counts domain.Counts
	Page   paging.Page
}

type CoursesHandler struct{ *support.Service }

func (h CoursesHandler) Handle(ctx context.Context, q Courses) (CoursePage, error) {
	items, counts, page, err := h.Repo.Courses(ctx, q.Filter)
	return CoursePage{Items: items, Counts: counts, Page: page}, err
}

// Course is one course the scope can read, with its units and lessons.
type Course struct {
	Scope access.Scope
	ID    string
}

type CourseHandler struct{ *support.Service }

func (h CourseHandler) Handle(ctx context.Context, q Course) (domain.Course, error) {
	return h.Repo.Course(ctx, q.Scope, q.ID)
}

// Lesson is one lesson of a course the scope can read.
type Lesson struct {
	Scope access.Scope
	ID    string
}

type LessonHandler struct{ *support.Service }

func (h LessonHandler) Handle(ctx context.Context, q Lesson) (domain.Lesson, error) {
	return h.Repo.Lesson(ctx, q.Scope, q.ID)
}
