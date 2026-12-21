-- Fixtures for the live E2E suite (E2E 2, 5, 6, 7, 9).
--
-- Separate from 02-dev-assignments.sql because these exist to be consumed:
-- every run starts an attempt against them, and their policies are set to the
-- extremes the scenarios need rather than to anything a teacher would choose.
-- E2E 8 is not here — it needs a real audio object, so it authors its own test
-- through the admin UI.
--
-- They rely on 01 (the Admin …00a1 and the class …00c1) and share 02's
-- published test version (…dd01, …dd02), so the frozen-question invariants in
-- 99-assert.sql already hold for them.
--
-- max_attempts is 50 rather than 1: a developer runs the suite repeatedly
-- against one database, and an exhausted assignment fails as "hết lượt" rather
-- than as the thing under test.

-- --------------------------------------------------------- E2E 5 · the timer
-- One minute is the contract's floor (duration_minutes BETWEEN 1 AND 600), and
-- the deadline is min(startedAt + duration, closesAt), so this is the shortest
-- attempt the product can express.
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes,
   max_attempts, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-00000000ee01'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  1,
  50,
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

-- ----------------------------------------------------- E2E 6 · the away rule
-- min_away_ms 0 counts any blur/focus pair, and max_focus_loss 1 puts the
-- student one episode from the limit, so the dialog appears on the first one.
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes,
   max_attempts, integrity_max_focus_loss, integrity_min_away_ms,
   integrity_on_limit_exceeded, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-00000000ee02'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  45,
  50,
  1,
  0,
  'flag',
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

-- ------------------------------------------------- E2E 7 · session takeover
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes,
   max_attempts, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-00000000ee03'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  45,
  50,
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

-- --------------------------------------- E2E 2's middle · answers survive
-- Its own assignment rather than sharing E2E 7's: the specs run in parallel,
-- and two of them on one assignment is the session takeover under test.
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes,
   max_attempts, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-00000000ee05'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  45,
  50,
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

-- ------------------------------------------ E2E 9 · the payload boundary
-- Its own assignment for the same reason as E2E 2's: the specs run in
-- parallel, and a second spec on one assignment is a session takeover.
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes,
   max_attempts, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-00000000ee09'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  45,
  50,
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.assignment_classes (assignment_id, class_id)
SELECT a, '01935000-0000-7000-8000-0000000000c1'::uuid
  FROM unnest(ARRAY[
    '01935000-0000-7000-8000-00000000ee01'::uuid,
    '01935000-0000-7000-8000-00000000ee02'::uuid,
    '01935000-0000-7000-8000-00000000ee03'::uuid,
    '01935000-0000-7000-8000-00000000ee05'::uuid,
    '01935000-0000-7000-8000-00000000ee09'::uuid
  ]) AS a
ON CONFLICT DO NOTHING;

-- ----------------------------------------- E2E 9 · courses and flashcards
-- What a student reads of Learn (R10, T-R10.11), given to 01's class:
--
--   a word list, practised on its own, with a meaning on each card;
--   a course whose first unit holds a lesson of each kind, all but the test
--   done by hocvien@quizzivy.com, so every one of them is open, and a draft;
--   a second unit that opens in ten years, so its lesson stays locked while it
--   holds a text the walk must not find;
--   a draft course.
--
-- A second class, which the student is not in, has a course and a list of its
-- own: both answer 404. The video and the recording are rows without an object
-- behind them, like 08's files, so nothing plays. 02's paper is the test
-- lesson's, through an assignment of its own.
INSERT INTO app.classes (id, name, teacher_id)
VALUES ('01935000-0000-7000-8000-000000000491', 'E2E 9 · another class', '01935000-0000-7000-8000-0000000000a1')
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.media_assets
  (id, kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id, display_name)
