package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
)

// Taken implements domain.Repository.
func (p *Postgres) Taken(ctx context.Context, studentID, lessonID string) (domain.Taken, error) {
	courseID, err := p.courseOfLesson(ctx, lessonID)
	if errors.Is(err, domain.ErrLessonNotFound) {
		return domain.Taken{}, nil
	}
	if err != nil {
		return domain.Taken{}, err
	}
	courses, err := p.studentCourses(ctx, studentID, &courseID)
	if err != nil || len(courses) == 0 {
		return domain.Taken{}, err
	}
	return courses[0].Taken, nil
}

func (p *Postgres) courseOfLesson(ctx context.Context, lessonID string) (courseID string, err error) {
	if err := p.QueryRow(ctx, `SELECT u.course_id::text FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
		 WHERE l.id = $1::uuid`, lessonID).Scan(&courseID); err != nil {
		return "", fmt.Errorf("courses: read the lesson's course: %w", notFoundAs(err, domain.ErrLessonNotFound))
	}
	return courseID, nil
}

// StudentCourses implements domain.Repository.
func (p *Postgres) StudentCourses(ctx context.Context, studentID string) ([]domain.StudentCourse, error) {
	return p.studentCourses(ctx, studentID, nil)
}

func (p *Postgres) studentCourses(ctx context.Context, studentID string, only *string) ([]domain.StudentCourse, error) {
	courses, err := db.QueryMany(ctx, p, `SELECT x.* FROM (
		  SELECT DISTINCT ON (k.id) k.id::text AS id, k.title, coalesce(k.level, '') AS level, c.id::text AS class_id, c.name AS class_name, `+personName+` AS teacher,
		         cc.starts_on, cc.assigned_at, cc.pace, cc.started_units, coalesce(s.time_zone, '') AS zone
		    FROM app.class_members m
		    JOIN app.users s ON s.id = m.user_id
		    JOIN app.classes c ON c.id = m.class_id AND c.archived_at IS NULL
		    JOIN app.users p ON p.id = c.teacher_id
		    JOIN app.course_classes cc ON cc.class_id = c.id
		    JOIN app.courses k ON k.id = cc.course_id AND k.status = 'published' AND k.deleted_at IS NULL
		   WHERE m.user_id = $1::uuid AND ($2::uuid IS NULL OR k.id = $2::uuid)
		   ORDER BY k.id, cc.starts_on, cc.assigned_at, c.id) x ORDER BY x.title, x.id`, []any{studentID, only},
		func(rows pgx.Rows) (domain.StudentCourse, error) {
			var course domain.StudentCourse
			var taking domain.Taking
			var starts time.Time
			var zone string
			err := rows.Scan(&course.ID, &course.Title, &course.Level, &course.Class.ID, &course.Class.Name, &course.Teacher,
				&starts, &taking.AssignedAt, &taking.Pace, &taking.StartedUnits, &zone)
			taking.StartsOn, taking.Zone = domain.DateOf(starts), domain.ZoneOf(zone)
			course.Taking = &taking
			return course, err
		})
	if err != nil {
		return nil, fmt.Errorf("courses: read the student's courses: %w", err)
	}
	ids := make([]string, len(courses))
	for i, course := range courses {
		ids[i] = course.ID
	}
	outlines, err := outlinesOf(ctx, p, ids)
	if err != nil {
		return nil, err
	}
	finished, err := finishedBy(ctx, p, []string{studentID}, ids)
	if err != nil {
		return nil, err
	}
	for i := range courses {
		courses[i].Units, courses[i].Taking.Finished = outlines[courses[i].ID], finished[studentID]
	}
	return courses, nil
}

