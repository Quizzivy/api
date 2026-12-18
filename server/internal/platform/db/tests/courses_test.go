package db_test

import (
	"database/sql"
	"os"
	"testing"

	"github.com/pressly/goose/v3"

	"quizzivy/internal/platform/db"
)

// T-R10.3's tables (00190 to 00196): courses, their units and lessons, the
// classes that have them, what students finished, and the assignment a test
// lesson is delivered through.

func newCourse(t *testing.T, tx *sql.Tx, owner string) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(`INSERT INTO app.courses (owner_id, title, level, created_by)
		VALUES ($1, 'IELTS 6.5', 'b2', $1) RETURNING id`, owner).Scan(&id); err != nil {
		t.Fatalf("course: %v", err)
	}
	return id
}

func newUnit(t *testing.T, tx *sql.Tx, course string, ordinal int) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(`INSERT INTO app.course_units (course_id, ordinal, title, release_rule)
		VALUES ($1, $2, 'Unit', 'open') RETURNING id`, course, ordinal).Scan(&id); err != nil {
		t.Fatalf("unit: %v", err)
	}
	return id
}

func newLesson(t *testing.T, tx *sql.Tx, unit, kind string, ordinal int) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(`INSERT INTO app.course_lessons (unit_id, ordinal, kind, title)
		VALUES ($1, $2, $3, 'Lesson') RETURNING id`, unit, ordinal, kind).Scan(&id); err != nil {
		t.Fatalf("%s lesson: %v", kind, err)
	}
	return id
}

func newAudio(t *testing.T, tx *sql.Tx, owner string) string {
	t.Helper()
	var id string
	if err := tx.QueryRow(`INSERT INTO app.media_assets
		(kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
		VALUES ('audio', 'audio/' || uuidv7(), 'audio/mpeg', 1024, 1000, 'a.mp3', repeat('x', 32)::bytea, $1, $1) RETURNING id`, owner).Scan(&id); err != nil {
		t.Fatalf("audio: %v", err)
	}
	return id
}

func TestACourseAndItsUnitsRefuseWhatNoScreenSends(t *testing.T) {
	for _, c := range []struct{ constraint, set string }{
		{"courses_title_check", `title = '  '`},
		{"courses_title_check", `title = repeat('a', 161)`},
		{"courses_level_check", `level = 'B2'`},
		{"courses_description_check", `description = repeat('a', 501)`},
		{"courses_status_check", `status = 'archived'`},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			rejectsWith(t, tx, c.constraint, `UPDATE app.courses SET `+c.set+` WHERE id = $1`, newCourse(t, tx, f.adminID))
		})
	}
	for _, c := range []struct{ constraint, set string }{
		{"course_units_title_check", `title = ''`},
		{"course_units_ordinal_check", `ordinal = -1`},
		{"course_units_release_rule_check", `release_rule = 'never'`},
		{"course_units_release_date", `release_rule = 'on_date'`},
		{"course_units_release_date", `release_on = DATE '2027-01-04'`},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			rejectsWith(t, tx, c.constraint, `UPDATE app.course_units SET `+c.set+` WHERE id = $1`, newUnit(t, tx, newCourse(t, tx, f.adminID), 0))
		})
	}
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		mustExec(t, tx, `UPDATE app.course_units SET release_rule = 'on_date', release_on = DATE '2027-01-04' WHERE id = $1`,
			newUnit(t, tx, newCourse(t, tx, f.adminID), 0))
	})
}

// holdings names the thing each kind of lesson holds, as the SET that gives it.
// Its one parameter is the thing's id, except for a body.
func holdings(t *testing.T, tx *sql.Tx, f fixture) map[string][]any {
	t.Helper()
	var test string
	if err := tx.QueryRow(`INSERT INTO app.tests (title, created_by, owner_id) VALUES ('Reading', $1, $1) RETURNING id`, f.adminID).Scan(&test); err != nil {
		t.Fatal(err)
	}
	return map[string][]any{
		"reading":    {`body = $2::jsonb`, `{"format": "semantic_v1"}`},
		"video":      {`media_asset_id = $2, media_asset_kind = 'video'`, newVideo(t, tx, f.adminID)},
		"listening":  {`media_asset_id = $2, media_asset_kind = 'audio'`, newAudio(t, tx, f.adminID)},
		"flashcards": {`word_list_id = $2`, newWordList(t, tx, f.adminID)},
		"test":       {`test_id = $2`, test},
	}
}

