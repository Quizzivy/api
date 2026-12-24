// Package support is what the courses module's handlers share.
package support

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"quizzivy/internal/modules/courses/application/ports"
	"quizzivy/internal/modules/courses/domain"
	notificationscommand "quizzivy/internal/modules/notifications/application/command"
	notificationsdomain "quizzivy/internal/modules/notifications/domain"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/cqrs"
	"quizzivy/internal/shared/opt"
)

// Service carries the store, the media library and the clock.
type Service struct {
	Repo  domain.Repository
	Files ports.Files
	// Sittings is nil where no test can be sat, and a test lesson then shows none.
	Sittings ports.Sittings
	// Notifier is nil where nobody is told that their class got a course.
	Notifier ports.Notifier
	Logger   *slog.Logger
	Now      func() time.Time
}

// Write is by's change, now.
func (s *Service) Write(by actor.Actor) domain.Write { return domain.Write{Actor: by, Now: s.Now()} }

// TellGiven tells the students of those of classIDs that w gave the course to,
// once it has committed. A failure is logged and never returned.
func (s *Service) TellGiven(ctx context.Context, w domain.Write, courseID string, classIDs []string) {
	cqrs.Announce(ctx, s.Notifier, s.Logger, "course given", func(ctx context.Context) ([]notificationscommand.Notify, error) {
		given, err := s.Repo.Given(ctx, w, courseID, classIDs)
		out := make([]notificationscommand.Notify, len(given.Students))
		for i, student := range given.Students {
			out[i] = notificationscommand.Notify{
				UserID:    student.StudentID,
				Kind:      notificationsdomain.CourseAssigned,
				Params:    notificationsdomain.CourseGiven{Name: given.Title, ClassName: student.ClassName, TeacherName: given.TeacherName},
				Target:    &notificationsdomain.Target{Route: notificationsdomain.RouteCourse, CourseID: courseID},
				DedupeKey: notificationsdomain.CourseGivenKey(courseID),
				Merge:     notificationsdomain.Renew,
			}
		}
		return out, err
	})
}

// CheckFiles refuses a change that names a file by may not read.
func (s *Service) CheckFiles(ctx context.Context, by actor.Actor, change domain.LessonChange) error {
	var ids []string
	media := opt.Deref(change.MediaID)
	if media != "" {
		ids = append(ids, media)
	}
	for _, asset := range change.Assets {
		ids = append(ids, asset.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	kinds, err := s.Files.Kinds(ctx, by.Scope, ids)
	if err != nil {
		return fmt.Errorf("courses: files: %w", err)
	}
	if _, readable := kinds[media]; media != "" && !readable {
		return domain.FileNotFound("mediaAssetId")
	}
	for _, asset := range change.Assets {
		if kinds[asset.ID] != asset.Kind {
			return domain.FileNotFound("body")
		}
	}
	return nil
}

// OpenLesson is a published lesson of the student's, with its course and, for a
// test lesson, its assignment. It is a domain.LockedError while the lesson is
// not open to them.
func (s *Service) OpenLesson(ctx context.Context, studentID, lessonID string) (domain.StudentCourse, domain.Lesson, string, error) {
	course, lesson, assignmentID, err := s.Repo.StudentLesson(ctx, studentID, lessonID)
	if err != nil {
		return course, lesson, "", err
	}
	if lock := course.Locked(lessonID, s.Now()); lock != nil {
		return course, domain.Lesson{}, "", course.Refusal(*lock)
	}
	return course, lesson, assignmentID, nil
}
