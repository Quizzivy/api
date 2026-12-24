-- +goose Up

-- A listening file may run 45 minutes and hold 95 MiB (T-V11.8): a whole IELTS
-- or TOEIC listening section in one recording. 95 MiB, 99,614,720 bytes, is what
-- a video may hold already, the most that passes under the 100 MB request body
-- Cloudflare lets through. Images and videos keep their rules. Each check is
-- added NOT VALID and then validated; every row passes, since both only widen.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.media_assets
  DROP CONSTRAINT media_assets_duration_by_kind,
  DROP CONSTRAINT media_assets_bytes_by_kind,
  ADD CONSTRAINT media_assets_duration_by_kind CHECK (CASE kind
    WHEN 'audio' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 2700000
    WHEN 'video' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 1800000
    ELSE duration_ms IS NULL END) NOT VALID,
  ADD CONSTRAINT media_assets_bytes_by_kind CHECK (bytes > 0 AND bytes <= CASE kind
    WHEN 'image' THEN 10485760 ELSE 99614720 END) NOT VALID;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_duration_by_kind;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_bytes_by_kind;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM app.media_assets WHERE kind = 'audio' AND (duration_ms > 300000 OR bytes > 52428800)) THEN
    RAISE EXCEPTION 'a long listening file exists; the previous checks would refuse it';
  END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE app.media_assets
  DROP CONSTRAINT media_assets_bytes_by_kind,
  DROP CONSTRAINT media_assets_duration_by_kind,
  ADD CONSTRAINT media_assets_duration_by_kind CHECK (CASE kind
    WHEN 'audio' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 300000
    WHEN 'video' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 1800000
    ELSE duration_ms IS NULL END) NOT VALID,
  ADD CONSTRAINT media_assets_bytes_by_kind CHECK (bytes > 0 AND bytes <= CASE kind
    WHEN 'audio' THEN 52428800 WHEN 'video' THEN 99614720 ELSE 10485760 END) NOT VALID;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_duration_by_kind;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_bytes_by_kind;