// StudentCourse implements domain.Repository.
func (p *Postgres) StudentCourse(ctx context.Context, studentID, courseID string) (domain.StudentCourse, error) {
	courses, err := p.studentCourses(ctx, studentID, &courseID)
	if err != nil {
		return domain.StudentCourse{}, err
	}
	if len(courses) == 0 {
		return domain.StudentCourse{}, domain.ErrCourseNotFound
	}
	course := courses[0]
	units, err := unitsOf(ctx, p, courseID)
	if err != nil {
		return domain.StudentCourse{}, err
	}
	course.Lessons = map[string]domain.Lesson{}
	for _, unit := range units {
		for _, lesson := range unit.Lessons {
			if lesson.Status == domain.Published {
				course.Lessons[lesson.ID] = lesson
			}
		}
	}
	return course, nil
}

// StudentLesson implements domain.Repository.
func (p *Postgres) StudentLesson(ctx context.Context, studentID, lessonID string) (course domain.StudentCourse, lesson domain.Lesson, assignmentID string, err error) {
	courseID, err := p.courseOfLesson(ctx, lessonID)
	if err != nil {
		return course, lesson, "", err
	}
	courses, err := p.studentCourses(ctx, studentID, &courseID)
	if err != nil {
		return course, lesson, "", err
	}
	if len(courses) == 0 {
		return course, lesson, "", domain.ErrLessonNotFound
	}
	course = courses[0]
	if lesson, err = scanLesson(p.QueryRow(ctx, `SELECT `+lessonColumns("l.body")+lessonTables+`
		 WHERE l.id = $1::uuid AND l.status = 'published'`, lessonID)); err != nil {
		return course, lesson, "", fmt.Errorf("courses: student's lesson: %w", notFoundAs(err, domain.ErrLessonNotFound))
	}
	if lesson.Kind != domain.Test {
		return course, lesson, "", nil
	}
	err = p.QueryRow(ctx, `SELECT a.id::text FROM app.assignments a
		 WHERE a.course_lesson_id = $1::uuid AND a.published_at IS NOT NULL
		   AND EXISTS (SELECT 1 FROM app.assignment_classes ac JOIN app.class_members m ON m.class_id = ac.class_id AND m.user_id = $2::uuid WHERE ac.assignment_id = a.id)
		 ORDER BY EXISTS (SELECT 1 FROM app.attempts at WHERE at.assignment_id = a.id AND at.student_id = $2::uuid AND at.status <> 'voided') DESC,
		          EXISTS (SELECT 1 FROM app.assignment_classes ac WHERE ac.assignment_id = a.id AND ac.class_id = $3::uuid) DESC, a.id
		 LIMIT 1`, lessonID, studentID, course.Class.ID).Scan(&assignmentID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return course, lesson, "", fmt.Errorf("courses: the lesson's assignment: %w", err)
	}
	return course, lesson, assignmentID, nil
}

// CompleteLesson implements domain.Repository.
func (p *Postgres) CompleteLesson(ctx context.Context, studentID, lessonID string, at time.Time) error {
	if _, err := p.Exec(ctx, `INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at) VALUES ($1::uuid, $2::uuid, $3)
		 ON CONFLICT (lesson_id, student_id) DO NOTHING`, lessonID, studentID, at); err != nil {
		return fmt.Errorf("courses: complete lesson: %w", err)
	}
	return nil
}

// LessonsShowing implements domain.Repository.
func (p *Postgres) LessonsShowing(ctx context.Context, studentID, assetID string) ([]string, error) {
	lessons, err := db.QueryMany(ctx, p, `SELECT l.id::text FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
		 WHERE l.status = 'published'
		   AND (l.media_asset_id = $2::uuid
		        OR l.id IN (SELECT r.lesson_id FROM app.course_lesson_media_references r WHERE r.media_asset_id = $2::uuid)
		        OR l.word_list_id IN (SELECT w.list_id FROM app.words w JOIN app.word_lists wl ON wl.id = w.list_id AND wl.deleted_at IS NULL WHERE w.audio_asset_id = $2::uuid))
		   AND u.course_id IN (SELECT cc.course_id FROM app.course_classes cc JOIN app.class_members m ON m.class_id = cc.class_id AND m.user_id = $1::uuid)
		 ORDER BY l.id`, []any{studentID, assetID}, func(rows pgx.Rows) (id string, err error) { return id, rows.Scan(&id) })
	if err != nil {
		return nil, fmt.Errorf("courses: lessons that show a file: %w", err)
	}
	return lessons, nil
}

