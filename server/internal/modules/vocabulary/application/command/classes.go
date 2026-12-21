package command

import (
	"context"
	"slices"

	"quizzivy/internal/modules/vocabulary/application/internal/support"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
)

// AddClasses gives a list to classes the actor teaches, all with one setting.
type AddClasses struct {
	By       actor.Actor
	ListID   string
	ClassIDs []string
	Settings domain.ClassSettings
}

type AddClassesHandler struct{ *support.Service }

func (h AddClassesHandler) Handle(ctx context.Context, cmd AddClasses) ([]domain.ClassProgress, error) {
	classIDs := slices.Compact(slices.Sorted(slices.Values(cmd.ClassIDs)))
	return h.Repo.AddClasses(ctx, h.Write(cmd.By), cmd.ListID, classIDs, cmd.Settings)
}

// UpdateClass changes how one class practises a list.
type UpdateClass struct {
	By       actor.Actor
	ListID   string
	ClassID  string
	Settings domain.ClassSettings
}

type UpdateClassHandler struct{ *support.Service }

func (h UpdateClassHandler) Handle(ctx context.Context, cmd UpdateClass) (domain.ClassProgress, error) {
	return h.Repo.UpdateClass(ctx, h.Write(cmd.By), cmd.ListID, cmd.ClassID, cmd.Settings)
}

// RemoveClass takes a list away from one class.
type RemoveClass struct {
	By      actor.Actor
	ListID  string
	ClassID string
}

type RemoveClassHandler struct{ *support.Service }

func (h RemoveClassHandler) Handle(ctx context.Context, cmd RemoveClass) (cqrs.Nothing, error) {
	return cqrs.Nothing{}, h.Repo.RemoveClass(ctx, h.Write(cmd.By), cmd.ListID, cmd.ClassID)
}

// Review is a student's grade of a word, in a flashcards lesson when LessonID
// is set.
type Review struct {
	StudentID string
	WordID    string
	ReviewID  string
	LessonID  string
	Grade     domain.Grade
}

type ReviewHandler struct{ *support.Service }

func (h ReviewHandler) Handle(ctx context.Context, cmd Review) (domain.Scheduled, error) {
	listID := ""
	if cmd.LessonID != "" {
		var err error
		if listID, err = h.LessonList(ctx, cmd.StudentID, cmd.LessonID); err != nil {
			return domain.Scheduled{}, err
		}
	}
	return h.Repo.Review(ctx, domain.Graded{
		StudentID: cmd.StudentID, WordID: cmd.WordID, ReviewID: cmd.ReviewID, LessonID: cmd.LessonID, Grade: cmd.Grade, Now: h.Now(),
	}, listID)
}
