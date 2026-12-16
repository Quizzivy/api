package db_test

import (
	"database/sql"
	"testing"
	"time"
)

// R9's migration (00181) during the rolling deploy: the v0.15.x pod inserts an
// assignment naming neither gradebook column, and it reads test, 10. The two
// checks refuse an unknown category and a weight out of range.
func TestAnAssignmentInsertedTheV015WayReadsTestWeightTen(t *testing.T) {
	withTx(t, migrated(t), func(tx *sql.Tx, f fixture) {
		assignment := insertTheV015Way(t, tx, f)
		var category string
		var weight int
		if err := tx.QueryRow(`SELECT gradebook_category, gradebook_weight FROM app.assignments WHERE id = $1`, assignment).
			Scan(&category, &weight); err != nil {
			t.Fatal(err)
		}
		if category != "test" || weight != 10 {
			t.Errorf("the v0.15.x row reads %q, %d; want test, 10", category, weight)
		}
	})
}

// Each refusal runs in its own transaction: a refused statement aborts the
// one it runs in.
func TestTheGradebookChecksRefuseAnUnknownCategoryAndAWeightOutOfRange(t *testing.T) {
	db := migrated(t)
	for _, c := range []struct{ check, set string }{
		{"assignments_gradebook_category_check", `gradebook_category = 'quiz'`},
		{"assignments_gradebook_weight_check", `gradebook_weight = 101`},
		{"assignments_gradebook_weight_check", `gradebook_weight = -1`},
	} {
		withTx(t, db, func(tx *sql.Tx, f fixture) {
			assignment := insertTheV015Way(t, tx, f)
			rejectsWith(t, tx, c.check, `UPDATE app.assignments SET `+c.set+` WHERE id = $1`, assignment)
		})
	}
}

// insertTheV015Way inserts an assignment with the column list of the v0.15.x
// pod, which names neither gradebook column.
func insertTheV015Way(t *testing.T, tx *sql.Tx, f fixture) string {
	t.Helper()
	section := newVersion(t, tx, f.adminID)
	var version, assignment string
	if err := tx.QueryRow(`SELECT test_version_id FROM app.test_version_sections WHERE id = $1`, section).Scan(&version); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := tx.QueryRow(`
		INSERT INTO app.assignments
		       (test_id, test_version_id, opens_at, closes_at,
		        duration_minutes, max_attempts, shuffle_questions, shuffle_options,
		        review_show_score, review_show_correct_answers, review_show_explanations,
		        review_release, review_show_class_average, student_note,
		        integrity_require_fullscreen, integrity_block_copy_paste,
		        integrity_max_focus_loss, integrity_on_limit_exceeded, integrity_min_away_ms,
		        created_by, published_at, mode)
		SELECT v.test_id, v.id, $2, $3, 45, 1, false, false, true, false, false,
		       'on_submit', false, NULL, false, true, 0, 'flag', 3000, $4, $2, 'strict'
		  FROM app.test_versions v WHERE v.id = $1
		RETURNING id`, version, now.Add(-time.Hour), now.Add(time.Hour), f.adminID).Scan(&assignment); err != nil {
		t.Fatalf("the v0.15.x assignment insert: %v", err)
	}
	return assignment
}
