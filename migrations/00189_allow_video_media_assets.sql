-- +goose Up

-- What a video asset may be (T-R10.2): MP4, at most 95 MiB and 30 minutes
-- (O-R10.1). 95 MiB is 99,614,720 bytes, which with the multipart framing
-- stays under the 100 MB request body Cloudflare lets through. Audio and
-- images keep their rules. Each check is added NOT VALID and then validated;
-- every row passes, since no video exists yet.
--
-- The foreign keys are untouched, so lock_timeout only guards the tables the
-- ALTERs lock: a blocked file fails at once rather than queue writers.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.media_assets
  DROP CONSTRAINT media_assets_mime_type_check,
  DROP CONSTRAINT media_assets_duration_ms_check,
  DROP CONSTRAINT media_assets_audio_has_duration,
  DROP CONSTRAINT media_assets_kind_matches_mime,
  DROP CONSTRAINT media_assets_bytes_by_kind,
  ADD CONSTRAINT media_assets_mime_type_check CHECK (mime_type IN
    ('audio/mpeg', 'audio/mp4', 'audio/aac', 'image/png', 'image/jpeg', 'image/webp', 'video/mp4')) NOT VALID,
  ADD CONSTRAINT media_assets_kind_matches_mime CHECK (mime_type LIKE CASE kind
    WHEN 'audio' THEN 'audio/%' WHEN 'image' THEN 'image/%' WHEN 'video' THEN 'video/%' END) NOT VALID,
  -- Audio and video have a duration and an image has none, in both directions.
  ADD CONSTRAINT media_assets_duration_by_kind CHECK (CASE kind
    WHEN 'audio' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 300000
    WHEN 'video' THEN duration_ms IS NOT NULL AND duration_ms BETWEEN 1 AND 1800000
    ELSE duration_ms IS NULL END) NOT VALID,
  ADD CONSTRAINT media_assets_bytes_by_kind CHECK (bytes > 0 AND bytes <= CASE kind
    WHEN 'audio' THEN 52428800 WHEN 'video' THEN 99614720 ELSE 10485760 END) NOT VALID;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_mime_type_check;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_kind_matches_mime;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_duration_by_kind;
ALTER TABLE app.media_assets VALIDATE CONSTRAINT media_assets_bytes_by_kind;

-- A video belongs to a lesson and never to a question or a group, live or
-- frozen: no paper plays one. group_recordings and
-- test_version_group_recordings already hold audio alone (00037, 00039), and
-- so do words (00184).
ALTER TABLE app.questions
  ADD CONSTRAINT questions_media_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.questions VALIDATE CONSTRAINT questions_media_not_video;
ALTER TABLE app.question_media_references
  ADD CONSTRAINT question_media_references_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.question_media_references VALIDATE CONSTRAINT question_media_references_not_video;
ALTER TABLE app.group_stimulus_assets
  ADD CONSTRAINT group_stimulus_assets_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.group_stimulus_assets VALIDATE CONSTRAINT group_stimulus_assets_not_video;
ALTER TABLE app.test_version_questions
  ADD CONSTRAINT tvq_media_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.test_version_questions VALIDATE CONSTRAINT tvq_media_not_video;
ALTER TABLE app.test_version_question_media_references
  ADD CONSTRAINT tvq_media_references_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.test_version_question_media_references VALIDATE CONSTRAINT tvq_media_references_not_video;
ALTER TABLE app.test_version_group_assets
  ADD CONSTRAINT tvga_not_video CHECK (media_asset_kind <> 'video') NOT VALID;
ALTER TABLE app.test_version_group_assets VALIDATE CONSTRAINT tvga_not_video;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM app.media_assets WHERE kind = 'video') THEN
    RAISE EXCEPTION 'a video asset exists; the previous checks would refuse it';
  END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE app.test_version_group_assets DROP CONSTRAINT tvga_not_video;
ALTER TABLE app.test_version_question_media_references DROP CONSTRAINT tvq_media_references_not_video;
ALTER TABLE app.test_version_questions DROP CONSTRAINT tvq_media_not_video;
ALTER TABLE app.group_stimulus_assets DROP CONSTRAINT group_stimulus_assets_not_video;
ALTER TABLE app.question_media_references DROP CONSTRAINT question_media_references_not_video;
ALTER TABLE app.questions DROP CONSTRAINT questions_media_not_video;

ALTER TABLE app.media_assets
  DROP CONSTRAINT media_assets_bytes_by_kind,
  DROP CONSTRAINT media_assets_duration_by_kind,
  DROP CONSTRAINT media_assets_kind_matches_mime,
  DROP CONSTRAINT media_assets_mime_type_check,
  ADD CONSTRAINT media_assets_mime_type_check CHECK (mime_type IN
    ('audio/mpeg', 'audio/mp4', 'audio/aac', 'image/png', 'image/jpeg', 'image/webp')),
  ADD CONSTRAINT media_assets_duration_ms_check
    CHECK (duration_ms IS NULL OR (duration_ms > 0 AND duration_ms <= 300000)),
  ADD CONSTRAINT media_assets_audio_has_duration
    CHECK ((kind = 'audio') = (duration_ms IS NOT NULL)),
  ADD CONSTRAINT media_assets_kind_matches_mime
    CHECK ((kind = 'audio') = (mime_type LIKE 'audio/%')),
  ADD CONSTRAINT media_assets_bytes_by_kind
    CHECK (bytes > 0 AND bytes <= CASE WHEN kind = 'audio' THEN 52428800 ELSE 10485760 END);
