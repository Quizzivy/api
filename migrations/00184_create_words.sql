-- +goose Up

-- A word of a list (T-R10.1): the term, its part of speech, its meaning, an
-- example, and an optional recording of how it is said. Without a recording the
-- browser's speech synthesis says it (DG-95).
--
-- A list holds a term once, whatever its case: T-R10.4 answers a second one as
-- WORD_EXISTS from words_list_term_key. [D-13] The ordinal key is deferrable
-- for a reorder inside one transaction; the ordinal is also the order in which
-- new words reach a student.
--
-- [D-05] The recording is a composite key to media_assets (id, kind) with the
-- kind held to audio, so a picture or a video can never be a pronunciation. It
-- is RESTRICT: an asset a word uses is not deleted (T-R10.7).
--
-- A word is deleted outright, and the review state of every student who met it
-- goes with it (00186), as the deck's confirmation says.
--
-- The foreign keys lock app.media_assets while the file runs, so lock_timeout
-- fails it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.words (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  list_id          uuid NOT NULL REFERENCES app.word_lists(id) ON DELETE CASCADE,
  ordinal          integer NOT NULL CHECK (ordinal >= 0),
  term             text NOT NULL CHECK (length(btrim(term)) BETWEEN 1 AND 120),
  part_of_speech   text CHECK (part_of_speech IN ('noun', 'verb', 'adjective', 'adverb', 'phrasal_verb')),
  meaning          text CHECK (length(meaning) <= 300),
  example          text CHECK (length(example) <= 500),
  audio_asset_id   uuid,
  audio_asset_kind app.media_kind,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT words_audio_pair CHECK ((audio_asset_id IS NULL) = (audio_asset_kind IS NULL)),
  CONSTRAINT words_audio_is_audio CHECK (audio_asset_kind IS NULL OR audio_asset_kind = 'audio'),
  CONSTRAINT words_audio_fkey FOREIGN KEY (audio_asset_id, audio_asset_kind)
    REFERENCES app.media_assets (id, kind) ON DELETE RESTRICT,
  CONSTRAINT words_list_ordinal_key UNIQUE (list_id, ordinal) DEFERRABLE INITIALLY IMMEDIATE
);

CREATE UNIQUE INDEX words_list_term_key ON app.words (list_id, lower(term));

-- Serves the RESTRICT key on an asset's delete, and the library's count of
-- what uses an asset.
CREATE INDEX words_audio_idx ON app.words (audio_asset_id) WHERE audio_asset_id IS NOT NULL;

CREATE TRIGGER words_set_updated_at BEFORE UPDATE ON app.words
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.words;
