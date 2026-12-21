package adapters

import (
	"context"
	"errors"

	coursesquery "quizzivy/internal/modules/courses/application/query"
	coursesdomain "quizzivy/internal/modules/courses/domain"
	questionsquery "quizzivy/internal/modules/questions/application/query"
	questionsdomain "quizzivy/internal/modules/questions/domain"
	sharingdomain "quizzivy/internal/modules/sharing/domain"
	testsquery "quizzivy/internal/modules/tests/application/query"
	testsdomain "quizzivy/internal/modules/tests/domain"
	vocabularyquery "quizzivy/internal/modules/vocabulary/application/query"
	vocabularydomain "quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
)

// SharedContent is a read of each module with something to share behind the
// sharing module's Content port: each resolves its own kind under its own
// module's read rule, so a grant names only what the caller may read there.
type SharedContent struct {
	Tests     cqrs.QueryHandler[testsquery.Ownership, testsdomain.Ownership]
	Sets      cqrs.QueryHandler[questionsquery.GetSet, questionsdomain.QuestionSet]
	WordLists cqrs.QueryHandler[vocabularyquery.GetList, vocabularydomain.List]
	Courses   cqrs.QueryHandler[coursesquery.Course, coursesdomain.Course]
}

// Resource resolves the live content id of kind, as scope reads it.
func (c SharedContent) Resource(ctx context.Context, scope access.Scope, kind sharingdomain.Kind, id string) (sharingdomain.Resource, error) {
	switch kind {
	case sharingdomain.KindTest:
		return resolve(ctx, c.Tests, testsquery.Ownership{ID: id, Scope: scope}, testsdomain.ErrNotFound, func(test testsdomain.Ownership) sharingdomain.Resource {
			return sharingdomain.Resource{Kind: kind, ID: test.TestID, Name: test.Title, OwnerID: test.OwnerID}
		})
	case sharingdomain.KindQuestionSet:
		return resolve(ctx, c.Sets, questionsquery.GetSet{Scope: scope, ID: id}, questionsdomain.ErrSetNotFound, func(set questionsdomain.QuestionSet) sharingdomain.Resource {
			return sharingdomain.Resource{Kind: kind, ID: set.ID, Name: set.Name, OwnerID: set.OwnerID}
		})
	case sharingdomain.KindWordList:
		return resolve(ctx, c.WordLists, vocabularyquery.GetList{Scope: scope, ID: id}, vocabularydomain.ErrListNotFound, func(list vocabularydomain.List) sharingdomain.Resource {
			return sharingdomain.Resource{Kind: kind, ID: list.ID, Name: list.Name, OwnerID: list.OwnerID}
		})
	case sharingdomain.KindCourse:
		return resolve(ctx, c.Courses, coursesquery.Course{Scope: scope, ID: id}, coursesdomain.ErrCourseNotFound, func(course coursesdomain.Course) sharingdomain.Resource {
			return sharingdomain.Resource{Kind: kind, ID: course.ID, Name: course.Title, OwnerID: course.OwnerID}
		})
	}
	return sharingdomain.Resource{}, sharingdomain.ErrNotFound
}

func resolve[Q, R any](ctx context.Context, read cqrs.QueryHandler[Q, R], query Q, missing error, named func(R) sharingdomain.Resource) (sharingdomain.Resource, error) {
	if read == nil {
		return sharingdomain.Resource{}, sharingdomain.ErrNotFound
	}
	found, err := read.Handle(ctx, query)
	if errors.Is(err, missing) {
		return sharingdomain.Resource{}, sharingdomain.ErrNotFound
	}
	if err != nil {
		return sharingdomain.Resource{}, err
	}
	return named(found), nil
}
