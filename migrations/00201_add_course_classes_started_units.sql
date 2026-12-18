-- +goose Up

-- How many units, from the first, the class's start day and pace have let
-- through (T-R10.8b). It is written when either changes and never lowered, so a
-- start moved later or a slower pace closes no unit the class had started: for
-- those units neither is asked about again.
--
-- The table is empty when this runs, since nothing writes it before T-R10.8b,
-- and a constant default rewrites no row either way.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.course_classes
  ADD COLUMN started_units integer NOT NULL DEFAULT 0 CHECK (started_units >= 0);

-- +goose Down
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.course_classes DROP COLUMN started_units;
