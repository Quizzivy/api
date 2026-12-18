-- +goose Up

-- A unit of a course (T-R10.3): a title, its place, and the rule that opens it
-- to a class. 'open' is from the start, 'after_previous' once the unit before
-- it is done, and 'on_date' on release_on, which only that rule has. Inside an
-- open unit the lessons open one after another, which is a rule of T-R10.9 and
-- not a column.
--
-- [D-13] The ordinal key is deferrable for a reorder inside one transaction.
CREATE TABLE app.course_units (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  course_id    uuid NOT NULL REFERENCES app.courses(id) ON DELETE CASCADE,
  ordinal      smallint NOT NULL CHECK (ordinal >= 0),
  title        text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 160),
  release_rule text NOT NULL CHECK (release_rule IN ('open', 'after_previous', 'on_date')),
  release_on   date,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT course_units_release_date CHECK ((release_rule = 'on_date') = (release_on IS NOT NULL)),
  CONSTRAINT course_units_course_ordinal_key UNIQUE (course_id, ordinal) DEFERRABLE INITIALLY IMMEDIATE
);

CREATE TRIGGER course_units_set_updated_at BEFORE UPDATE ON app.course_units
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
DROP TABLE app.course_units;
