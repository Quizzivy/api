package adapters

import (
	"context"
	assignmentscmd "quizzivy/internal/modules/assignments/application/command"
	classescmd "quizzivy/internal/modules/classes/application/command"
	coursescmd "quizzivy/internal/modules/courses/application/command"
	identitydomain "quizzivy/internal/modules/identity/domain"
	identityrepo "quizzivy/internal/modules/identity/repositories"
	mediacmd "quizzivy/internal/modules/media/application/command"
	questionscmd "quizzivy/internal/modules/questions/application/command"
	questionsdomain "quizzivy/internal/modules/questions/domain"
	sharingcmd "quizzivy/internal/modules/sharing/application/command"
	sharingdomain "quizzivy/internal/modules/sharing/domain"
	testscmd "quizzivy/internal/modules/tests/application/command"
	testsdomain "quizzivy/internal/modules/tests/domain"
	vocabularycmd "quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/cqrs"

	"github.com/jackc/pgx/v5"
)

// ContentMovers are the owning modules' transfers, each bound to the
// transaction a ContentTransfer opens.
type ContentMovers struct {
	Ledger      identitydomain.TransferLedger
	Classes     cqrs.CommandHandler[classescmd.TransferOwnership, int]
	Courses     cqrs.CommandHandler[coursescmd.TransferOwnership, int]
	WordLists   cqrs.CommandHandler[vocabularycmd.TransferOwnership, int]
	Tests       cqrs.CommandHandler[testscmd.TransferOwnership, testsdomain.Transferred]
	Questions   cqrs.CommandHandler[questionscmd.TransferOwnership, questionsdomain.Transferred]
	Media       cqrs.CommandHandler[mediacmd.TransferOwnership, int]
	Assignments cqrs.CommandHandler[assignmentscmd.TransferOwnership, int]
	Shares      cqrs.CommandHandler[sharingcmd.TransferOwnership, int]
}

// ContentTransfer implements the identity module's ContentMover: it locks both
// accounts through the ledger, moves classes, courses, word lists, tests and
// question groups, question sets and questions, media and assignments in that
// order, deletes the grants whose grantee now owns what they name, and records
// the audit row, all in one transaction, so a failure at any step moves nothing.
// A lesson being saved locks its course, its list or test and its files in the
// same order. The other grants to the moved tests and sets follow them
// unwritten: a grant stores no owner.
type ContentTransfer struct {
	DB     db.Context
	Movers func(db.Context) ContentMovers
}

// Move implements the identity module's ContentMover.
func (c ContentTransfer) Move(ctx context.Context, req identitydomain.WriteRequest, in identitydomain.ContentTransfer) (identitydomain.TransferredContent, error) {
	var out identitydomain.TransferredContent
	err := c.DB.InTx(ctx, "transfer user content", func(tx pgx.Tx) error {
		m := c.Movers(db.NewContext(tx))
		if err := m.Ledger.LockTransfer(ctx, in); err != nil {
			return err
		}
		moved, err := m.move(ctx, req, in)
		if err != nil {
			return err
		}
		left, err := m.Ledger.RecordTransfer(ctx, req, in, moved)
		if err != nil {
			return err
		}
		out = identitydomain.TransferredContent{Moved: moved, LeftBehind: left}
		return nil
	})
	if err != nil {
		return identitydomain.TransferredContent{}, identityrepo.Contended(err)
	}
	return out, nil
}

func (m ContentMovers) move(ctx context.Context, req identitydomain.WriteRequest, in identitydomain.ContentTransfer) (identitydomain.MovedContent, error) {
	from, to := in.FromID, in.ToID
	var moved identitydomain.MovedContent
	var err error
	if moved.Classes, err = m.Classes.Handle(ctx, classescmd.TransferOwnership{From: from, To: to}); err != nil {
		return moved, err
	}
	if moved.Courses, err = m.Courses.Handle(ctx, coursescmd.TransferOwnership{From: from, To: to}); err != nil {
		return moved, err
	}
	if moved.WordLists, err = m.WordLists.Handle(ctx, vocabularycmd.TransferOwnership{From: from, To: to}); err != nil {
		return moved, err
	}
	tests, err := m.Tests.Handle(ctx, testscmd.TransferOwnership{From: from, To: to})
	if err != nil {
		return moved, err
	}
	moved.Tests, moved.QuestionGroups = tests.Tests, tests.Groups
	questions, err := m.Questions.Handle(ctx, questionscmd.TransferOwnership{From: from, To: to})
	if err != nil {
		return moved, err
	}
	moved.Questions, moved.QuestionSets = questions.Questions, questions.Sets
	if moved.Media, err = m.Media.Handle(ctx, mediacmd.TransferOwnership{From: from, To: to}); err != nil {
		return moved, err
	}
	if moved.Assignments, err = m.Assignments.Handle(ctx, assignmentscmd.TransferOwnership{From: from, To: to}); err != nil {
		return moved, err
	}
	_, err = m.Shares.Handle(ctx, sharingcmd.TransferOwnership{To: to, Write: sharingdomain.Write{
		ActorID: req.ActorID, All: req.All, Now: in.Now, IP: req.IP, UserAgent: req.UserAgent,
	}})
	return moved, err
}
