package domain

import (
	"maps"
	"slices"
	"time"
)

// LockedAfterLesson is why a lesson is locked in a unit that is open: one before
// it is not done. A lesson of a locked unit has the unit's reason.
const LockedAfterLesson LockReason = "after_lesson"

// Lock is what a student does, or waits for, before a lesson opens. LessonID is
// set only for LockedAfterLesson, AfterUnitNo only for LockedAfterUnit, and
// OpensOn only when a day alone opens the unit.
type Lock struct {
	Reason      LockReason
	UnitNo      int
	LessonID    string
	AfterUnitNo int
	OpensOn     Date
}

// UnitNos numbers the units as a student sees them: from 1, with 0 for a unit
// that has no published lesson and is not shown.
func UnitNos(units []UnitOutline) []int {
	nos := make([]int, len(units))
	no := 0
	for i := range units {
		if len(units[i].Lessons) > 0 {
			no++
			nos[i] = no
		}
	}
	return nos
}

// Locked is what keeps a lesson from the student at now, or nil when it is open.
func (t Taken) Locked(lessonID string, now time.Time) *Lock {
	i, j, ok := t.find(lessonID)
	if !ok || t.Taking == nil {
		return nil
	}
	unit := Release(t.Units, *t.Taking, now)[i]
	if unit.Lessons[j].State != LessonLocked {
		return nil
	}
	lock := &Lock{Reason: unit.Reason, UnitNo: UnitNos(t.Units)[i], OpensOn: unit.OpensOn}
	if unit.Reason == LockedAfterUnit {
		lock.AfterUnitNo = lock.UnitNo - 1
	}
	if unit.State == UnitLocked {
		return lock
	}
	lock.Reason = LockedAfterLesson
	for k, before := range unit.Lessons[:j] {
		if before.State != LessonDone {
			lock.LessonID = t.Units[i].Lessons[k].ID
			break
		}
	}
	return lock
}

// Attention is why a student of a course needs a look.
type Attention string

const (
	// NotStarted is no lesson done AttentionAfter days into the course.
	NotStarted Attention = "not_started"
	// Stuck is the same current lesson for AttentionAfter days.
	Stuck Attention = "stuck"
	// BehindPace is a current lesson in an earlier unit than the class's week.
	BehindPace Attention = "behind_pace"
)

// AttentionAfter is how many days a student may stand still.
const AttentionAfter = 3

// Standing is how a student stands with a course. LessonID and UnitNo name the
// current lesson and its unit, and are empty when there is none. Days is set
// with a Reason, and UnitsBehind only for BehindPace.
type Standing struct {
	Done, Total int
	LastDoneAt  time.Time
	LessonID    string
	LessonTitle string
	UnitNo      int
	Reason      Attention
	Days        int
	UnitsBehind int
}

// Stand answers how a student stands with a course at now. joined is when they
// came into the class, before which no day counts against them. Nobody needs a
// look before the class starts, or with every open lesson done.
func Stand(units []UnitOutline, taking Taking, joined, now time.Time) Standing {
	var s Standing
	released := Release(units, taking, now)
	current, since := -1, time.Time{}
	for i := range units {
		for j, lesson := range units[i].Lessons {
			s.Total++
			if done := taking.Finished[lesson.ID]; !done.IsZero() {
				s.Done++
				s.LastDoneAt = latest(s.LastDoneAt, done)
			}
			if state := released[i].Lessons[j]; state.State == LessonCurrent {
				current, s.LessonID, s.LessonTitle = i, lesson.ID, lesson.Title
				since = latest(state.OpenedAt, s.LastDoneAt)
			}
		}
	}
	if current < 0 {
		return s
	}
	s.UnitNo = UnitNos(units)[current]
	started := latest(taking.StartsOn.in(taking.Zone), taking.AssignedAt, joined)
	still := days(latest(since, joined), now, taking.Zone)
	switch behind := unitsBehind(units, released, taking, current, now); {
	case s.Done == 0 && days(started, now, taking.Zone) >= AttentionAfter:
		s.Reason, s.Days = NotStarted, days(started, now, taking.Zone)
	case s.Done > 0 && still >= AttentionAfter:
		s.Reason, s.Days = Stuck, still
	case behind > 0:
		s.Reason, s.Days, s.UnitsBehind = BehindPace, still, behind
	}
	return s
}

// unitsBehind counts the units between the current one and the class's week. One
// that waits for its own date, and those after it, are nobody's to reach yet.
func unitsBehind(units []UnitOutline, released []UnitRelease, taking Taking, current int, now time.Time) int {
	if taking.Pace != UnitPerWeek {
		return 0
	}
	behind := 0
	for i := current + 1; i < Started(taking.StartsOn, taking.Pace, len(units), DateOf(now.In(taking.Zone))); i++ {
		if released[i].Reason == LockedOnDate {
			break
		}
		if len(units[i].Lessons) > 0 {
			behind++
		}
	}
	return behind
}

