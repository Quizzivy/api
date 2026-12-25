-- +goose Up

-- Answers that arrived after their paper's time ran out (T-V11.2): typed while
-- the connection was gone, and never saved. They are kept apart from
-- app.attempt_answers, which every mark, count and queue reads, so a late answer
-- changes none of them until a teacher accepts it: it then takes the counted
-- answer's place there, and what it replaced is kept here.
--
-- received_at, last_heard_at and result_released are the server's own: when the
-- answer came, when the paper was last heard from before its deadline, and
-- whether the student could already read something of the result. typed_at is
-- what the device says, checked by nothing. The first answer to a question that
-- arrives stands, and only an acceptance or the retention sweep changes a row.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.attempt_late_answers (
  attempt_id       uuid NOT NULL REFERENCES app.attempts(id) ON DELETE CASCADE,
  question_id      uuid NOT NULL REFERENCES app.test_version_questions(id) ON DELETE RESTRICT,
  payload          jsonb NOT NULL CHECK (jsonb_typeof(payload) = 'object'),
  typed_at         timestamptz,
  received_at      timestamptz NOT NULL,
  last_heard_at    timestamptz NOT NULL,
  result_released  boolean NOT NULL,

  accepted_at      timestamptz,
  accepted_by      uuid REFERENCES app.users(id) ON DELETE SET NULL,
  -- NULL when the question had been left blank, and once the retention sweep
  -- removed the answers.
  replaced_payload jsonb CHECK (jsonb_typeof(replaced_payload) = 'object'),

  PRIMARY KEY (attempt_id, question_id),
  CONSTRAINT attempt_late_answers_accepted
    CHECK (accepted_at IS NOT NULL OR (accepted_by IS NULL AND replaced_payload IS NULL))
);

CREATE INDEX attempt_late_answers_question_idx ON app.attempt_late_answers (question_id);
CREATE INDEX attempt_late_answers_accepted_by_idx ON app.attempt_late_answers (accepted_by)
  WHERE accepted_by IS NOT NULL;

-- quizzivy_app holds SELECT, INSERT and UPDATE through the default privileges of
-- 00009. A row goes only with its attempt.
REVOKE DELETE ON app.attempt_late_answers FROM quizzivy_app;

-- retention-sweep removes these answers with the attempt's others.
GRANT SELECT (attempt_id, question_id, payload), UPDATE (payload, replaced_payload)
  ON app.attempt_late_answers TO quizzivy_maintenance;

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.attempt_late_answers;
