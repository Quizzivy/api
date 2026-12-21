-- +goose NO TRANSACTION
-- +goose Up

-- One grant of a course to each colleague (T-R10.10), as 00160's keys have it
-- for tests and sets. It also serves the owner's lookup of a course's grants
-- and the cascade from app.courses. CONCURRENTLY, because the table is in use;
-- one index per file, so an interrupted build leaves at most this one behind
-- (T-R2.10).
CREATE UNIQUE INDEX CONCURRENTLY content_shares_course_grantee_key
  ON app.content_shares (course_id, grantee_id)
  WHERE course_id IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS app.content_shares_course_grantee_key;
