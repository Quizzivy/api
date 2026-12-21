package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	assignmentsapp "quizzivy/internal/modules/assignments/application"
	assignmentscmd "quizzivy/internal/modules/assignments/application/command"
	assignmentsquery "quizzivy/internal/modules/assignments/application/query"
	assignmentsdomain "quizzivy/internal/modules/assignments/domain"
	assignmentsrepo "quizzivy/internal/modules/assignments/repositories"
	coursesdomain "quizzivy/internal/modules/courses/domain"
	identitydomain "quizzivy/internal/modules/identity/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
)

// LessonAssignments implements the courses repository's Assignments with the
// assignments module's own handlers, in the course's transaction, so a lesson
// and its assignments change together or not at all.
type LessonAssignments struct {
	handlers func(tx pgx.Tx) *assignmentsapp.Application
}

// NewLessonAssignments builds the adapter over the assignments module's store.
func NewLessonAssignments() LessonAssignments {
	return LessonAssignments{handlers: func(tx pgx.Tx) *assignmentsapp.Application {
		return assignmentsapp.New(assignmentsrepo.NewPostgres(db.NewContext(tx)))
	}}
}

func defaultsOf(ctx context.Context, tx pgx.Tx, teacherID string) (identitydomain.AssignmentDefaults, error) {
	var stored []byte
	var defaults identitydomain.AssignmentDefaults
	if err := tx.QueryRow(ctx, `SELECT coalesce(preferences->'assignmentDefaults', '{}') FROM app.users WHERE id = $1::uuid`, teacherID).Scan(&stored); err != nil {
		return defaults, fmt.Errorf("lesson assignments: defaults: %w", err)
	}
	if err := json.Unmarshal(stored, &defaults); err != nil {
		return defaults, fmt.Errorf("lesson assignments: defaults: %w", err)
	}
	return defaults, nil
}

func onBehalf(w coursesdomain.Write, id string) assignmentsdomain.Request {
	return assignmentsdomain.Request{ID: id, ActorID: w.ID, All: true, IP: w.IP, UserAgent: w.UserAgent}
}

func orElse[T any](stored *T, otherwise T) T {
	if stored == nil {
		return otherwise
	}
	return *stored
}

// Give assigns the lesson's test for a year from this minute, under the
// teacher's own defaults and what the assignment form starts from elsewhere.
func (l LessonAssignments) Give(ctx context.Context, tx pgx.Tx, w coursesdomain.Write, delivery coursesdomain.Delivery) error {
	defaults, err := defaultsOf(ctx, tx, delivery.TeacherID)
	if err != nil {
		return err
	}
	opens := w.Now.Truncate(time.Minute)
	_, err = l.handlers(tx).Commands.Create.Handle(ctx, assignmentscmd.Create{Request: onBehalf(w, ""), Input: assignmentsdomain.WriteInput{
		TestVersionID: delivery.VersionID, ClassIDs: delivery.ClassIDs, CourseLessonID: delivery.LessonID, TeacherID: delivery.TeacherID,
		OpensAt: opens, ClosesAt: opens.Add(coursesdomain.AssignmentWindow), Now: w.Now,
		Mode: assignmentsdomain.Mode(orElse(defaults.Mode, "strict")), DurationMin: orElse(defaults.DurationMinutes, 45), MaxAttempts: 1,
		ShuffleQ: orElse(defaults.ShuffleQuestions, false),
		Review:   assignmentsdomain.Review{ShowScore: orElse(defaults.ShowScore, true), Release: assignmentsdomain.ReleaseOnSubmit},
		Integrity: assignmentsdomain.Integrity{
			RequireFullscreen: orElse(defaults.RequireFullscreen, false), BlockCopyPaste: orElse(defaults.BlockCopyPaste, true),
			OnLimitExceeded: "flag", MinAwayMs: 3000,
		},
	}})
	return err
}

// Target implements the courses repository's Assignments.
func (l LessonAssignments) Target(ctx context.Context, tx pgx.Tx, w coursesdomain.Write, id string, delivery coursesdomain.Delivery) error {
	app := l.handlers(tx)
	held, err := app.Queries.Get.Handle(ctx, assignmentsquery.Get{ID: id, Scope: access.Scope{All: true}})
	if err != nil {
		return err
	}
	if len(held.Classes) == 0 && len(delivery.ClassIDs) > 0 {
		opened, err := app.Commands.Reopen.Handle(ctx, assignmentscmd.Reopen{
			Request: onBehalf(w, id), ClosesAt: w.Now.Truncate(time.Minute).Add(coursesdomain.AssignmentWindow), Reason: "course", Now: w.Now,
		})
		switch {
		case err == nil:
			held = opened
		case !errors.Is(err, assignmentsdomain.ErrNotClosed):
			return err
		}
	}
	in := asStored(held, delivery.LessonID, w.Now)
	in.ClassIDs, in.CloseNow = delivery.ClassIDs, len(delivery.ClassIDs) == 0
	_, err = app.Commands.Update.Handle(ctx, assignmentscmd.Update{Request: onBehalf(w, id), Input: in})
	return err
}

// Release implements the courses repository's Assignments.
func (l LessonAssignments) Release(ctx context.Context, tx pgx.Tx, w coursesdomain.Write, id, lessonID string) error {
	app := l.handlers(tx)
	held, err := app.Queries.Get.Handle(ctx, assignmentsquery.Get{ID: id, Scope: access.Scope{All: true}})
	if err != nil || held.ClosedAt != nil {
		return err
	}
	in := asStored(held, lessonID, w.Now)
	in.CloseNow = true
	_, err = app.Commands.Update.Handle(ctx, assignmentscmd.Update{Request: onBehalf(w, id), Input: in})
	return err
}

// Lengthen implements the courses repository's Assignments.
func (l LessonAssignments) Lengthen(ctx context.Context, tx pgx.Tx, id string, by time.Duration, now time.Time) error {
	_, err := l.handlers(tx).Commands.Extend.Handle(ctx, assignmentscmd.Extend{
		Request: assignmentsdomain.Request{ID: id, All: true}, Minutes: int(by / time.Minute), Now: now,
	})
	return err
}

func asStored(held assignmentsdomain.Assignment, lessonID string, now time.Time) assignmentsdomain.WriteInput {
	in := assignmentsdomain.WriteInput{
		TestVersionID: held.TestVersionID, OpensAt: held.OpensAt, ClosesAt: held.ClosesAt, DurationMin: held.DurationMin, Mode: held.Mode,
		MaxAttempts: held.MaxAttempts, ShuffleQ: held.ShuffleQ, ShuffleO: held.ShuffleO, Review: held.Review, Integrity: held.Integrity,
		CourseLessonID: lessonID, Now: now,
	}
	for _, class := range held.Classes {
		in.ClassIDs = append(in.ClassIDs, class.ID)
	}
	return in
}