// TestALessonHoldsWhatItsKindIsAndNothingElse gives every kind of lesson the
// thing of every other, and publishes each kind with and without its own.
func TestALessonHoldsWhatItsKindIsAndNothingElse(t *testing.T) {
	refusal := map[string]string{
		"reading": "course_lessons_body_by_kind", "video": "course_lessons_media_by_kind", "listening": "course_lessons_media_by_kind",
		"flashcards": "course_lessons_word_list_by_kind", "test": "course_lessons_test_by_kind",
	}
	for kind := range refusal {
		for thing, constraint := range refusal {
			// The notes under a video or a recording are a body too.
			fits := kind == thing || (thing == "reading" && (kind == "video" || kind == "listening"))
			withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
				lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), kind, 0)
				give := holdings(t, tx, f)[thing]
				set := `UPDATE app.course_lessons SET ` + give[0].(string) + ` WHERE id = $1`
				if !fits {
					rejectsWith(t, tx, constraint, set, lesson, give[1])
					return
				}
				mustExec(t, tx, set, lesson, give[1])
				publish := `UPDATE app.course_lessons SET status = 'published', published_at = now() WHERE id = $1`
				if kind != thing {
					rejectsWith(t, tx, "course_lessons_published_is_whole", publish, lesson)
					return
				}
				mustExec(t, tx, publish, lesson)
			})
		}
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), kind, 0)
			rejectsWith(t, tx, "course_lessons_published_is_whole",
				`UPDATE app.course_lessons SET status = 'published', published_at = now() WHERE id = $1`, lesson)
		})
	}
	for _, c := range []struct{ constraint, set string }{
		{"course_lessons_kind_check", `kind = 'live'`},
		{"course_lessons_title_check", `title = ' '`},
		{"course_lessons_minutes_check", `minutes = 0`},
		{"course_lessons_minutes_check", `minutes = 241`},
		{"course_lessons_ordinal_check", `ordinal = -1`},
		{"course_lessons_status_check", `status = 'archived', body = '{"format": "semantic_v1"}'`},
		{"course_lessons_published_at", `published_at = now()`},
		{"course_lessons_published_at", `status = 'published', body = '{"format": "semantic_v1"}'`},
		{"course_lessons_body_by_kind", `body = '"text"'`},
		{"course_lessons_body_by_kind", `body = '{"format": "html"}'`},
		{"course_lessons_media_pair", `kind = 'video', media_asset_kind = 'video'`},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), "reading", 0)
			rejectsWith(t, tx, c.constraint, `UPDATE app.course_lessons SET `+c.set+` WHERE id = $1`, lesson)
		})
	}
}

// TestUnitsAndLessonsChangePlacesInOneTransaction fails when the ordinal keys
// are not deferrable, or stop refusing two rows in one place.
func TestUnitsAndLessonsChangePlacesInOneTransaction(t *testing.T) {
	for _, c := range []struct{ table, constraint string }{
		{"app.course_units", "course_units_course_ordinal_key"}, {"app.course_lessons", "course_lessons_unit_ordinal_key"},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			course := newCourse(t, tx, f.adminID)
			first, second := newUnit(t, tx, course, 0), newUnit(t, tx, course, 1)
			if c.table == "app.course_lessons" {
				first, second = newLesson(t, tx, first, "reading", 0), newLesson(t, tx, first, "reading", 1)
			}
			mustExec(t, tx, `SET CONSTRAINTS app.`+c.constraint+` DEFERRED`)
			mustExec(t, tx, `UPDATE `+c.table+` SET ordinal = 1 WHERE id = $1`, first)
			mustExec(t, tx, `UPDATE `+c.table+` SET ordinal = 0 WHERE id = $1`, second)
			mustExec(t, tx, `SET CONSTRAINTS app.`+c.constraint+` IMMEDIATE`)
			rejectsWith(t, tx, c.constraint, `UPDATE `+c.table+` SET ordinal = 1 WHERE id = $1`, second)
		})
	}
}

const courseToClass = `INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by)
	VALUES ($1, $2, DATE '2027-01-04', $3, $4)`

