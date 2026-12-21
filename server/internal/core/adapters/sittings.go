package adapters

import (
	"context"
	"errors"

	assignmentsquery "quizzivy/internal/modules/assignments/application/query"
	assignmentsdomain "quizzivy/internal/modules/assignments/domain"
	coursesquery "quizzivy/internal/modules/courses/application/query"
	coursesdomain "quizzivy/internal/modules/courses/domain"
	vocabularydomain "quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/cqrs"
)

// Sittings is the assignments module's StudentDetail query behind the courses
// module's Sittings port, so a lesson shows a score exactly when the
// assignment's own page does.
type Sittings struct {
	Query cqrs.QueryHandler[assignmentsquery.StudentDetail, assignmentsdomain.StudentDetail]
}

// Sitting implements the courses module's Sittings.
func (a Sittings) Sitting(ctx context.Context, studentID, assignmentID string) (coursesdomain.Sitting, error) {
	detail, err := a.Query.Handle(ctx, assignmentsquery.StudentDetail{ID: assignmentID, StudentID: studentID})
	if err != nil {
		return coursesdomain.Sitting{}, err
	}
	out := coursesdomain.Sitting{AssignmentID: assignmentID, Status: coursesdomain.SittingSubmitted}
	switch {
	case detail.HasLiveAttempt:
		out.Status = coursesdomain.SittingInProgress
	case detail.LastAttemptID == nil:
		out.Status = coursesdomain.SittingNotStarted
	case detail.Marked:
		out.Status = coursesdomain.SittingGraded
	}
	if score := detail.Score; score != nil {
		out.Score = &coursesdomain.Score{Earned: score.Earned, Total: score.Total, PendingManual: score.PendingManual, Band: score.Band}
	}
	return out, nil
}

// LessonLists is the courses module's LessonList query behind the vocabulary
// module's Lessons port. A lesson that is still locked is not found there: its
// own page says why.
type LessonLists struct {
	Query cqrs.QueryHandler[coursesquery.LessonList, string]
}

// ListOf implements the vocabulary module's Lessons.
func (a LessonLists) ListOf(ctx context.Context, studentID, lessonID string) (string, error) {
	listID, err := a.Query.Handle(ctx, coursesquery.LessonList{StudentID: studentID, LessonID: lessonID})
	var locked *coursesdomain.LockedError
	if errors.Is(err, coursesdomain.ErrLessonNotFound) || errors.As(err, &locked) {
		return "", vocabularydomain.ErrLessonNotFound
	}
	return listID, err
}

// LessonReach is the courses module's AssetReach query behind the media module's
// StudentReach port: a student plays and sees the files of the lessons open to
// them.
type LessonReach struct {
	Query cqrs.QueryHandler[coursesquery.AssetReach, bool]
}

// Reaches implements the media module's StudentReach.
func (a LessonReach) Reaches(ctx context.Context, studentID, assetID string) (bool, error) {
	return a.Query.Handle(ctx, coursesquery.AssetReach{StudentID: studentID, AssetID: assetID})
}
