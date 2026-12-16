-- +goose Up

-- R9's gradebook category and weight (T-R9.1, docs/plan/79-r9.md, DG-93).
--
-- The weight is the source of truth; a category's share of a term is derived
-- from the weights of the term's assignments and never stored, so the two
-- cannot disagree. Every assignment made before R9 becomes "test, weight 10":
-- equal weights reproduce the plain average a teacher saw before weights
-- existed. Constant defaults are metadata only on PostgreSQL 18, so no row is
-- rewritten, and the v0.15.x pod's insert, which names neither column, writes
-- them during the rolling deploy: no fill trigger.
--
-- Both checks are added NOT VALID and validated in the same file, as 00174
-- does; every row holds the defaults, so the validation finds nothing, and
-- lock_timeout fails the file at once rather than queue writers behind the
-- ACCESS EXCLUSIVE the ALTERs take.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.assignments
  ADD COLUMN gradebook_category text NOT NULL DEFAULT 'test',
  ADD COLUMN gradebook_weight smallint NOT NULL DEFAULT 10;
ALTER TABLE app.assignments
  ADD CONSTRAINT assignments_gradebook_category_check CHECK (gradebook_category IN ('test', 'homework')) NOT VALID,
  ADD CONSTRAINT assignments_gradebook_weight_check CHECK (gradebook_weight BETWEEN 0 AND 100) NOT VALID;
ALTER TABLE app.assignments VALIDATE CONSTRAINT assignments_gradebook_category_check;
ALTER TABLE app.assignments VALIDATE CONSTRAINT assignments_gradebook_weight_check;

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- Nothing is refused: a v0.15.x binary never reads either column, and a
-- weight lost here is a teacher's setting, not a student's result.
ALTER TABLE app.assignments
  DROP COLUMN gradebook_weight,
  DROP COLUMN gradebook_category;
