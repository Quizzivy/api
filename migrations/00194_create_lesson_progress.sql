-- +goose Up

-- A lesson a student has finished (T-R10.3), and when. It names no class: a
-- student in two classes with one course finishes a lesson once. It is
-- append-only for the application, as attempt_events is: nothing takes a
-- finished lesson back, and finishing it again changes nothing. It goes with
-- the lesson and with the student.
--
-- A test lesson has no row here: its attempt is the record (T-R10.9).
--
-- The foreign key locks app.users while the file runs, so lock_timeout fails
-- it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.lesson_progress (
  lesson_id    uuid NOT NULL REFERENCES app.course_lessons(id) ON DELETE CASCADE,
  student_id   uuid NOT NULL REFERENCES app.users(id) ON DELETE CASCADE,
  completed_at timestamptz NOT NULL DEFAULT now(),

  PRIMARY KEY (lesson_id, student_id)
);

-- What one student has finished, and the cascade from their account.
CREATE INDEX lesson_progress_student_idx ON app.lesson_progress (student_id);

REVOKE UPDATE, DELETE ON app.lesson_progress FROM quizzivy_app;

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.lesson_progress;
