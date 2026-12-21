-- +goose NO TRANSACTION
-- +goose Up

-- One grant of a word list to each colleague (T-R10.10), as 00160's keys have it
-- for tests and sets. It also serves the owner's lookup of a word list's grants
-- and the cascade from app.word_lists. CONCURRENTLY, because the table is in use;
-- one index per file, so an interrupted build leaves at most this one behind
-- (T-R2.10).
CREATE UNIQUE INDEX CONCURRENTLY content_shares_word_list_grantee_key
  ON app.content_shares (word_list_id, grantee_id)
  WHERE word_list_id IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS app.content_shares_word_list_grantee_key;
