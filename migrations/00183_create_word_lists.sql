-- +goose Up

-- A named list of words a teacher owns (T-R10.1): the unit that is assigned to
-- a class as flashcards (00185), shared with a colleague (T-R10.10) and named
-- by a course's flashcards lesson (T-R10.3). level is one CEFR level of R4's
-- set (DG-62), or none; O-R10.4 keeps it to one, not a range.
--
-- A list is soft-deleted through deleted_at, and T-R10.4 refuses that while a
-- class has it or a lesson uses it. owner_id and created_by are RESTRICT, as
-- every authored row's are: deleteUser answers 409 with referencedBy
-- owned_content. updated_by is the last editor, who may be a colleague with an
-- edit grant, and losing that account loses only the name.
--
-- The foreign keys lock app.users while the file runs, so lock_timeout fails
-- it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.word_lists (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  owner_id    uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  name        text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 120),
  level       text CHECK (level IN ('pre_a1', 'a1', 'a2', 'b1', 'b2', 'c1', 'c2')),
  description text CHECK (length(description) <= 500),
  created_by  uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  updated_by  uuid REFERENCES app.users(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  deleted_at  timestamptz
);

-- The owner's lists, most recently changed first.
CREATE INDEX word_lists_owner_idx ON app.word_lists (owner_id, updated_at DESC)
  WHERE deleted_at IS NULL;

CREATE TRIGGER word_lists_set_updated_at BEFORE UPDATE ON app.word_lists
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.word_lists;