SELECT v.id::uuid, v.kind::app.media_kind, v.key, v.mime, 1000, 60000, v.name, sha256(convert_to(v.key, 'UTF8')),
       '01935000-0000-7000-8000-0000000000a1', '01935000-0000-7000-8000-0000000000a1', v.name
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000401', 'video', 'video/01935000-0000-7000-8000-000000000401.mp4', 'video/mp4',  'E2E 9 · lesson.mp4'),
    ('01935000-0000-7000-8000-000000000402', 'audio', 'audio/01935000-0000-7000-8000-000000000402.mp3', 'audio/mpeg', 'E2E 9 · lesson.mp3')
  ) AS v(id, kind, key, mime, name)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.word_lists (id, owner_id, name, level, created_by)
SELECT v.id::uuid, '01935000-0000-7000-8000-0000000000a1', v.name, 'a2', '01935000-0000-7000-8000-0000000000a1'
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000411', 'E2E 9 · street food'),
    ('01935000-0000-7000-8000-000000000412', 'E2E 9 · another class''s words')
  ) AS v(id, name)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.words (id, list_id, ordinal, term, part_of_speech, meaning, example)
SELECT v.id::uuid, v.list::uuid, v.ordinal, v.term, 'noun', v.meaning, v.example
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000421', '01935000-0000-7000-8000-000000000411', 0, 'stall',  'quầy hàng', 'She runs a noodle stall.'),
    ('01935000-0000-7000-8000-000000000422', '01935000-0000-7000-8000-000000000411', 1, 'skewer', 'xiên que',  'He bought two skewers.'),
    ('01935000-0000-7000-8000-000000000423', '01935000-0000-7000-8000-000000000412', 0, 'secret', 'bí mật',    'Keep it a secret.')
  ) AS v(id, list, ordinal, term, meaning, example)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.flashcard_assignments (word_list_id, class_id, daily_reminder, assigned_by)
SELECT v.list::uuid, v.class::uuid, false, '01935000-0000-7000-8000-0000000000a1'
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000411', '01935000-0000-7000-8000-0000000000c1'),
    ('01935000-0000-7000-8000-000000000412', '01935000-0000-7000-8000-000000000491')
  ) AS v(list, class)
ON CONFLICT (word_list_id, class_id) DO NOTHING;

INSERT INTO app.courses (id, owner_id, title, level, status, created_by)
SELECT v.id::uuid, '01935000-0000-7000-8000-0000000000a1', v.title, 'a2', v.status, '01935000-0000-7000-8000-0000000000a1'
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000431', 'E2E 9 · every kind of lesson', 'published'),
    ('01935000-0000-7000-8000-000000000432', 'E2E 9 · a draft course',       'draft'),
    ('01935000-0000-7000-8000-000000000433', 'E2E 9 · another class''s course', 'published')
  ) AS v(id, title, status)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.course_units (id, course_id, ordinal, title, release_rule, release_on)
SELECT v.id::uuid, v.course::uuid, v.ordinal, v.title, v.rule, CASE WHEN v.rule = 'on_date' THEN current_date + 3650 END
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000441', '01935000-0000-7000-8000-000000000431', 0, 'Open',    'open'),
    ('01935000-0000-7000-8000-000000000442', '01935000-0000-7000-8000-000000000431', 1, 'Later',   'on_date'),
    ('01935000-0000-7000-8000-000000000443', '01935000-0000-7000-8000-000000000432', 0, 'Draft',   'open'),
    ('01935000-0000-7000-8000-000000000444', '01935000-0000-7000-8000-000000000433', 0, 'Another', 'open')
  ) AS v(id, course, ordinal, title, rule)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.course_lessons
  (id, unit_id, ordinal, kind, title, status, published_at, minutes, body, media_asset_id, media_asset_kind, word_list_id, test_id)
