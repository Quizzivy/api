package repositories

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/courses/domain"
	"quizzivy/internal/platform/db"
	"quizzivy/internal/shared/access"
	"quizzivy/internal/shared/opt"
	"quizzivy/internal/shared/paging"
	"quizzivy/internal/shared/visibility"
)

const (
	defaultCourses = 24
	maxPageSize    = 100
)

func courseColumns(all, user int) string {
	return `k.id::text, k.owner_id::text, ` + personName + `, k.title, coalesce(k.level, ''), coalesce(k.description, ''), k.status,
	       ` + visibility.CourseAccess("k", all, user) + `,
	       CASE WHEN ` + visibility.CourseAccess("k", all, user) + ` = 'owner' THEN (SELECT count(*) FROM app.content_shares g WHERE g.course_id = k.id) ELSE 0 END,
	       k.created_at, k.updated_at`
}

const coursesWithOwner = ` FROM app.courses k JOIN app.users p ON p.id = k.owner_id`

func courseTargets(course *domain.Course) []any {
	return []any{&course.ID, &course.OwnerID, &course.OwnerName, &course.Title, &course.Level, &course.Description, &course.Status,
		&course.Access, &course.SharedWith, &course.CreatedAt, &course.UpdatedAt}
}

func classesWith(course string, user int) string {
	return fmt.Sprintf(`app.course_classes cc
	  JOIN app.classes c ON c.id = cc.class_id AND c.archived_at IS NULL AND c.id IN %s AND cc.course_id = %s`,
		visibility.TaughtClassIDs(user), course)
}

func takers(course string, user int) string {
	return `(SELECT DISTINCT u.id FROM ` + classesWith(course, user) + `
	  JOIN app.class_members m ON m.class_id = c.id
	  JOIN app.users u ON u.id = m.user_id AND u.disabled_at IS NULL AND ` + visibility.StudentLike("u") + `)`
}

