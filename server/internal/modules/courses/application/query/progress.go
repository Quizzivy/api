package query

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"quizzivy/internal/modules/courses/application/internal/support"
	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/paging"
)

const (
	defaultStudents = 20
	maxStudents     = 100
)

// CourseClasses is the caller's classes that have a course, and how each stands.
type CourseClasses struct {
	Scope    access.Scope
	CourseID string
}

type CourseClassesHandler struct{ *support.Service }

func (h CourseClassesHandler) Handle(ctx context.Context, q CourseClasses) ([]domain.ClassProgress, error) {
	followed, err := h.Repo.Followed(ctx, q.Scope, domain.Follow{CourseID: q.CourseID})
	if err != nil {
		return nil, err
	}
	out := make([]domain.ClassProgress, len(followed.Classes))
	for i, class := range followed.Classes {
		out[i] = followed.Class(class, h.Now())
	}
	return out, nil
}

// Progress is how a course goes over the caller's classes that are not archived,
// or with ClassID over that one.
type Progress struct {
	Scope    access.Scope
	CourseID string
	ClassID  string
}

type ProgressHandler struct{ *support.Service }

func (h ProgressHandler) Handle(ctx context.Context, q Progress) (domain.CourseProgress, error) {
	followed, err := h.Repo.Followed(ctx, q.Scope, domain.Follow{CourseID: q.CourseID, ClassID: q.ClassID})
	if err != nil {
		return domain.CourseProgress{}, err
	}
	return followed.Course(h.Now()), nil
}

// CourseStudents is a page of a class's students as they stand with a course:
// those with a reason to look first, the most days first, then by name.
// Attention keeps those with a reason, or those without, and Query is part of a
// student's name.
type CourseStudents struct {
	Scope     access.Scope
	CourseID  string
	ClassID   string
	Query     string
	Attention *bool
	Page      int
	Limit     int
}

// StudentPage is the page CourseStudents answers.
type StudentPage struct {
	Items []domain.StudentProgress
	Page  paging.Page
}

type CourseStudentsHandler struct{ *support.Service }

func (h CourseStudentsHandler) Handle(ctx context.Context, q CourseStudents) (StudentPage, error) {
	number, size, offset := paging.Clamp(q.Page, q.Limit, defaultStudents, maxStudents)
	out := StudentPage{Page: paging.Page{Number: number, Size: size}}
	followed, err := h.Repo.Followed(ctx, q.Scope, domain.Follow{CourseID: q.CourseID, ClassID: q.ClassID, Query: q.Query})
	if err != nil {
		return out, err
	}
	students := followed.Standings(followed.Classes[0], h.Now())
	if q.Attention != nil {
		students = slices.DeleteFunc(students, func(s domain.StudentProgress) bool { return (s.Reason != "") != *q.Attention })
	}
	slices.SortStableFunc(students, func(a, b domain.StudentProgress) int {
		return cmp.Or(noReason(a)-noReason(b), b.Days-a.Days, strings.Compare(a.Student.Name, b.Student.Name))
	})
	out.Page.Total = len(students)
	out.Items = students[min(offset, len(students)):min(offset+size, len(students))]
	return out, nil
}

func noReason(s domain.StudentProgress) int {
	if s.Reason == "" {
		return 1
	}
	return 0
}
