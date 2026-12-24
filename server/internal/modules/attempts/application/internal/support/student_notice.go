package support

import (
	"context"
	"errors"

	"quizzivy/internal/modules/attempts/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/cqrs"
)

// StudentNotice is what a student is told of what a teacher did to one of their
// attempts. ok is false when there is nothing to tell them.
type StudentNotice func(attemptID string, brief domain.StudentBriefing) (n notificationscommand.Notify, ok bool)

// TellStudent tells the student of attemptID what actorID did to it, after it
// has committed, under the budget cqrs.Announce gives it. Nothing it does fails
// the caller. None of these notices names the reason the teacher gave.
func (a *Announcer) TellStudent(ctx context.Context, attemptID, actorID string, notice StudentNotice) {
	if a == nil {
		return
	}
	cqrs.Announce(ctx, a.Notifier, a.Logger, "student's attempt", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		brief, err := a.Briefs.StudentBriefing(ctx, attemptID, actorID, a.Now())
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		n, ok := notice(attemptID, brief)
		if !ok {
			return nil, nil
		}
		return []notificationscommand.Notify{n}, nil
	})
}

// MoreTime tells a student they were given minutes more on their attempt.
func MoreTime(minutes int) StudentNotice {
	return func(attemptID string, brief domain.StudentBriefing) (notificationscommand.Notify, bool) {
		return onTest(attemptID, brief, notificationsdomain.MoreTimeKey(attemptID), notificationsdomain.Renew,
			notificationsdomain.MoreTime{Title: brief.Title, Minutes: minutes, TeacherName: brief.TeacherName}), true
	}
}

// Reset tells a student they may take the test again. Once the assignment has
// closed for them they may not, and are told that the attempt no longer counts.
func Reset(attemptID string, brief domain.StudentBriefing) (notificationscommand.Notify, bool) {
	if !brief.Open {
		return Voided(attemptID, brief)
	}
	return onTest(attemptID, brief, notificationsdomain.ResetKey(attemptID), notificationsdomain.Replace,
		notificationsdomain.Reset{Title: brief.Title, TeacherName: brief.TeacherName}), true
}

// Voided tells a student that their attempt no longer counts.
func Voided(attemptID string, brief domain.StudentBriefing) (notificationscommand.Notify, bool) {
	return onTest(attemptID, brief, notificationsdomain.VoidedKey(attemptID), notificationsdomain.Replace,
		notificationsdomain.Voided{Title: brief.Title, TeacherName: brief.TeacherName}), true
}

// MarkChanged tells a student whose paper was graded already that its score went
// from before to after, while the review policy shows it to them.
func MarkChanged(before float64, after domain.Score) StudentNotice {
	return func(attemptID string, brief domain.StudentBriefing) (notificationscommand.Notify, bool) {
		if !brief.ShowsResult {
			return notificationscommand.Notify{}, false
		}
		n := onTest(attemptID, brief, notificationsdomain.MarkChangedKey(attemptID), notificationsdomain.Since, notificationsdomain.MarkChanged{
			Title: brief.Title, PreviousScore: before, Score: after.Earned, MaxScore: after.Total, TeacherName: brief.TeacherName,
		})
		n.Target = &notificationsdomain.Target{Route: notificationsdomain.RouteResult, AttemptID: attemptID, AssignmentID: brief.AssignmentID}
		return n, true
	}
}

// onTest is a notice that opens the assignment as the student sees it.
func onTest(attemptID string, brief domain.StudentBriefing, key string, merge notificationsdomain.Merge, params notificationsdomain.Params) notificationscommand.Notify {
	return notificationscommand.Notify{
		UserID:    brief.StudentID,
		Kind:      params.Kind(),
		Params:    params,
		Target:    &notificationsdomain.Target{Route: notificationsdomain.RouteStudentAssignment, AssignmentID: brief.AssignmentID},
		DedupeKey: key,
		Merge:     merge,
		AttemptID: attemptID,
	}
}
