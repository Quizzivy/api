-- +goose NO TRANSACTION
-- +goose Up

-- A teacher delivers a test lesson through one assignment, whatever the number
-- of classes (T-R10.8b), and this key is what decides between two requests at
-- once. It also serves 00195's SET NULL when a lesson is deleted. CONCURRENTLY,
-- because the table is populated and in use; one index per file, so an
-- interrupted build leaves at most this one behind (T-R2.10).
CREATE UNIQUE INDEX CONCURRENTLY assignments_course_lesson_teacher_key
  ON app.assignments (course_lesson_id, created_by)
  WHERE course_lesson_id IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS app.assignments_course_lesson_teacher_key;