// Courses returns a page of the caller's own live courses, most recently changed
// first.
func (p *Postgres) Courses(ctx context.Context, filter domain.CourseFilter) ([]domain.CourseCard, domain.Counts, paging.Page, error) {
	number, size, offset := paging.Clamp(filter.Page, filter.Limit, defaultCourses, maxPageSize)
	page := paging.Page{Number: number, Size: size}
	var counts domain.Counts
	owned := ` WHERE k.owner_id = $1::uuid AND k.deleted_at IS NULL AND ($2 = '' OR ` + matches("k.title", 2) + `)`
	args := []any{opt.String(filter.UserID), db.EscapeLike(filter.Query)}
	if err := p.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE k.status = 'published'), count(*) FILTER (WHERE k.status = 'draft')
		  FROM app.courses k`+owned, args...).Scan(&counts.All, &counts.Published, &counts.Draft); err != nil {
		return nil, counts, page, fmt.Errorf("courses: count: %w", err)
	}
	page.Total = map[domain.Status]int{"": counts.All, domain.Published: counts.Published, domain.Draft: counts.Draft}[filter.Status]
	cards, err := db.QueryMany(ctx, p, `SELECT `+courseColumns(6, 1)+`,
		       (SELECT count(*) FROM app.course_units u WHERE u.course_id = k.id),
		       (SELECT count(*) FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id WHERE u.course_id = k.id)`+
		coursesWithOwner+owned+` AND ($3 = '' OR k.status = $3) ORDER BY k.updated_at DESC, k.id DESC LIMIT $4 OFFSET $5`,
		append(args, string(filter.Status), size, offset, false), func(rows pgx.Rows) (domain.CourseCard, error) {
			var card domain.CourseCard
			return card, rows.Scan(append(courseTargets(&card.Course), &card.UnitCount, &card.LessonCount)...)
		})
	if err != nil {
		return nil, counts, page, fmt.Errorf("courses: list: %w", err)
	}
	return cards, counts, page, p.fillCards(ctx, filter, cards)
}

func (p *Postgres) fillCards(ctx context.Context, filter domain.CourseFilter, cards []domain.CourseCard) error {
	ids := make([]string, len(cards))
	at := make(map[string]*domain.CourseCard, len(cards))
	for i := range cards {
		ids[i] = cards[i].ID
		at[cards[i].ID] = &cards[i]
	}
	var course string
	var class domain.Ref
	rows, err := p.Query(ctx, `SELECT cc.course_id::text, c.id::text, c.name FROM `+classesWith("cc.course_id", 1)+`
		 WHERE cc.course_id = ANY($2::uuid[]) ORDER BY c.name, c.id`, filter.UserID, ids)
	if err != nil {
		return fmt.Errorf("courses: classes: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&course, &class.ID, &class.Name}, func() error {
		at[course].Classes = append(at[course].Classes, class)
		return nil
	}); err != nil {
		return fmt.Errorf("courses: classes: %w", err)
	}
	if !filter.Figures {
		return nil
	}
	const lessons = `app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id AND u.course_id = k.id AND l.status = 'published'`
	var students, published, done int
	rows, err = p.Query(ctx, `SELECT k.id::text, (SELECT count(*) FROM `+takers("k.id", 1)+` s), (SELECT count(*) FROM `+lessons+`),
		       (SELECT count(*) FROM `+lessons+` CROSS JOIN `+takers("k.id", 1)+` s
		         WHERE EXISTS (SELECT 1 FROM app.lesson_progress g WHERE g.lesson_id = l.id AND g.student_id = s.id)
		            OR EXISTS (SELECT 1 FROM app.assignments a JOIN app.attempts at ON at.assignment_id = a.id AND at.student_id = s.id
		                        WHERE a.course_lesson_id = l.id AND `+handedIn+`))
		  FROM unnest($2::uuid[]) k(id)`, filter.UserID, ids)
	if err != nil {
		return fmt.Errorf("courses: completion: %w", err)
	}
	if _, err := pgx.ForEachRow(rows, []any{&course, &students, &published, &done}, func() error {
		at[course].Completion = domain.Completion(done, students, published)
		return nil
	}); err != nil {
		return fmt.Errorf("courses: completion: %w", err)
	}
	return nil
}

// Course returns a live course the scope can read, with its units and lessons.
func (p *Postgres) Course(ctx context.Context, scope access.Scope, id string) (domain.Course, error) {
	return getCourse(ctx, p, scope, id)
}

func getCourse(ctx context.Context, q db.Querier, scope access.Scope, id string) (domain.Course, error) {
	var course domain.Course
	if err := q.QueryRow(ctx, `SELECT `+courseColumns(2, 3)+coursesWithOwner+` WHERE k.id = $1::uuid AND k.deleted_at IS NULL
		 AND `+visibility.CourseAccess("k", 2, 3)+` IS NOT NULL`, id, scope.All, opt.String(scope.UserID)).
		Scan(courseTargets(&course)...); err != nil {
		return domain.Course{}, fmt.Errorf("courses: course: %w", notFoundAs(err, domain.ErrCourseNotFound))
	}
	var err error
	if course.Units, err = unitsOf(ctx, q, id); err != nil {
		return domain.Course{}, err
	}
	return course, nil
}

func unitsOf(ctx context.Context, q db.Querier, courseID string) ([]domain.Unit, error) {
	units, err := db.QueryMany(ctx, q, `SELECT `+unitColumns+` FROM app.course_units u WHERE u.course_id = $1::uuid ORDER BY u.ordinal`,
		[]any{courseID}, func(rows pgx.Rows) (domain.Unit, error) { return scanUnit(rows) })
	if err != nil {
		return nil, fmt.Errorf("courses: units: %w", err)
	}
	at := make(map[string]int, len(units))
	for i, unit := range units {
		at[unit.ID] = i
	}
	lessons, err := db.QueryMany(ctx, q, `SELECT `+lessonColumns(`CASE WHEN l.kind = 'reading' AND l.minutes IS NULL THEN l.body END`)+
		lessonTables+` WHERE u.course_id = $1::uuid ORDER BY l.ordinal`, []any{courseID},
		func(rows pgx.Rows) (domain.Lesson, error) { return scanLesson(rows) })
	if err != nil {
		return nil, fmt.Errorf("courses: lessons: %w", err)
	}
	for _, lesson := range lessons {
		unit := &units[at[lesson.Unit.ID]]
		unit.Lessons = append(unit.Lessons, lesson)
	}
	return units, nil
}

// CreateCourse makes an empty draft owned by the actor.
func (p *Postgres) CreateCourse(ctx context.Context, w domain.Write, fields domain.CourseFields) (course domain.Course, err error) {
	err = p.InTx(ctx, "courses: create course", func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `INSERT INTO app.courses (owner_id, title, level, description, created_by, updated_by)
			 VALUES ($1::uuid, $2, nullif($3, ''), nullif($4, ''), $1::uuid, $1::uuid) RETURNING id::text`,
			w.ID, *fields.Title, opt.Deref(fields.Level), opt.Deref(fields.Description)).Scan(&id); err != nil {
			return fmt.Errorf("courses: insert course: %w", err)
		}
		if err := record(ctx, tx, w, "course.created", "course", id, map[string]any{titleField: *fields.Title}); err != nil {
			return err
		}
		course, err = getCourse(ctx, tx, w.Scope, id)
		return err
	})
	return course, err
}

// UpdateCourse changes the course for its owner or an edit grantee, and audits
// each field that changed. A change that leaves it as it is writes nothing.
func (p *Postgres) UpdateCourse(ctx context.Context, w domain.Write, id string, fields domain.CourseFields) (course domain.Course, err error) {
	err = p.InTx(ctx, "courses: update course", func(tx pgx.Tx) error {
		if _, err := lockForEdit(ctx, tx, w.Scope, byCourse, id, domain.ErrCourseNotFound); err != nil {
			return err
		}
		if course, err = getCourse(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		diff := changes{}
		for _, field := range []struct {
			name string
			now  *string
			want *string
		}{{titleField, &course.Title, fields.Title}, {"level", &course.Level, fields.Level}, {"description", &course.Description, fields.Description}} {
			if field.want != nil {
				diff.add(field.name, orNil(*field.now), orNil(*field.want))
				*field.now = *field.want
			}
		}
		if len(diff) == 0 {
			return nil
		}
		if err := tx.QueryRow(ctx, `UPDATE app.courses SET title = $2, level = nullif($3, ''), description = nullif($4, ''), updated_by = $5::uuid
			 WHERE id = $1::uuid RETURNING updated_at`, id, course.Title, course.Level, course.Description, w.ID).Scan(&course.UpdatedAt); err != nil {
			return fmt.Errorf("courses: update course: %w", err)
		}
		return record(ctx, tx, w, "course.updated", "course", id, diff)
	})
	if err != nil {
		return domain.Course{}, err
	}
	return course, nil
}

// DeleteCourse soft-deletes the course for its owner. An archived class takes no
// course, so it stops no deletion and loses the course with it.
func (p *Postgres) DeleteCourse(ctx context.Context, w domain.Write, id string) error {
	return p.InTx(ctx, "courses: delete course", func(tx pgx.Tx) error {
		course, err := lockCourse(ctx, tx, w.Scope, byCourse, id, domain.ErrCourseNotFound)
		if err != nil {
			return err
		}
		if err := course.access.CanDelete(); err != nil {
			return err
		}
		if err := assigned(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		if err := p.releaseAll(ctx, tx, w, `u.course_id`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM app.course_classes WHERE course_id = $1::uuid`, id); err != nil {
			return fmt.Errorf("courses: drop classes: %w", err)
		}
		var title string
		if err := tx.QueryRow(ctx, `UPDATE app.courses SET deleted_at = $2, updated_by = $3::uuid WHERE id = $1::uuid RETURNING title`,
			id, w.Now, w.ID).Scan(&title); err != nil {
			return fmt.Errorf("courses: delete course: %w", err)
		}
		return record(ctx, tx, w, "course.deleted", "course", id, map[string]any{titleField: title})
	})
}

