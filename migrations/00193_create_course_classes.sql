-- +goose Up

-- A course given to a class (T-R10.3): the day it starts there and its pace.
-- 'unit_per_week' holds each unit back to its week, counted from starts_on;
-- 'self_paced' leaves the units to their own rules. Both belong to the class,
-- so two classes may take one course at different times.
--
-- It goes with the class, as flashcard_assignments (00185) does. course_id is
-- RESTRICT: a course a class has is not purged. assigned_by is RESTRICT too,
-- and deleteUser answers 409 with referencedBy assignments.
--
-- The foreign keys lock app.users and app.classes while the file runs, so
-- lock_timeout fails it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.course_classes (
  course_id   uuid NOT NULL REFERENCES app.courses(id) ON DELETE RESTRICT,
  class_id    uuid NOT NULL REFERENCES app.classes(id) ON DELETE CASCADE,
  starts_on   date NOT NULL,
  pace        text NOT NULL CHECK (pace IN ('self_paced', 'unit_per_week')),
  assigned_by uuid NOT NULL REFERENCES app.users(id) ON DELETE RESTRICT,
  assigned_at timestamptz NOT NULL DEFAULT now(),

  PRIMARY KEY (course_id, class_id)
);

-- A class's courses, for its students' Learn page and the class delete's
-- cascade.
CREATE INDEX course_classes_class_idx ON app.course_classes (class_id);

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009: taking a course from a class deletes the row.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.course_classes;
