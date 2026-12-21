-- +goose Up

-- A lesson of a unit (T-R10.3), of one of five kinds. Each kind holds its own
-- thing and no other: a reading its text, a video or a listening its file, a
-- flashcards lesson a word list, and a test lesson a test, which reaches a
-- class as an ordinary assignment (00195). A draft may still lack it; a
-- published lesson may not.
--
-- body is a semantic_v1 document that the application validates: the text of a
-- reading, or the notes under a video or a recording.
--
-- published_at is when the lesson was last published. T-R10.9 reads it so that
-- a lesson published late never locks again what a student had already reached.
--
-- [D-05] The file is a composite key to media_assets (id, kind), with the kind
-- held to the lesson's. It is RESTRICT, as the list and the test are: none of
-- the three is purged from under a lesson. [D-13] The ordinal key is
-- deferrable for a reorder, or a move between units, inside one transaction.
--
-- The foreign keys lock app.media_assets and app.tests while the file runs, so
-- lock_timeout fails it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.course_lessons (
  id               uuid PRIMARY KEY DEFAULT uuidv7(),
  unit_id          uuid NOT NULL REFERENCES app.course_units(id) ON DELETE CASCADE,
  ordinal          smallint NOT NULL CHECK (ordinal >= 0),
  kind             text NOT NULL CHECK (kind IN ('reading', 'video', 'listening', 'flashcards', 'test')),
  title            text NOT NULL CHECK (length(btrim(title)) BETWEEN 1 AND 160),
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
  published_at     timestamptz,
  minutes          smallint CHECK (minutes BETWEEN 1 AND 240),
  body             jsonb,
  media_asset_id   uuid,
  media_asset_kind app.media_kind,
  word_list_id     uuid REFERENCES app.word_lists(id) ON DELETE RESTRICT,
  test_id          uuid REFERENCES app.tests(id) ON DELETE RESTRICT,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),

  CONSTRAINT course_lessons_published_at CHECK ((status = 'published') = (published_at IS NOT NULL)),
  CONSTRAINT course_lessons_body_by_kind CHECK (body IS NULL OR
    (kind IN ('reading', 'video', 'listening') AND jsonb_typeof(body) = 'object'
      AND (body->>'format' = 'semantic_v1') IS TRUE)),
  CONSTRAINT course_lessons_media_pair CHECK ((media_asset_id IS NULL) = (media_asset_kind IS NULL)),
  CONSTRAINT course_lessons_media_by_kind CHECK (media_asset_kind IS NULL OR CASE kind
    WHEN 'video' THEN media_asset_kind = 'video'
    WHEN 'listening' THEN media_asset_kind = 'audio'
    ELSE false END),
  CONSTRAINT course_lessons_word_list_by_kind CHECK (word_list_id IS NULL OR kind = 'flashcards'),
  CONSTRAINT course_lessons_test_by_kind CHECK (test_id IS NULL OR kind = 'test'),
  CONSTRAINT course_lessons_published_is_whole CHECK (status = 'draft' OR CASE kind
    WHEN 'reading' THEN body IS NOT NULL
    WHEN 'flashcards' THEN word_list_id IS NOT NULL
    WHEN 'test' THEN test_id IS NOT NULL
    ELSE media_asset_id IS NOT NULL END),
  CONSTRAINT course_lessons_media_fkey FOREIGN KEY (media_asset_id, media_asset_kind)
    REFERENCES app.media_assets (id, kind) ON DELETE RESTRICT,
  CONSTRAINT course_lessons_unit_ordinal_key UNIQUE (unit_id, ordinal) DEFERRABLE INITIALLY IMMEDIATE
);

-- Each serves the RESTRICT key on what it names, and the question "which
-- lessons use this".
CREATE INDEX course_lessons_media_idx ON app.course_lessons (media_asset_id) WHERE media_asset_id IS NOT NULL;
CREATE INDEX course_lessons_word_list_idx ON app.course_lessons (word_list_id) WHERE word_list_id IS NOT NULL;
CREATE INDEX course_lessons_test_idx ON app.course_lessons (test_id) WHERE test_id IS NOT NULL;

-- No lesson may name a file the sweep removed, and one that names a file the
-- sweep waits on stops the wait (00113), as on every table that names a file.
CREATE TRIGGER course_lessons_media_binding_guard
  BEFORE INSERT OR UPDATE OF media_asset_id ON app.course_lessons
  FOR EACH ROW EXECUTE FUNCTION app.media_asset_binding_guard();

CREATE TRIGGER course_lessons_set_updated_at BEFORE UPDATE ON app.course_lessons
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.course_lessons;
