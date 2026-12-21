-- +goose Up

-- T-R10.10: a grant may name a course, by the recipe in 00160. The foreign key
-- and the three checks are added NOT VALID and then validated, so the table is
-- not scanned under the lock that adds them. No owner column: the owner is the
-- course's own.
SET LOCAL lock_timeout = '5s';

ALTER TABLE app.content_shares ADD COLUMN course_id uuid;
ALTER TABLE app.content_shares
  ADD CONSTRAINT content_shares_course_id_fkey FOREIGN KEY (course_id) REFERENCES app.courses(id) ON DELETE CASCADE NOT VALID;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_course_id_fkey;

ALTER TABLE app.content_shares
  DROP CONSTRAINT content_shares_kind_check,
  DROP CONSTRAINT content_shares_one_resource,
  DROP CONSTRAINT content_shares_kind_matches;
ALTER TABLE app.content_shares
  ADD CONSTRAINT content_shares_kind_check CHECK (kind IN ('test', 'question_set', 'word_list', 'course')) NOT VALID,
  ADD CONSTRAINT content_shares_one_resource CHECK (num_nonnulls(test_id, question_set_id, word_list_id, course_id) = 1) NOT VALID,
  ADD CONSTRAINT content_shares_kind_matches CHECK ((kind = 'test') = (test_id IS NOT NULL)
    AND (kind = 'question_set') = (question_set_id IS NOT NULL)
    AND (kind = 'word_list') = (word_list_id IS NOT NULL)
    AND (kind = 'course') = (course_id IS NOT NULL)) NOT VALID;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_kind_check;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_one_resource;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_kind_matches;

-- +goose Down
SET LOCAL lock_timeout = '5s';

-- A grant is a teacher's decision and nothing can rebuild it, so the column
-- goes only while no course is shared.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM app.content_shares WHERE kind = 'course') THEN
    RAISE EXCEPTION 'content_shares still holds grants of a course';
  END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE app.content_shares
  DROP CONSTRAINT content_shares_kind_check,
  DROP CONSTRAINT content_shares_one_resource,
  DROP CONSTRAINT content_shares_kind_matches;
ALTER TABLE app.content_shares
  ADD CONSTRAINT content_shares_kind_check CHECK (kind IN ('test', 'question_set', 'word_list')) NOT VALID,
  ADD CONSTRAINT content_shares_one_resource CHECK (num_nonnulls(test_id, question_set_id, word_list_id) = 1) NOT VALID,
  ADD CONSTRAINT content_shares_kind_matches CHECK ((kind = 'test') = (test_id IS NOT NULL)
    AND (kind = 'question_set') = (question_set_id IS NOT NULL)
    AND (kind = 'word_list') = (word_list_id IS NOT NULL)) NOT VALID;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_kind_check;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_one_resource;
ALTER TABLE app.content_shares VALIDATE CONSTRAINT content_shares_kind_matches;
ALTER TABLE app.content_shares DROP COLUMN course_id;
