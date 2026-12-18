package domain

// Delivery is a test lesson as one teacher's classes sit it: one assignment for
// the teacher's classes that have the course. VersionID is the test's current
// version.
type Delivery struct {
	LessonID  string
	TeacherID string
	VersionID string
	ClassIDs  []string
}
