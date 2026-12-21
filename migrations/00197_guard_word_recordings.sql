-- +goose Up

-- A word's recording is held to the rule every other name of a file is held to
-- (00113): no word may name a file the sweep removed, and one that names a file
-- the sweep waits on stops the wait. 00184 left it out. It needs a function of
-- its own, because 00113's reads media_asset_id and a word calls the column
-- audio_asset_id.
--
-- No word exists before R10 is released, so nothing stored has to be checked.
SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
CREATE FUNCTION app.word_audio_binding_guard() RETURNS trigger
LANGUAGE plpgsql AS $fn$
BEGIN
  IF NEW.audio_asset_id IS NULL
     OR (TG_OP = 'UPDATE' AND NEW.audio_asset_id IS NOT DISTINCT FROM OLD.audio_asset_id) THEN
    RETURN NEW;
  END IF;
  UPDATE app.media_assets
     SET unreferenced_at = NULL
   WHERE id = NEW.audio_asset_id AND unreferenced_at IS NOT NULL AND purged_at IS NULL;
  IF EXISTS (SELECT 1 FROM app.media_assets WHERE id = NEW.audio_asset_id AND purged_at IS NOT NULL) THEN
    RAISE EXCEPTION 'media asset % was removed from storage and cannot be bound', NEW.audio_asset_id
      USING ERRCODE = 'check_violation', TABLE = TG_TABLE_NAME, CONSTRAINT = 'media_assets_purged_binding';
  END IF;
  RETURN NEW;
END;
$fn$;
-- +goose StatementEnd

CREATE TRIGGER words_audio_binding_guard
  BEFORE INSERT OR UPDATE OF audio_asset_id ON app.words
  FOR EACH ROW EXECUTE FUNCTION app.word_audio_binding_guard();

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TRIGGER words_audio_binding_guard ON app.words;
DROP FUNCTION app.word_audio_binding_guard();
