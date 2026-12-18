-- +goose Up

-- Where one student stands with one word (T-R10.1): the state the SM-2 variant
-- of T-R10.5 reads and writes. It is the current state, not a log of reviews:
-- the scheduler needs only the last one, and a log would grow with every card
-- of every session to answer no question the product asks.
--
-- last_review_id is the client's id for the review that wrote the state, so a
-- retried review finds its own id and is not applied twice. last_grade is 1
-- for Again, 2 Hard, 3 Good and 4 Easy. A row exists only once the word has
-- been reviewed.
--
-- Both keys cascade: deleting a word deletes what students knew of it, and a
-- deleted student's state is of use to nobody.
--
-- The foreign keys lock app.users while the file runs, so lock_timeout fails
-- it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.word_reviews (
  student_id        uuid NOT NULL REFERENCES app.users(id) ON DELETE CASCADE,
  word_id           uuid NOT NULL REFERENCES app.words(id) ON DELETE CASCADE,
  ease              numeric(3,2) NOT NULL CHECK (ease BETWEEN 1.30 AND 3.00),
  interval_days     smallint NOT NULL CHECK (interval_days BETWEEN 0 AND 365),
  repetitions       integer NOT NULL CHECK (repetitions >= 0),
  lapses            integer NOT NULL CHECK (lapses >= 0),
  due_at            timestamptz NOT NULL,
  last_grade        smallint CHECK (last_grade BETWEEN 1 AND 4),
  last_review_id    uuid NOT NULL,
  first_reviewed_at timestamptz NOT NULL,
  last_reviewed_at  timestamptz NOT NULL,

  PRIMARY KEY (student_id, word_id)
);

-- A student's due cards, earliest first.
CREATE INDEX word_reviews_due_idx ON app.word_reviews (student_id, due_at);

-- The cascade from a word's delete, and a list's stats over its students.
CREATE INDEX word_reviews_word_idx ON app.word_reviews (word_id);

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009: resetting a word's progress deletes its rows.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.word_reviews;