// TestACourseKeepsWhatItIsMadeOfAndWhoGaveIt covers each key's delete rule.
func TestACourseKeepsWhatItIsMadeOfAndWhoGaveIt(t *testing.T) {
	for kind, held := range map[string]struct{ constraint, table string }{
		"video":      {"course_lessons_media_fkey", "app.media_assets"},
		"listening":  {"course_lessons_media_fkey", "app.media_assets"},
		"flashcards": {"course_lessons_word_list_id_fkey", "app.word_lists"},
		"test":       {"course_lessons_test_id_fkey", "app.tests"},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), kind, 0)
			give := holdings(t, tx, f)[kind]
			mustExec(t, tx, `UPDATE app.course_lessons SET `+give[0].(string)+` WHERE id = $1`, lesson, give[1])
			rejectsWith(t, tx, held.constraint, `DELETE FROM `+held.table+` WHERE id = $1`, give[1])
		})
	}
	for constraint, hold := range map[string]string{
		"courses_owner_id_fkey":   `INSERT INTO app.courses (owner_id, title, created_by) VALUES ($1, 'x', $2)`,
		"courses_created_by_fkey": `INSERT INTO app.courses (owner_id, title, created_by) VALUES ($2, 'x', $1)`,
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			mustExec(t, tx, hold, f.studentID, f.adminID)
			rejectsWith(t, tx, constraint, `DELETE FROM app.users WHERE id = $1`, f.studentID)
		})
	}
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		mustExec(t, tx, courseToClass, newCourse(t, tx, f.adminID), f.classID, "self_paced", f.studentID)
		rejectsWith(t, tx, "course_classes_assigned_by_fkey", `DELETE FROM app.users WHERE id = $1`, f.studentID)
	})
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		course := newCourse(t, tx, f.adminID)
		mustExec(t, tx, courseToClass, course, f.classID, "unit_per_week", f.adminID)
		rejectsWith(t, tx, "course_classes_course_id_fkey", `DELETE FROM app.courses WHERE id = $1`, course)
	})
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		rejectsWith(t, tx, "course_classes_pace_check", courseToClass, newCourse(t, tx, f.adminID), f.classID, "daily", f.adminID)
	})
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		course := newCourse(t, tx, f.adminID)
		mustExec(t, tx, courseToClass, course, f.classID, "self_paced", f.adminID)
		rejectsWith(t, tx, "course_classes_pkey", courseToClass, course, f.classID, "unit_per_week", f.adminID)
	})
}

// TestAFinishedLessonOutlivesTheClassAndGoesWithTheLessonOrTheStudent follows
// the cascades into app.lesson_progress.
func TestAFinishedLessonOutlivesTheClassAndGoesWithTheLessonOrTheStudent(t *testing.T) {
	const finish = `INSERT INTO app.lesson_progress (lesson_id, student_id) VALUES ($1, $2)`
	finished := func(tx *sql.Tx, f fixture) (n int) {
		t.Helper()
		if err := tx.QueryRow(`SELECT count(*) FROM app.lesson_progress WHERE student_id = $1`, f.studentID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for name, c := range map[string]struct {
		remove func(tx *sql.Tx, f fixture, course, unit, lesson string)
		left   int
	}{
		"the class": {func(tx *sql.Tx, f fixture, _, _, _ string) {
			mustExec(t, tx, `DELETE FROM app.classes WHERE id = $1`, f.classID)
		}, 1},
		"the lesson": {func(tx *sql.Tx, _ fixture, _, _, lesson string) {
			mustExec(t, tx, `DELETE FROM app.course_lessons WHERE id = $1`, lesson)
		}, 0},
		"the unit": {func(tx *sql.Tx, _ fixture, _, unit, _ string) {
			mustExec(t, tx, `DELETE FROM app.course_units WHERE id = $1`, unit)
		}, 0},
		"the student": {func(tx *sql.Tx, f fixture, _, _, _ string) {
			mustExec(t, tx, `DELETE FROM app.users WHERE id = $1`, f.studentID)
		}, 0},
	} {
		withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
			course := newCourse(t, tx, f.adminID)
			unit := newUnit(t, tx, course, 0)
			lesson := newLesson(t, tx, unit, "reading", 0)
			mustExec(t, tx, courseToClass, course, f.classID, "self_paced", f.adminID)
			mustExec(t, tx, finish, lesson, f.studentID)
			c.remove(tx, f, course, unit, lesson)
			if got := finished(tx, f); got != c.left {
				t.Errorf("deleting %s left %d finished lessons, want %d", name, got, c.left)
			}
		})
	}
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), "reading", 0)
		mustExec(t, tx, finish, lesson, f.studentID)
		rejectsWith(t, tx, "lesson_progress_pkey", finish, lesson, f.studentID)
	})
}

// TestAnAssignmentDeliversOneLessonAndOutlivesIt covers 00195 and 00196. The
// v0.16.x pod's insert, which names no lesson, is insertTheV015Way's: v0.16
// added no column to it.
func TestAnAssignmentDeliversOneLessonAndOutlivesIt(t *testing.T) {
	const link = `UPDATE app.assignments SET course_lesson_id = $2 WHERE id = $1`
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		assignment, plain := insertTheV015Way(t, tx, f), insertTheV015Way(t, tx, f)
		lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), "test", 0)
		mustExec(t, tx, link, assignment, lesson)
		mustExec(t, tx, `DELETE FROM app.course_lessons WHERE id = $1`, lesson)
		var unlinked int
		if err := tx.QueryRow(`SELECT count(*) FROM app.assignments WHERE id IN ($1, $2) AND course_lesson_id IS NULL`, assignment, plain).Scan(&unlinked); err != nil || unlinked != 2 {
			t.Errorf("after the lesson is deleted %d of the 2 assignments remain without one (%v)", unlinked, err)
		}
	})
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		first, second := insertTheV015Way(t, tx, f), insertTheV015Way(t, tx, f)
		lesson := newLesson(t, tx, newUnit(t, tx, newCourse(t, tx, f.adminID), 0), "test", 0)
		mustExec(t, tx, link, first, lesson)
		rejectsWith(t, tx, "assignments_course_lesson_teacher_key", link, second, lesson)
	})
}

