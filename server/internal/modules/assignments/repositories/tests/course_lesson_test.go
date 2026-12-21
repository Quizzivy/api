//go:build integration

package repositories_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"quizzivy/internal/modules/assignments/domain"
	"quizzivy/internal/shared/access"
)

func (w *reachWorld) testLesson(t *testing.T, owner, version string) (course, lesson string) {
	t.Helper()
	course = w.id(t, `INSERT INTO app.courses (title, owner_id, created_by, updated_by) VALUES ('Khoá học', $1, $1, $1) RETURNING id::text`, owner)
	var last string
	for ordinal := range 2 {
		unit := w.id(t, `INSERT INTO app.course_units (course_id, ordinal, title, release_rule) VALUES ($1, $2, 'Chương', 'open') RETURNING id::text`, course, ordinal)
		last = w.id(t, `INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, test_id)
			 SELECT $1, 0, 'test', 'Bài', test_id FROM app.test_versions WHERE id = $2 RETURNING id::text`, unit, version)
	}
	return course, last
}

func TestACourseDecidesWhatItsAssignmentsHold(t *testing.T) {
	w := newReachWorld(t)
	ctx := context.Background()
	course, lesson := w.testLesson(t, w.a, w.versionA)
	in := input(w.versionA, []string{w.classB}, nil)
	in.OpensAt, in.ClosesAt, in.CourseLessonID = in.OpensAt.Truncate(time.Minute), in.ClosesAt.Truncate(time.Minute), lesson
	id := w.create(t, as(w.b, false), in)

	req := as(w.b, false)
	req.ID = id
	asTeacher := in
	asTeacher.CourseLessonID = ""
	for name, change := range map[string]func(*domain.WriteInput){
		"the version":       func(in *domain.WriteInput) { in.TestVersionID = w.versionB },
		"the opening":       func(in *domain.WriteInput) { in.OpensAt = in.OpensAt.Add(-time.Minute) },
		"the close":         func(in *domain.WriteInput) { in.ClosesAt = in.ClosesAt.Add(time.Minute) },
		"the mode":          func(in *domain.WriteInput) { in.Mode = "flexible" },
		"the duration":      func(in *domain.WriteInput) { in.DurationMin++ },
		"the attempts":      func(in *domain.WriteInput) { in.MaxAttempts++ },
		"the shuffling":     func(in *domain.WriteInput) { in.ShuffleQ = true },
		"a student by name": func(in *domain.WriteInput) { in.StudentIDs = []string{w.studentB} },
		"no class":          func(in *domain.WriteInput) { in.ClassIDs, in.StudentIDs = nil, []string{w.studentB} },
		"back to a draft":   func(in *domain.WriteInput) { in.Draft = true },
		"another lesson":    func(in *domain.WriteInput) { in.CourseLessonID, in.DurationMin = uuid.NewString(), 1 },
	} {
		changed := asTeacher
		change(&changed)
		if _, err := w.store.Update(ctx, req, changed); !errors.Is(err, domain.ErrManagedByCourse) {
			t.Errorf("a teacher changing %s: %v, want ErrManagedByCourse", name, err)
		}
	}

	asTeacher.StudentNote, asTeacher.StudentNoteSet = new(string), true
	*asTeacher.StudentNote = "Làm kỹ nhé"
	asTeacher.Integrity.RequireFullscreen = true
	saved, err := w.store.Update(ctx, req, asTeacher)
	if err != nil || saved.StudentNote == nil || !saved.Integrity.RequireFullscreen {
		t.Fatalf("the note and the integrity rules: %+v, %v", saved, err)
	}
	if want := (domain.CourseLesson{CourseID: course, CourseTitle: "Khoá học", LessonNo: 2}); saved.CourseLesson == nil || *saved.CourseLesson != want {
		t.Errorf("it delivers %+v, want %+v", saved.CourseLesson, want)
	}

	synced := in
	synced.ClosesAt = in.ClosesAt.AddDate(1, 0, 0)
	if saved, err = w.store.Update(ctx, req, synced); err != nil || !saved.ClosesAt.Equal(synced.ClosesAt) {
		t.Errorf("the course moving its close: %v, %v", saved.ClosesAt, err)
	}
	synced.ClassIDs, synced.CloseNow = nil, true
	if saved, err = w.store.Update(ctx, req, synced); err != nil || len(saved.Classes) != 0 || saved.ClosedAt == nil {
		t.Errorf("the course leaving the last class: %+v, %v", saved, err)
	}

	plain, err := w.store.Get(ctx, access.Scope{UserID: w.b}, w.mineB)
	if err != nil || plain.CourseLesson != nil {
		t.Errorf("an ordinary assignment delivers %+v, %v", plain.CourseLesson, err)
	}
}