SELECT v.id::uuid, v.unit::uuid, v.ordinal, v.kind, v.title, v.status, CASE WHEN v.status = 'published' THEN now() - interval '1 day' END, 10,
       CASE WHEN v.text IS NOT NULL THEN jsonb_build_object('format', 'semantic_v1', 'blocks', jsonb_build_array(jsonb_build_object(
         'type', 'paragraph', 'content', jsonb_build_array(jsonb_build_object('type', 'text', 'text', v.text, 'marks', '[]'::jsonb))))) END,
       v.media::uuid, CASE WHEN v.media IS NOT NULL THEN (CASE v.kind WHEN 'video' THEN 'video' ELSE 'audio' END)::app.media_kind END,
       v.list::uuid, v.test::uuid
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000451', '01935000-0000-7000-8000-000000000441', 0, 'reading',    'Read',       'published', 'Street food is cheap.', NULL, NULL, NULL),
    ('01935000-0000-7000-8000-000000000452', '01935000-0000-7000-8000-000000000441', 1, 'video',      'Watch',      'published', 'Notes on the video.', '01935000-0000-7000-8000-000000000401', NULL, NULL),
    ('01935000-0000-7000-8000-000000000453', '01935000-0000-7000-8000-000000000441', 2, 'listening',  'Listen',     'published', NULL, '01935000-0000-7000-8000-000000000402', NULL, NULL),
    ('01935000-0000-7000-8000-000000000454', '01935000-0000-7000-8000-000000000441', 3, 'flashcards', 'Practise',   'published', NULL, NULL, '01935000-0000-7000-8000-000000000411', NULL),
    ('01935000-0000-7000-8000-000000000455', '01935000-0000-7000-8000-000000000441', 4, 'test',       'Take the test', 'published', NULL, NULL, NULL, '01935000-0000-7000-8000-00000000dd01'),
    ('01935000-0000-7000-8000-000000000456', '01935000-0000-7000-8000-000000000441', 5, 'reading',    'Not ready',  'draft',     'A draft no student may read.', NULL, NULL, NULL),
    ('01935000-0000-7000-8000-000000000457', '01935000-0000-7000-8000-000000000442', 0, 'reading',    'Locked',     'published', 'A text that is still locked.', NULL, NULL, NULL),
    ('01935000-0000-7000-8000-000000000458', '01935000-0000-7000-8000-000000000443', 0, 'reading',    'In a draft', 'published', 'A lesson of a draft course.', NULL, NULL, NULL),
    ('01935000-0000-7000-8000-000000000459', '01935000-0000-7000-8000-000000000444', 0, 'reading',    'Elsewhere',  'published', 'A lesson of another class.', NULL, NULL, NULL)
  ) AS v(id, unit, ordinal, kind, title, status, text, media, list, test)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by)
SELECT v.course::uuid, v.class::uuid, current_date - 1, 'self_paced', '01935000-0000-7000-8000-0000000000a1'
  FROM (VALUES
    ('01935000-0000-7000-8000-000000000431', '01935000-0000-7000-8000-0000000000c1'),
    ('01935000-0000-7000-8000-000000000432', '01935000-0000-7000-8000-0000000000c1'),
    ('01935000-0000-7000-8000-000000000433', '01935000-0000-7000-8000-000000000491')
  ) AS v(course, class)
ON CONFLICT (course_id, class_id) DO NOTHING;

-- The test lesson's assignment, as giving the course to the class makes it.
INSERT INTO app.assignments
  (id, test_id, test_version_id, course_lesson_id, opens_at, closes_at, duration_minutes,
   max_attempts, published_at, created_by)
VALUES (
  '01935000-0000-7000-8000-000000000461'::uuid,
  '01935000-0000-7000-8000-00000000dd01'::uuid,
  '01935000-0000-7000-8000-00000000dd02'::uuid,
  '01935000-0000-7000-8000-000000000455'::uuid,
  now() - interval '1 hour',
  now() + interval '30 days',
  45,
  50,
  now() - interval '1 hour',
  '01935000-0000-7000-8000-0000000000a1'
)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.assignment_classes (assignment_id, class_id)
VALUES ('01935000-0000-7000-8000-000000000461'::uuid, '01935000-0000-7000-8000-0000000000c1'::uuid)
ON CONFLICT DO NOTHING;

INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at)
SELECT l.id, u.id, now() - interval '1 hour'
  FROM app.course_lessons l
  JOIN app.users u ON u.email = 'hocvien@quizzivy.com'
 WHERE l.unit_id = '01935000-0000-7000-8000-000000000441' AND l.status = 'published' AND l.kind <> 'test'
ON CONFLICT DO NOTHING;