// TestTheCourseTablesHoldWhatT_R10_3Grants pins 00190 to 00194: quizzivy_app
// may add a finished lesson and never change or remove one, and
// quizzivy_maintenance holds nothing until T-R10.8a's grant.
func TestTheCourseTablesHoldWhatT_R10_3Grants(t *testing.T) {
	conn := migrated(t)
	for table, writes := range map[string]bool{
		"app.courses": true, "app.course_units": true, "app.course_lessons": true, "app.course_classes": true, "app.lesson_progress": false,
	} {
		for priv, want := range map[string]bool{"SELECT": true, "INSERT": true, "UPDATE": writes, "DELETE": writes, "TRUNCATE": false} {
			if got := hasTablePrivilege(t, conn, appRole, table, priv); got != want {
				t.Errorf("%s %s on %s = %v, want %v", appRole, priv, table, got, want)
			}
		}
		var holds bool
		if err := conn.QueryRow(`SELECT has_any_column_privilege($1, $2, 'SELECT, INSERT, UPDATE, REFERENCES')
			OR has_table_privilege($1, $2, 'DELETE, TRUNCATE, TRIGGER')`, maintenanceRole, table).Scan(&holds); err != nil {
			t.Fatal(err)
		}
		if holds {
			t.Errorf("%s holds a privilege on %s; no maintenance command reads or writes it", maintenanceRole, table)
		}
	}
}

// TestTheCourseFilesApplyOverPopulatedTablesAndRollBack runs 00190 to 00196
// over an assignment that already exists, links it to a lesson, and walks the
// files down and up again: the assignment stays and the tables come back empty.
func TestTheCourseFilesApplyOverPopulatedTablesAndRollBack(t *testing.T) {
	if os.Getenv("TEST_DESTRUCTIVE") != "1" {
		t.Skip("TEST_DESTRUCTIVE=1 required for an isolated migration database")
	}
	conn, err := sql.Open("pgx", scratchDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	goose.SetLogger(goose.NopLogger())
	dir := db.MigrationsDir(t)
	const before, after int64 = 189, 196
	if err := goose.UpTo(conn, dir, before); err != nil {
		t.Fatal(err)
	}
	var existing fixture
	var assignment string
	withTx(t, conn, func(tx *sql.Tx, f fixture) {
		existing, assignment = f, insertTheV015Way(t, tx, f)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	if err := goose.UpTo(conn, dir, after); err != nil {
		t.Fatalf("up over a stored assignment: %v", err)
	}
	withTx(t, conn, func(tx *sql.Tx, _ fixture) {
		course := newCourse(t, tx, existing.adminID)
		lesson := newLesson(t, tx, newUnit(t, tx, course, 0), "test", 0)
		mustExec(t, tx, courseToClass, course, existing.classID, "self_paced", existing.adminID)
		mustExec(t, tx, `INSERT INTO app.lesson_progress (lesson_id, student_id) VALUES ($1, $2)`, lesson, existing.studentID)
		mustExec(t, tx, `UPDATE app.assignments SET course_lesson_id = $2 WHERE id = $1`, assignment, lesson)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	})
	if err := goose.DownTo(conn, dir, before); err != nil {
		t.Fatalf("down: %v", err)
	}
	tables := []string{"courses", "course_units", "course_lessons", "course_classes", "lesson_progress"}
	var left, kept int
	if err := conn.QueryRow(`SELECT (SELECT count(*) FROM information_schema.tables WHERE table_schema = 'app' AND table_name = ANY($1)),
		(SELECT count(*) FROM app.assignments WHERE id = $2)`, tables, assignment).Scan(&left, &kept); err != nil || left != 0 || kept != 1 {
		t.Errorf("after down %d course tables and %d of the 1 assignment are left (%v)", left, kept, err)
	}
	if err := goose.UpTo(conn, dir, after); err != nil {
		t.Fatalf("second up: %v", err)
	}
	for _, table := range tables {
		var rows int
		if err := conn.QueryRow(`SELECT count(*) FROM app.` + table).Scan(&rows); err != nil || rows != 0 {
			t.Errorf("after the second up app.%s holds %d rows (%v), want an empty table", table, rows, err)
		}
	}
}
