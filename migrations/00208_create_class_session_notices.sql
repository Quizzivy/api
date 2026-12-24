-- +goose Up

-- What a class was told about its sessions (T-V11.4). The first change a
-- teacher asks to tell the class about opens a notice, the changes of the ten
-- minutes after it join it, and the class gets one item in the app and one
-- email for all of them. entries is the changes, one for each session or weekly
-- series, each with what the class knew before the notice and what holds now
-- (timetable/domain.Entry); authors is who made them, the latest last. A row is
-- written in the transaction of the change it tells, under the class row's lock,
-- so one class never has two notices open.
--
-- The email is written when the notice opens and reads this row when it is
-- sent. A row is not needed after that; the writer that opens a class's next
-- notice deletes its old ones.
--
-- class_id is CASCADE: a class that is deleted tells nobody. authors has no
-- foreign key, as an array cannot, and a reader joins app.users for the names.
SET LOCAL lock_timeout = '5s';

CREATE TABLE app.class_session_notices (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  class_id   uuid NOT NULL REFERENCES app.classes(id) ON DELETE CASCADE,
  opened_at  timestamptz NOT NULL,
  entries    jsonb NOT NULL CHECK (jsonb_typeof(entries) = 'array'),
  authors    uuid[] NOT NULL CHECK (cardinality(authors) > 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

-- The class's open notice, and its old ones.
CREATE INDEX class_session_notices_class_opened_idx ON app.class_session_notices (class_id, opened_at);

CREATE TRIGGER class_session_notices_set_updated_at BEFORE UPDATE ON app.class_session_notices
  FOR EACH ROW EXECUTE FUNCTION app.set_updated_at();

-- quizzivy_app holds SELECT, INSERT, UPDATE and DELETE through the default
-- privileges of 00009.

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP TABLE app.class_session_notices;
