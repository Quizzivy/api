-- +goose Up

-- A word list given to a class as flashcards (T-R10.1): how many new words a
-- student meets a day, and whether the class gets the 19:00 reminder
-- (T-R10.6). It is the class's configuration, not a student's record, so it
-- goes with the class; without the cascade R2's 409 on a class delete would
-- refuse every class that ever practised. What the students learned is
-- app.word_reviews (00186), which names no class and stays.
--
-- word_list_id is RESTRICT: a list a class has is not purged. assigned_by is
-- RESTRICT too, and deleteUser answers 409 with referencedBy assignments.
--
-- The foreign keys lock app.users and app.classes while the file runs, so
-- lock_timeout fails it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.flashcard_assignments (
  id                uuid PRIMARY KEY DEFAULT uuidv7(),
  word_list_id      uuid NOT NULL REFERENCES app.word_lists(id) ON DELETE RESTRICT,
  class_id          uuid NOT NULL REFERENCES app.classes(id) ON DELETE CASCADE,
  new_words_per_day smallint NOT NULL DEFAULT 10 CHECK (new_words_per_day IN (5, 10, 15, 20)),
  daily_reminder    boolean NOT NULL DEFAULT true,
  assigned_by       uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  assigned_at       timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT flashcard_assignments_list_class_key UNIQUE (word_list_id, class_id)
);

-- A class's lists, for its students' sessions and the class delete's cascade.
CREATE INDEX flashcard_assignments_class_idx ON app.flashcard_assignments (class_id);

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009: unassigning a list deletes the row.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.flashcard_assignments;
