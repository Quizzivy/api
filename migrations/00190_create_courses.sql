-- +goose Up

-- A course a teacher owns (T-R10.3): units (00191) of ordered lessons (00192)
-- that open by rule, given to classes (00193). level is one CEFR level of R4's
-- set (DG-62), or none.
--
-- A course is soft-deleted through deleted_at, and T-R10.8a refuses that while
-- a class has it. owner_id and created_by are RESTRICT, as every authored
-- row's are: deleteUser answers 409 with referencedBy owned_content. Losing
-- the last editor's account loses only the name.
--
-- The foreign keys lock app.users while the file runs, so lock_timeout fails
-- it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.courses (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  owner_id    uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  title       text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 160),
  level       text CHECK (level IN ('pre_a1', 'a1', 'a2', 'b1', 'b2', 'c1', 'c2')),
  description text CHECK (length(description) <= 500),
  status      text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
  created_by  uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  updated_by  uuid REFERENCES app.users(id) ON DELETE SET NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  deleted_at  timestamptz
);

-- The owner's courses, most recently changed first.
CREATE INDEX courses_owner_idx ON app.courses (owner_id, updated_at DESC)
  WHERE deleted_at IS NULL;

CREATE TRIGGER courses_set_updated_at BEFORE UPDATE ON app.courses
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.courses;