// days counts the midnights in the zone between two moments.
func days(from, to time.Time, zone *time.Location) int {
	return int(DateOf(to.In(zone)).Time().Sub(DateOf(from.In(zone)).Time()).Hours() / 24)
}

// Follower is a student of a class that has a course.
type Follower struct {
	Student  Ref
	JoinedAt time.Time
	Taking   Taking
}

// FollowedClass is a class that has a course, with its active students.
type FollowedClass struct {
	CourseClass
	Archived bool
	Students []Follower
}

// Follow is what to read of a course's classes: all of them or ClassID alone,
// with every active student or those with Query in their name.
type Follow struct {
	CourseID string
	ClassID  string
	Query    string
}

// Followed is a course's published outline and the caller's classes on it.
type Followed struct {
	Units   []UnitOutline
	Classes []FollowedClass
}

// StudentProgress is how one student of a class stands with a course.
type StudentProgress struct {
	Student Ref
	Standing
}

// ClassProgress is how a class stands with a course. Completion is nil when there
// is no student or no lesson.
type ClassProgress struct {
	CourseClass
	Archived      bool
	Students      int
	Completion    *int
	NeedAttention int
}

// CourseProgress is ClassProgress over several classes. MostAt is the unit most
// students are in, and nil when none has a current lesson. Lessons is every
// lesson of the outline, in its order.
type CourseProgress struct {
	Students      int
	Completion    *int
	MostAt        *UnitAt
	LastDoneAt    time.Time
	NeedAttention int
	Lessons       []FinishedLesson
}

// FinishedLesson is a lesson and how many students have finished it.
type FinishedLesson struct {
	LessonID string
	Students int
}

// UnitAt names a unit as a student sees it.
type UnitAt struct {
	No    int
	Title string
}

// Standings is how each student of a class stands at now.
func (f Followed) Standings(class FollowedClass, now time.Time) []StudentProgress {
	out := make([]StudentProgress, len(class.Students))
	for i, student := range class.Students {
		out[i] = StudentProgress{Student: student.Student, Standing: Stand(f.Units, student.Taking, student.JoinedAt, now)}
	}
	return out
}

// Class is how a class stands at now. Nobody in an archived one needs a look:
// the course is not in their Learn.
func (f Followed) Class(class FollowedClass, now time.Time) ClassProgress {
	all := summarise(f.Units, f.Standings(class, now))
	out := ClassProgress{CourseClass: class.CourseClass, Archived: class.Archived, Students: all.Students, Completion: all.Completion, NeedAttention: all.NeedAttention}
	if class.Archived {
		out.NeedAttention = 0
	}
	return out
}

// Course is how the classes that are not archived stand together at now. A
// student of two counts once, with the class that starts the course first.
func (f Followed) Course(now time.Time) CourseProgress {
	first := map[string]Follower{}
	for _, class := range f.Classes {
		if class.Archived {
			continue
		}
		for _, student := range class.Students {
			if held, seen := first[student.Student.ID]; !seen || student.Taking.before(held.Taking) {
				first[student.Student.ID] = student
			}
		}
	}
	together := FollowedClass{Students: slices.Collect(maps.Values(first))}
	out := summarise(f.Units, f.Standings(together, now))
	out.Lessons = finishedLessons(f.Units, together.Students)
	return out
}

func finishedLessons(units []UnitOutline, students []Follower) []FinishedLesson {
	out := []FinishedLesson{}
	for _, unit := range units {
		for _, lesson := range unit.Lessons {
			done := FinishedLesson{LessonID: lesson.ID}
			for _, student := range students {
				if !student.Taking.Finished[lesson.ID].IsZero() {
					done.Students++
				}
			}
			out = append(out, done)
		}
	}
	return out
}

func (t Taking) before(other Taking) bool {
	if by := t.StartsOn.Time().Compare(other.StartsOn.Time()); by != 0 {
		return by < 0
	}
	return t.AssignedAt.Before(other.AssignedAt)
}

func summarise(units []UnitOutline, standings []StudentProgress) CourseProgress {
	out := CourseProgress{Students: len(standings)}
	done, lessons := 0, 0
	at := map[int]int{}
	for _, one := range standings {
		done, lessons = done+one.Done, one.Total
		out.LastDoneAt = latest(out.LastDoneAt, one.LastDoneAt)
		if one.Reason != "" {
			out.NeedAttention++
		}
		if one.UnitNo > 0 {
			at[one.UnitNo]++
		}
	}
	out.Completion = Completion(done, len(standings), lessons)
	for i, no := range UnitNos(units) {
		if no > 0 && at[no] > 0 && (out.MostAt == nil || at[no] > at[out.MostAt.No]) {
			out.MostAt = &UnitAt{No: no, Title: units[i].Title}
		}
	}
	return out
}
