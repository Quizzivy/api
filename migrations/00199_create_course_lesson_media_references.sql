-- +goose Up

-- Media inside a lesson's text (T-R10.7): every image or audio block of a body
-- that names a file is a row here, written in the same transaction as the body,
-- as question_media_references (00154) is for a question's prose. The delete
-- check, the sweep, the library's "used in" and a student's reach read these
-- rows rather than scan the JSON. A lesson's own file, media_asset_id, has no
-- row. The composite key onto media_assets (id, kind) refuses an image block
-- naming a recording, and RESTRICT stops a file's row going while a row names
-- it.
-- The foreign keys lock the tables they reference while the file runs, so
-- lock_timeout fails it at once rather than queue writers behind it.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.course_lesson_media_references (
  lesson_id        uuid NOT NULL REFERENCES app.course_lessons(id) ON DELETE CASCADE,
  media_asset_id   uuid NOT NULL,
  media_asset_kind app.media_kind NOT NULL,
  PRIMARY KEY (lesson_id, media_asset_id),
  CONSTRAINT course_lesson_media_references_media FOREIGN KEY (media_asset_id, media_asset_kind)
    REFERENCES app.media_assets(id, kind) ON DELETE RESTRICT
);
CREATE INDEX course_lesson_media_references_media_idx ON app.course_lesson_media_references (media_asset_id);

-- No row may name a file the sweep removed, and one that names a file the
-- sweep waits on stops the wait (00113), as on every table that names a file.
CREATE TRIGGER course_lesson_media_references_media_binding_guard
  BEFORE INSERT OR UPDATE OF media_asset_id ON app.course_lesson_media_references
  FOR EACH ROW EXECUTE FUNCTION app.media_asset_binding_guard();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.course_lesson_media_references;
