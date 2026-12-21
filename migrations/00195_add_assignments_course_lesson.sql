-- +goose Up

-- The course lesson an assignment delivers (T-R10.3), or none. A test lesson
-- is given to a class as an ordinary assignment (T-R10.8b), so grading, the
-- gradebook and reports need nothing new. Deleting the lesson keeps the
-- assignment and its attempts and only drops the link.
--
-- The column is nullable with no default, so no row is rewritten and the
-- v0.16.x pod's insert, which does not name it, writes NULL during the rolling
-- deploy. The key is added NOT VALID and validated in the same file; every row
-- holds NULL, so the validation finds nothing, and lock_timeout fails the file
-- at once rather than queue writers behind the ALTERs.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.assignments ADD COLUMN course_lesson_id uuid;
ALTER TABLE app.assignments
  ADD CONSTRAINT assignments_course_lesson_id_fkey FOREIGN KEY (course_lesson_id)
    REFERENCES app.course_lessons(id) ON DELETE SET NULL NOT VALID;
ALTER TABLE app.assignments VALIDATE CONSTRAINT assignments_course_lesson_id_fkey;

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- Nothing is refused: the assignment stays, as one its teacher made by hand.
ALTER TABLE app.assignments DROP COLUMN course_lesson_id;
