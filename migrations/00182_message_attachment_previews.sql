-- +goose Up

-- A picture's preview (DG-234, Quizzivy/web#222): a JPEG of at most 640 pixels
-- on its long side that the server makes from a PNG or a JPEG, so a thread can
-- show the picture in its bubble and reserve its box before it loads. It is
-- stored beside the file, at preview_key under messages/, and the housekeeping
-- keeps an object only while a row names it, as storage_key or as preview_key.
--
-- preview_tried is set once the server has tried: by the upload since this
-- file, and by the housekeeping's backfill for a picture uploaded before it. A
-- picture it could not decode within its limits stays tried with no preview,
-- and is shown as a chip. A file that is not a picture is never tried.
--
-- The upload writes the columns with the row. The backfill writes them once
-- on a row that exists already, so the app role, which may not rewrite a file
-- (00163), is granted UPDATE on these four columns alone; a CHECK keeps the
-- three preview columns together. Constant defaults and NULLs are metadata
-- only on PostgreSQL 18, so no row is rewritten, and the v0.16.4 binary's
-- insert, which names none of them, leaves a picture untried for the backfill.
-- lock_timeout fails the file at once rather than queue writers behind the
-- ACCESS EXCLUSIVE the ALTERs take; the table is small, so the unique index
-- and the validation are quick.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.message_attachments
  ADD COLUMN preview_key text,
  ADD COLUMN preview_width smallint,
  ADD COLUMN preview_height smallint,
  ADD COLUMN preview_tried boolean NOT NULL DEFAULT false;
ALTER TABLE app.message_attachments
  ADD CONSTRAINT message_attachments_preview_key_key UNIQUE (preview_key),
  ADD CONSTRAINT message_attachments_preview_check CHECK (
    (preview_key IS NULL) = (preview_width IS NULL)
    AND (preview_key IS NULL) = (preview_height IS NULL)
    AND (preview_key IS NULL OR preview_tried)
    AND preview_width BETWEEN 1 AND 640
    AND preview_height BETWEEN 1 AND 640) NOT VALID;
ALTER TABLE app.message_attachments VALIDATE CONSTRAINT message_attachments_preview_check;

GRANT UPDATE (preview_key, preview_width, preview_height, preview_tried) ON app.message_attachments TO quizzivy_app;

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- The objects of the previews stay until the housekeeping's sweep of objects
-- no row names removes them.
REVOKE UPDATE (preview_key, preview_width, preview_height, preview_tried) ON app.message_attachments FROM quizzivy_app;
ALTER TABLE app.message_attachments
  DROP CONSTRAINT message_attachments_preview_check,
  DROP CONSTRAINT message_attachments_preview_key_key,
  DROP COLUMN preview_tried,
  DROP COLUMN preview_height,
  DROP COLUMN preview_width,
  DROP COLUMN preview_key;