func assigned(ctx context.Context, tx pgx.Tx, scope access.Scope, id string) error {
	rows, err := tx.Query(ctx, `SELECT c.id::text, c.name, $2::boolean OR c.teacher_id IS NOT DISTINCT FROM $3::uuid
		  FROM app.course_classes cc JOIN app.classes c ON c.id = cc.class_id AND c.archived_at IS NULL
		 WHERE cc.course_id = $1::uuid ORDER BY c.name, c.id`, id, scope.All, opt.String(scope.UserID))
	if err != nil {
		return fmt.Errorf("courses: classes of course: %w", err)
	}
	var taken domain.AssignedError
	var class domain.Ref
	var readable bool
	tag, err := pgx.ForEachRow(rows, []any{&class.ID, &class.Name, &readable}, func() error {
		if readable {
			taken.Classes = append(taken.Classes, class)
		} else {
			taken.Others++
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("courses: classes of course: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return &taken
	}
	return nil
}

// PublishCourse publishes the course for its owner or an edit grantee, with its
// whole drafts when withDrafts. One already published stays so, and only the
// drafts are written.
func (p *Postgres) PublishCourse(ctx context.Context, w domain.Write, id string, withDrafts bool) (course domain.Course, err error) {
	err = p.InTx(ctx, "courses: publish course", func(tx pgx.Tx) error {
		if _, err := lockForEdit(ctx, tx, w.Scope, byCourse, id, domain.ErrCourseNotFound); err != nil {
			return err
		}
		if course, err = getCourse(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		drafts, err := course.ToPublish(withDrafts)
		if err != nil || (course.Status == domain.Published && len(drafts) == 0) {
			return err
		}
		if err := publish(ctx, tx, w, course, drafts); err != nil {
			return err
		}
		if err := p.syncLessons(ctx, tx, w, id); err != nil {
			return err
		}
		course, err = getCourse(ctx, tx, w.Scope, id)
		return err
	})
	if err != nil {
		return domain.Course{}, err
	}
	return course, nil
}

func publish(ctx context.Context, tx pgx.Tx, w domain.Write, course domain.Course, drafts []domain.Lesson) error {
	for _, lesson := range drafts {
		if err := publishLesson(ctx, tx, w, lesson); err != nil {
			return err
		}
	}
	if course.Status == domain.Draft {
		if _, err := tx.Exec(ctx, `UPDATE app.courses SET status = 'published' WHERE id = $1::uuid`, course.ID); err != nil {
			return fmt.Errorf("courses: publish course: %w", err)
		}
		if err := record(ctx, tx, w, "course.published", "course", course.ID, map[string]any{titleField: course.Title, "lessons": len(drafts)}); err != nil {
			return err
		}
	}
	return touchCourse(ctx, tx, w, course.ID)
}

func publishLesson(ctx context.Context, tx pgx.Tx, w domain.Write, lesson domain.Lesson) error {
	if _, err := tx.Exec(ctx, `UPDATE app.course_lessons SET status = 'published', published_at = $2 WHERE id = $1::uuid`, lesson.ID, w.Now); err != nil {
		return fmt.Errorf("courses: publish lesson: %w", err)
	}
	return record(ctx, tx, w, "course_lesson.published", "course_lesson", lesson.ID, map[string]any{titleField: lesson.Title})
}

// SaveOutline puts the units and lessons in the order given, for the owner or an
// edit grantee. The order they have already is written as it is and not audited.
func (p *Postgres) SaveOutline(ctx context.Context, w domain.Write, id string, outline []domain.UnitOrder) (course domain.Course, err error) {
	err = p.InTx(ctx, "courses: save outline", func(tx pgx.Tx) error {
		if _, err := lockForEdit(ctx, tx, w.Scope, byCourse, id, domain.ErrCourseNotFound); err != nil {
			return err
		}
		if course, err = getCourse(ctx, tx, w.Scope, id); err != nil {
			return err
		}
		held := course.Outline()
		if err := domain.CheckOutline(held, outline); err != nil {
			return err
		}
		if domain.SameOrder(held, outline) {
			return nil
		}
		if err := reorder(ctx, tx, outline); err != nil {
			return err
		}
		if err := record(ctx, tx, w, "course.reordered", "course", id, map[string]any{titleField: course.Title}); err != nil {
			return err
		}
		if err := touchCourse(ctx, tx, w, id); err != nil {
			return err
		}
		course, err = getCourse(ctx, tx, w.Scope, id)
		return err
	})
	if err != nil {
		return domain.Course{}, err
	}
	return course, nil
}

func reorder(ctx context.Context, tx pgx.Tx, outline []domain.UnitOrder) error {
	var units, lessons, under []string
	var places []int
	for _, unit := range outline {
		units = append(units, unit.ID)
		for place, lesson := range unit.LessonIDs {
			lessons, under, places = append(lessons, lesson), append(under, unit.ID), append(places, place)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE app.course_units u SET ordinal = o.place - 1
		  FROM unnest($1::uuid[]) WITH ORDINALITY o(id, place) WHERE u.id = o.id`, units); err != nil {
		return fmt.Errorf("courses: order units: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.course_lessons l SET unit_id = o.unit, ordinal = o.place
		  FROM unnest($1::uuid[], $2::uuid[], $3::int[]) o(id, unit, place) WHERE l.id = o.id`, lessons, under, places); err != nil {
		return fmt.Errorf("courses: order lessons: %w", err)
	}
	return nil
}