// handedIn is a paper of an attempt at that counts as handed in: one whose time
// has run out counts from that moment.
const handedIn = `(at.status IN ('submitted','timed_out','graded') OR (at.status = 'in_progress' AND at.deadline_at <= now()))`

// finishedWith is when a student first handed in a paper of each test lesson,
// on any assignment of it.
const finishedWith = `SELECT a.course_lesson_id AS lesson_id, at.student_id, min(coalesce(at.submitted_at, at.deadline_at)) AS at
		  FROM app.attempts at JOIN app.assignments a ON a.id = at.assignment_id
		 WHERE ` + handedIn

func finishedBy(ctx context.Context, q db.Querier, studentIDs, courseIDs []string) (map[string]map[string]time.Time, error) {
	rows, err := q.Query(ctx, `WITH lessons AS (
		  SELECT l.id FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id WHERE u.course_id = ANY($2::uuid[]))
		SELECT x.student_id::text, x.lesson_id::text, min(x.at) FROM (
		    SELECT p.student_id, p.lesson_id, p.completed_at AS at FROM app.lesson_progress p
		     WHERE p.student_id = ANY($1::uuid[]) AND p.lesson_id IN (SELECT id FROM lessons)
		     UNION ALL
		    SELECT h.student_id, h.lesson_id, h.at FROM (`+finishedWith+`
		       AND at.student_id = ANY($1::uuid[]) AND a.course_lesson_id IN (SELECT id FROM lessons) GROUP BY 1, 2) h
		  ) x GROUP BY x.student_id, x.lesson_id`, studentIDs, courseIDs)
	if err != nil {
		return nil, fmt.Errorf("courses: read finished lessons: %w", err)
	}
	finished := make(map[string]map[string]time.Time, len(studentIDs))
	var student, lesson string
	var at time.Time
	if _, err := pgx.ForEachRow(rows, []any{&student, &lesson, &at}, func() error {
		if finished[student] == nil {
			finished[student] = map[string]time.Time{}
		}
		finished[student][lesson] = at
		return nil
	}); err != nil {
		return nil, fmt.Errorf("courses: read finished lessons: %w", err)
	}
	return finished, nil
}

func outlinesOf(ctx context.Context, q db.Querier, courseIDs []string) (map[string][]domain.UnitOutline, error) {
	rows, err := q.Query(ctx, `SELECT u.course_id::text, u.id::text, u.title, u.release_rule, u.release_on, l.id::text, coalesce(l.title, ''), l.published_at
		  FROM app.course_units u LEFT JOIN app.course_lessons l ON l.unit_id = u.id AND l.status = 'published'
		 WHERE u.course_id = ANY($1::uuid[]) ORDER BY u.course_id, u.ordinal, l.ordinal`, courseIDs)
	if err != nil {
		return nil, fmt.Errorf("courses: read the outline: %w", err)
	}
	outlines := make(map[string][]domain.UnitOutline, len(courseIDs))
	var course, title string
	var unit domain.UnitOutline
	var on, published *time.Time
	var lesson *string
	if _, err := pgx.ForEachRow(rows, []any{&course, &unit.ID, &unit.Title, &unit.Rule, &on, &lesson, &title, &published}, func() error {
		units := outlines[course]
		if len(units) == 0 || units[len(units)-1].ID != unit.ID {
			next := domain.UnitOutline{ID: unit.ID, Title: unit.Title, Rule: unit.Rule}
			if on != nil {
				next.ReleaseOn = domain.DateOf(*on)
			}
			units = append(units, next)
		}
		if lesson != nil {
			last := &units[len(units)-1]
			last.Lessons = append(last.Lessons, domain.LessonOutline{ID: *lesson, Title: title, PublishedAt: *published})
		}
		outlines[course] = units
		return nil
	}); err != nil {
		return nil, fmt.Errorf("courses: read the outline: %w", err)
	}
	return outlines, nil
}
