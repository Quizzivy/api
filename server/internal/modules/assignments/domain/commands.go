package domain

import (
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/validation"
	"time"
	"unicode/utf8"
)

// ListInput selects a page of the assignments Scope reaches
// (visibility.AssignmentIDs), or every one under scope.all; a zero Scope
// matches nothing, and so does a class of ClassIDs the scope does not teach
// unless EveryTarget is set.
type ListInput struct {
	Status *Status
	// ClassIDs narrows the list to assignments that target any of the classes (G-12).
	ClassIDs []string
	// Query keeps the assignments whose test title, or the name of a target
	// class the scope reaches, contains it, ignoring case and accents.
	Query string
	Page  int
	Limit int
	Scope access.Scope
	// EveryTarget lifts the reach from the targets and leaves it on the rows,
	// for a caller who holds scope.all and lists their own: a row names and
	// counts all its classes and students, and ClassIDs match any class.
	EveryTarget bool
}

// Request is the actor behind a write, for the audit row and for reach. A
// write touches only assignments ActorID reaches, and names only versions of
// tests ActorID owns, classes ActorID teaches and students ActorID reaches,
// unless All, the actor's scope.all, is set; anything else answers exactly as
// a missing id does.
type Request struct {
	ID        string
	ActorID   string
	All       bool
	IP        string
	UserAgent string
}

// Scope is the scope the request reads and writes under: ActorID's own, or
// everyone's with All.
func (r Request) Scope() access.Scope {
	return access.Scope{UserID: r.ActorID, All: r.All}
}

type WriteInput struct {
	TestVersionID string
	ClassIDs      []string
	StudentIDs    []string
	OpensAt       time.Time
	ClosesAt      time.Time
	DurationMin   int
	// Mode is the mode the request named, or empty: a create stores strict
	// and an update keeps the stored mode.
	Mode Mode
	// Gradebook is the category and weight the request named, or nil: a
	// create stores DefaultGradebook and an update keeps the stored values.
	// It is outside the "Test & timing" lock (DG-65), so it is never refused
	// for an open assignment.
	Gradebook   *Gradebook
	MaxAttempts int
	ShuffleQ    bool
	ShuffleO    bool
	Review      Review
	Integrity   Integrity
	CloseNow    bool
	// ReleaseSet, ClassAverageSet and StudentNoteSet say that the request
	// named the field. A create takes Review and StudentNote as they stand; an
	// update keeps the stored value of a field it did not name.
	ReleaseSet      bool
	ClassAverageSet bool
	StudentNote     *string
	StudentNoteSet  bool
	// CourseLessonID is the course lesson the assignment delivers, or empty. Only
	// the course's own sync sets it, never a request: with it a create links the
	// lesson, and an update may change what ErrManagedByCourse refuses a teacher.
	// The version is then the course owner's test, whoever teaches the classes.
	CourseLessonID string
	// TeacherID is whose assignment a create makes when that is not the actor's
	// own: a lesson its course's owner publishes reaches every teacher who gave
	// the course to a class. Empty for a request.
	TeacherID string
	// Draft withholds it from students.
	Draft bool
	Now   time.Time
}

// validateGradebook adds the gradebook's fields to fields when the request
// named a gradebook that is not valid (T-R9.1).
func (in WriteInput) validateGradebook(fields *ValidationError) {
	if in.Gradebook == nil {
		return
	}
	if !in.Gradebook.Category.Valid() {
		fields.AddIn("gradebook.category", "Loại bài trong Sổ điểm không hợp lệ.", "The gradebook category is not valid.")
	}
	if in.Gradebook.Weight < 0 || in.Gradebook.Weight > MaxGradebookWeight {
		fields.AddIn("gradebook.weight", "Trọng số phải từ 0 đến 100.", "The weight must be between 0 and 100.")
	}
}

func (in WriteInput) Validate() error {
	fields := &ValidationError{}

	if !in.ClosesAt.After(in.OpensAt) {
		fields.AddIn("window.closesAt", "Thời điểm đóng phải sau thời điểm mở.", "The closing time must be after the opening time.")
	}

	if in.CloseNow && in.OpensAt.After(in.Now) {
		fields.AddIn("closeNow", "Không thể đóng ngay khi thời điểm mở còn ở phía trước.", "The assignment cannot be closed now while its opening time is still ahead.")
	}

	if in.Mode != "" && !in.Mode.Valid() {
		fields.AddIn("mode", "Chế độ bài giao không hợp lệ.", "The assignment mode is not valid.")
	}

	in.validateGradebook(fields)

	if !in.Review.Release.Valid() {
		fields.AddIn("review.release", "Thời điểm công bố kết quả không hợp lệ.", "The time results are released is not valid.")
	}

	if in.StudentNote != nil && utf8.RuneCountInString(*in.StudentNote) > MaxStudentNote {
		fields.AddIn("studentNote", "Ghi chú cho học viên tối đa 500 ký tự.", "The note for students can have at most 500 characters.")
	}

	left := in.CourseLessonID != "" && in.CloseNow
	if !in.Draft && !left && len(in.ClassIDs) == 0 && len(in.StudentIDs) == 0 {
		fields.AddIn("targets", "Chọn ít nhất một lớp hoặc một học viên.", "Choose at least one class or one student.")
	}

	if err := fields.OrNil(); err != nil {
		return err
	}
	return nil
}

type (
	FieldError      = validation.Field
	ValidationError = validation.Error
)
