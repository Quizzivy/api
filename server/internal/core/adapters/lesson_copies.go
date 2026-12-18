package adapters

import (
	"context"

	"github.com/jackc/pgx/v5"

	coursesdomain "quizzivy/internal/modules/courses/domain"
	testscmd "quizzivy/internal/modules/tests/application/command"
	testsdomain "quizzivy/internal/modules/tests/domain"
	vocabularycmd "quizzivy/internal/modules/vocabulary/application/command"
	vocabularydomain "quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/cqrs"
)

// LessonCopies implements the courses repository's Copies with the vocabulary
// and tests modules' own handlers, in the course's transaction, so a course is
// copied with what it uses or not at all.
type LessonCopies struct {
	Lists func(scoped db.Context) cqrs.CommandHandler[vocabularycmd.CopyList, vocabularydomain.List]
	Tests func(scoped db.Context) cqrs.CommandHandler[testscmd.Copy, testsdomain.Test]
}

// WordList implements the courses repository's Copies.
func (c LessonCopies) WordList(ctx context.Context, tx pgx.Tx, w coursesdomain.Write, id string) (string, error) {
	by := w.Actor
	by.Scope = access.Scope{All: true}
	list, err := c.Lists(db.NewContext(tx)).Handle(ctx, vocabularycmd.CopyList{By: by, ID: id})
	return list.ID, err
}

// Test implements the courses repository's Copies.
func (c LessonCopies) Test(ctx context.Context, tx pgx.Tx, w coursesdomain.Write, id string) (string, error) {
	test, err := c.Tests(db.NewContext(tx)).Handle(ctx, testscmd.Copy{Request: testsdomain.Request{
		ID: id, ActorID: w.ID, IP: w.IP, UserAgent: w.UserAgent, Scope: access.Scope{All: true},
	}})
	return test.ID, err
}
