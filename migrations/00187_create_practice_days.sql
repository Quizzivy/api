-- +goose Up

-- A day on which a student graded at least one card (T-R10.1), and how many. A
-- streak is the run of these days that ends today or yesterday. day is the
-- student's own calendar day, in the time zone of their profile, so it is a
-- date and not an instant. A day without practice has no row.
--
-- It is kept apart from app.word_reviews because resetting a word's progress,
-- or deleting the word, must not take back a day the student practised.
--
-- The foreign key locks app.users while the file runs, so lock_timeout fails
-- it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.practice_days (
  student_id uuid NOT NULL REFERENCES app.users(id) ON DELETE CASCADE,
  day        date NOT NULL,
  reviews    integer NOT NULL CHECK (reviews > 0),

  PRIMARY KEY (student_id, day)
);

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009. Nothing takes a practised day back.
REVOKE DELETE ON app.practice_days FROM quizzivy_app;

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.practice_days;
