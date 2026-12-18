-- +goose Up

-- Video as a media kind (T-R10.2, DG-94): the enum value and nothing else,
-- because a value added in a transaction cannot be used before it commits;
-- 00189 uses it. IF NOT EXISTS lets a second Up pass after the Down below,
-- which keeps the value.
ALTER TYPE app.media_kind ADD VALUE IF NOT EXISTS 'video';

-- +goose Down

-- The value stays: PostgreSQL cannot drop one, and rebuilding the type would
-- rewrite media_assets and every composite key onto its (id, kind). Unused it
-- is harmless, so the Down only refuses while a row uses it.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM app.media_assets WHERE kind::text = 'video') THEN
    RAISE EXCEPTION 'a video asset exists; the previous release does not know the kind';
  END IF;
END
$$;
-- +goose StatementEnd
