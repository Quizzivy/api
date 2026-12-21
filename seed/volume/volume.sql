-- Volume seed (T-R9.10): a multi-teacher centre after about three years, for the query review
-- at volume (T-R9.11). Never part of `make seed`: that target globs seed/*.sql, and this file
-- is in a subfolder. Load it with `make seed-volume`, which refuses a host that is not local or
-- a CI service, into a database that has just been migrated and holds nothing else.
--
-- What it writes, every row from generate_series and set-based SQL:
--   1 Admin, 7 Teachers and 400 Students, the password of every one `quizzivy-dev`
--   9 terms, three a year, 16 weeks each with a week between, the last holding today (R8)
--   24 classes in six cohorts of four, each running a fixed span of terms; the twelve whose
--     span has ended are archived. About 600 memberships: a student is in one class, many
--     move on to a later one or take a second at the same time; every member is tied to the
--     class's teacher (shared/ties), as the binary writes it with the enrolment
--   600 bank questions with level and skill (R4), owned by the teachers; 60 tests, each with
--     two published versions (120), frozen as publish freezes them, the draft as the second
--   900 assignments spread over the class-terms, 70 % Test and 30 % Homework, with mixed
--     gradebook weights (R9); half the homework is flexible (F1); a tenth also given to a
--     sibling class of the same teacher; a few individual extensions
--   24,000 attempts, one or two per student and assignment, only by members who had joined
--     before it opened: 5 % waiting for grading, 1 % voided, 3 % flagged by the leaving rule,
--     a few in progress on what is open now; answers as submit and grading leave them, so
--     every score is the sum of its answers, and about 1,000,000 integrity events whose
--     counted absences are the attempt's focus_loss_count
--   3,000 class sessions with their registers (R8), from weekly series per class and term
--   a year of daily activity (R5), 50,000 notifications (R4) and 20,000 messages (R7) in
--     class channels, direct threads and colleague threads, with their read markers
--   60 word lists of 50 words given to the classes, 120,000 word reviews and 100,000 days of
--     practice; 12 courses of 60 units and 300 lessons followed by the classes, 50,000
--     finished lessons and the papers handed in for their test lessons (R10)
--
-- Dates count from the day it runs: the current term began on the Monday fourteen weeks
-- before this week's, so every run has the same shape, and Reports, the Gradebook's current
-- term and the activity windows read the same kind of data whenever it was loaded. Ids are
-- fixed (pg_temp.fid) or carry their row's time in a UUIDv7 prefix and a fixed tail
-- (pg_temp.tid), so lists ordered by id read newest first as they do in the product. Every
-- random choice is a hash of the row's numbers (pg_temp.r), so a run on a given day writes
-- the same rows. Exact counts are taken by ranking the candidates, not by chance.
--
-- The notifications are the newest 50,000 of what that history would have written, about
-- eighteen months of it. The API deletes those older than 180 days when it starts (the
-- notifications Retention), and cmd/maintenance's retention sweep would remove old integrity
-- events and answers; measure against a copy, or seed again after either has run.
--
-- The whole file is one transaction, and refuses a database that already holds an account or
-- a term: the terms would overlap the dev seed's, and the counts it asserts at the end would
-- not be this file's alone. The last statement analyses its tables.

BEGIN;

SET LOCAL work_mem = '256MB';
SET LOCAL synchronous_commit = off;

DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM app.users) OR EXISTS (SELECT 1 FROM app.terms) THEN
    RAISE EXCEPTION 'seed-volume: this database already holds accounts or terms; load the volume seed into a database that has just been migrated (drop it, create it, migrate, then make seed-volume)';
  END IF;
END $$;

-- ----------------------------------------------------------------------------- helpers
-- A number in [0, 1) from two keys: the same keys give the same number on every run.
CREATE FUNCTION pg_temp.r(a bigint, b bigint) RETURNS float8
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT ((hashint8extended(a, hashint8extended(b, 79010)) >> 12) & 4503599627370495)::float8 / 4503599627370496.0
$$;

-- A fixed id: kind and number. Kinds: 2 terms, 5 bank options, 7 draft sections, 8 draft
-- members, 9 versions, 10 frozen sections, 11 frozen questions, 12 frozen options,
-- 15 attempt sessions, 16 series, 20 message client ids, 23 words, 25 reviews, 27 units,
-- 28 lessons.
CREATE FUNCTION pg_temp.fid(kind int, n bigint) RETURNS uuid
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT ('01960000-0000-7' || lpad(to_hex(kind), 3, '0') || '-8000-' || lpad(to_hex(n), 12, '0'))::uuid
$$;

-- A time-ordered id: the row's moment as UUIDv7's 48-bit prefix, then kind and number.
-- Kinds: 1 users, 3 classes, 4 questions, 6 tests, 13 assignments, 14 attempts, 17 class
-- sessions, 18 conversations, 19 messages, 21 notifications, 22 word lists, 24 flashcard
-- assignments, 26 courses, 29 media.
CREATE FUNCTION pg_temp.tid(at timestamptz, kind int, n bigint) RETURNS uuid
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT (substr(h, 1, 8) || '-' || substr(h, 9, 4) || '-7' || lpad(to_hex(kind), 3, '0') || '-8000-'
          || lpad(to_hex(n), 12, '0'))::uuid
    FROM (SELECT lpad(to_hex(floor(extract(epoch FROM at) * 1000)::bigint), 12, '0') AS h) x
$$;

-- A day at a time of day in the centre's zone.
CREATE FUNCTION pg_temp.vn(d date, t time) RETURNS timestamptz
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT (d + t) AT TIME ZONE 'Asia/Ho_Chi_Minh' $$;

CREATE FUNCTION pg_temp.iso(at timestamptz) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT to_char(at AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"')
$$;

CREATE FUNCTION pg_temp.ms(i interval) RETURNS bigint
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$ SELECT floor(extract(epoch FROM i) * 1000)::bigint $$;

-- quizzivy-dev, the dev seeds' hash (01-dev.sql).
CREATE FUNCTION pg_temp.pw() RETURNS text
LANGUAGE sql IMMUTABLE AS $$
  SELECT '$argon2id$v=19$m=65536,t=3,p=2$NsEIYu5N8g+iv1W9zV2hfQ$HgTGHdo9uosWEPKpMFDPDSUvBOTCc0oVcPvq7FeVIR4'::text
$$;

CREATE TEMP TABLE k ON COMMIT DROP AS
SELECT now() AS now_at,
       (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS today,
       date_trunc('week', (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)::date AS monday;

-- ------------------------------------------------------------------------------- terms
-- Term n starts 119 days after term n - 1: sixteen weeks and a week's break. Term 9 began on
-- the Monday fourteen weeks before this week's and ends two weeks after it.
CREATE TEMP TABLE term ON COMMIT DROP AS
SELECT n, k.monday - 98 - (9 - n) * 119 AS starts_on, k.monday - 98 - (9 - n) * 119 + 111 AS ends_on
  FROM k CROSS JOIN generate_series(1, 9) AS n;

CREATE TEMP TABLE t0 ON COMMIT DROP AS SELECT starts_on AS d FROM term WHERE n = 1;

-- ------------------------------------------------------------------------------- staff
-- n 0 is the Admin, 1 to 7 the Teachers.
CREATE TEMP TABLE staff ON COMMIT DROP AS
SELECT v.n, pg_temp.tid(pg_temp.vn(t0.d - 60 + v.n * 3, '09:00'), 1, v.n) AS id, v.email, v.full_name,
       CASE WHEN v.n = 0 THEN 'admin' ELSE 'teacher' END AS role,
       pg_temp.vn(t0.d - 60 + v.n * 3, '09:00') AS created_at
  FROM t0 CROSS JOIN (VALUES
    (0, 'admin@volume.quizzivy.test',    'Nguyễn Thu Hằng'),
    (1, 'thu.tran@volume.quizzivy.test', 'Trần Minh Thư'),
    (2, 'khoa.le@volume.quizzivy.test',  'Lê Đăng Khoa'),
    (3, 'ha.pham@volume.quizzivy.test',  'Phạm Ngọc Hà'),
    (4, 'son.vo@volume.quizzivy.test',   'Võ Thanh Sơn'),
    (5, 'mai.dang@volume.quizzivy.test', 'Đặng Tuyết Mai'),
    (6, 'tuan.bui@volume.quizzivy.test', 'Bùi Anh Tuấn'),
    (7, 'linh.ho@volume.quizzivy.test',  'Hồ Diệu Linh')
  ) AS v(n, email, full_name);

-- ----------------------------------------------------------------------------- classes
-- Six cohorts of four, each over a fixed span of terms; a class's teacher is (c - 1) % 7 + 1.
-- Five weekly patterns: two weekdays, a start and a length.
CREATE TEMP TABLE cls ON COMMIT DROP AS
SELECT c, g.s_term, g.e_term, (c - 1) % 7 + 1 AS teacher_n,
       (ARRAY['IELTS Foundation', 'IELTS 6.5', 'TOEIC 600', 'Kids Starters', 'Kids Movers',
              'Communication', 'Business English', 'Grammar Booster'])[(c - 1) % 8 + 1]
         || ' ' || chr(65 + (c - 1) / 8) AS name,
       'Room ' || ((c - 1) % 6 + 1) AS room,
       (c - 1) % 5 AS pattern,
       ts.starts_on AS first_day, te.ends_on AS last_day,
       pg_temp.vn(ts.starts_on - 14, '10:00') AS created_at,
       CASE WHEN g.e_term < 9 THEN pg_temp.vn(te.ends_on + 7, '10:00') END AS archived_at
  FROM generate_series(1, 24) AS c
  JOIN (VALUES (0, 1, 3), (1, 1, 6), (2, 2, 5), (3, 4, 9), (4, 6, 9), (5, 7, 9)) AS g(cohort, s_term, e_term)
    ON g.cohort = (c - 1) / 4
  JOIN term ts ON ts.n = g.s_term
  JOIN term te ON te.n = g.e_term;

CREATE TEMP TABLE pattern ON COMMIT DROP AS
SELECT * FROM (VALUES
  (0, 1, 1, '18:00'::time, 90, 'Mon · Wed 18:00'), (0, 2, 3, '18:00', 90, 'Mon · Wed 18:00'),
  (1, 1, 2, '17:30', 90, 'Tue · Thu 17:30'),      (1, 2, 4, '17:30', 90, 'Tue · Thu 17:30'),
  (2, 1, 6, '09:00', 120, 'Sat · Sun 09:00'),     (2, 2, 7, '09:00', 120, 'Sat · Sun 09:00'),
  (3, 1, 3, '19:00', 90, 'Wed · Fri 19:00'),      (3, 2, 5, '19:00', 90, 'Wed · Fri 19:00'),
  (4, 1, 6, '14:00', 90, 'Sat · Sun 14:00'),      (4, 2, 7, '14:00', 90, 'Sat · Sun 14:00')
) AS p(pattern, w, weekday, start_time, minutes, label);

-- ---------------------------------------------------------------------------- students
-- Student s's first class is (s - 1) % 24 + 1. Two in three of those whose class has ended move
-- on to the cohort twelve classes later; a third of those in a current class also take a
-- second current class (both choices by a hash of the student). Half of those who did not move
-- on were disabled a month after their class ended. Students 393 to 400 joined a current class
-- in the last ten days and have never signed in. A late joiner (one in five) arrives in the
-- first half of the class's span. A student is diligent, able, sly and truant in their own
-- measure, which their hand-ins, marks, flags and registers follow.
CREATE TEMP TABLE st ON COMMIT DROP AS
WITH base AS (
  SELECT s,
         CASE WHEN s >= 393 THEN 13 + s % 12 ELSE (s - 1) % 24 + 1 END AS p,
         s >= 393 AS fresh,
         0.72 + 0.27 * pg_temp.r(s, 1) AS diligence,
         0.40 + 0.55 * pg_temp.r(s, 2) AS ability,
         0.2 + pg_temp.r(s, 3) AS slyness,
         0.02 + 0.12 * pg_temp.r(s, 4) AS truancy
    FROM generate_series(1, 400) AS s
), second AS (
  SELECT b.*,
         CASE WHEN b.fresh THEN NULL
              WHEN b.p <= 12 AND pg_temp.r(b.s, 10) < 0.67 THEN b.p + 12
              WHEN b.p > 12 AND pg_temp.r(b.s, 10) < 0.33 THEN 13 + (b.p - 13 + 5) % 12 END AS q
    FROM base b
)
SELECT x.*,
       CASE WHEN x.fresh THEN pg_temp.vn(k.today - (x.s - 390), '10:00')
            WHEN pg_temp.r(x.s, 5) < 0.2
              THEN pg_temp.vn(cp.first_day + floor(pg_temp.r(x.s, 6) * 0.5 * (cp.last_day - cp.first_day))::int, '10:00')
            ELSE pg_temp.vn(cp.first_day - floor(pg_temp.r(x.s, 6) * 10)::int, '10:00') END AS joined_p,
       CASE WHEN x.q IS NULL THEN NULL
            WHEN x.p <= 12
              THEN pg_temp.vn((SELECT t.starts_on FROM term t WHERE t.n = greatest(cq.s_term, cp.e_term + 1))
                              - floor(pg_temp.r(x.s, 7) * 7)::int, '10:00')
            ELSE pg_temp.vn(greatest(cp.first_day, cq.first_day) + floor(pg_temp.r(x.s, 7) * 40)::int, '11:00') END AS joined_q,
       CASE WHEN x.p <= 12 AND x.q IS NULL AND pg_temp.r(x.s, 11) < 0.5 THEN pg_temp.vn(cp.last_day + 30, '09:00') END AS disabled_at
  FROM second x
  JOIN cls cp ON cp.c = x.p
  LEFT JOIN cls cq ON cq.c = x.q
  CROSS JOIN k;

ALTER TABLE st ADD COLUMN created_at timestamptz, ADD COLUMN id uuid, ADD COLUMN full_name text, ADD COLUMN email text,
                ADD COLUMN created_by_n int;
UPDATE st SET created_at = least(joined_p, coalesce(joined_q, joined_p)) - (1 + s % 5) * interval '1 day',
              created_by_n = CASE WHEN s % 10 < 7 THEN 0 ELSE (p - 1) % 7 + 1 END;
UPDATE st SET id = pg_temp.tid(created_at, 1, 1000 + s),
              full_name = (ARRAY['Nguyễn', 'Trần', 'Lê', 'Phạm', 'Hoàng', 'Huỳnh', 'Phan', 'Vũ', 'Võ', 'Đặng',
                                 'Bùi', 'Đỗ', 'Hồ', 'Ngô', 'Dương', 'Lý'])[s % 16 + 1]
                          || ' ' || (ARRAY['Văn', 'Thị', 'Minh', 'Ngọc', 'Thanh', 'Quốc', 'Gia', 'Hoàng', 'Thu',
                                           'Đức', 'Khánh', 'Phương'])[(s * 7) % 12 + 1]
                          || ' ' || (ARRAY['An', 'Bình', 'Châu', 'Dũng', 'Giang', 'Hà', 'Hải', 'Hạnh', 'Hiếu', 'Hoa',
                                           'Huy', 'Khang', 'Khoa', 'Lan', 'Linh', 'Long', 'Mai', 'Minh', 'My', 'Nam',
                                           'Ngân', 'Nhi', 'Phúc', 'Quân', 'Quỳnh', 'Sơn', 'Tâm', 'Thảo', 'Trang', 'Tú',
                                           'Tùng', 'Uyên', 'Vy', 'Yến'])[(s * 11) % 34 + 1];
UPDATE st SET email = 'hv' || lpad(s::text, 3, '0') || '.'
                      || replace(app.immutable_unaccent(lower(split_part(full_name, ' ', 3))), ' ', '')
                      || '@volume.quizzivy.test';

INSERT INTO app.users (id, email, full_name, role_id, password_hash, must_change_password, created_at, updated_at, locale, time_zone)
SELECT s.id, s.email, s.full_name, (SELECT id FROM app.roles WHERE builtin_key = s.role), pg_temp.pw(), false,
       s.created_at, s.created_at, 'vi', 'Asia/Ho_Chi_Minh'
  FROM staff s;

UPDATE app.users u SET created_by = (SELECT id FROM staff WHERE n = 0) WHERE u.id IN (SELECT id FROM staff WHERE n > 0);

INSERT INTO app.users (id, email, full_name, role_id, password_hash, must_change_password, created_at, updated_at,
                       created_by, disabled_at, locale, time_zone)
SELECT s.id, s.email, s.full_name, (SELECT id FROM app.roles WHERE builtin_key = 'student'), pg_temp.pw(), s.fresh,
       s.created_at, coalesce(s.disabled_at, s.created_at), f.id, s.disabled_at,
       CASE WHEN s.s % 9 = 0 THEN 'en' ELSE 'vi' END, 'Asia/Ho_Chi_Minh'
  FROM st s JOIN staff f ON f.n = s.created_by_n;

INSERT INTO app.terms (id, name, starts_on, ends_on, created_by, created_at, updated_at)
SELECT pg_temp.fid(2, t.n), 'Year ' || ((t.n - 1) / 3 + 1) || ' · Term ' || ((t.n - 1) % 3 + 1),
       t.starts_on, t.ends_on, (SELECT id FROM staff WHERE n = 0),
       pg_temp.vn(t.starts_on - 30, '09:00'), pg_temp.vn(t.starts_on - 30, '09:00')
  FROM term t;

ALTER TABLE cls ADD COLUMN id uuid, ADD COLUMN teacher_id uuid;
UPDATE cls c SET id = pg_temp.tid(c.created_at, 3, c.c), teacher_id = (SELECT id FROM staff s WHERE s.n = c.teacher_n);

INSERT INTO app.classes (id, name, description, self_join_enabled, created_at, updated_at, archived_at, teacher_id,
                         schedule_label, room)
SELECT c.id, c.name, 'Khóa ' || c.name || ', ' || (c.e_term - c.s_term + 1) || ' học kỳ.', false, c.created_at,
       coalesce(c.archived_at, c.created_at), c.archived_at, c.teacher_id,
       (SELECT p.label FROM pattern p WHERE p.pattern = c.pattern AND p.w = 1), c.room
  FROM cls c;

-- Memberships: the first class, then the second.
CREATE TEMP TABLE mem ON COMMIT DROP AS
SELECT c.id AS class_id, c.c, s.s, s.id AS student_id, s.joined_p AS joined_at, c.teacher_id,
       CASE WHEN pg_temp.r(s.s, 8) < 0.5 THEN c.teacher_id ELSE (SELECT id FROM staff WHERE n = 0) END AS added_by
  FROM st s JOIN cls c ON c.c = s.p
UNION ALL
SELECT c.id, c.c, s.s, s.id, s.joined_q, c.teacher_id,
       CASE WHEN pg_temp.r(s.s, 9) < 0.5 THEN c.teacher_id ELSE (SELECT id FROM staff WHERE n = 0) END
  FROM st s JOIN cls c ON c.c = s.q;

INSERT INTO app.class_members (class_id, user_id, joined_via, joined_at, added_by)
SELECT class_id, student_id, 'admin', joined_at, added_by FROM mem;

-- The tie the binary writes with the enrolment (shared/ties).
INSERT INTO app.messaging_ties (staff_id, student_id, since)
SELECT teacher_id, student_id, min(joined_at) FROM mem GROUP BY teacher_id, student_id;

-- ------------------------------------------------------------------------ question bank
-- Question q belongs to teacher (q - 1) % 7 + 1. Half the bank was written in the six weeks
-- before the first tests, the rest over the years since. Types: 70 % single choice, 10 % true
-- or false, 15 % short answer, 5 % essay.
CREATE TEMP TABLE bank ON COMMIT DROP AS
WITH b AS (
  SELECT q, (q - 1) % 7 + 1 AS owner_n,
         CASE WHEN q % 20 < 14 THEN 'single_choice' WHEN q % 20 < 16 THEN 'true_false'
              WHEN q % 20 < 19 THEN 'short_answer' ELSE 'essay' END AS type,
         pg_temp.r(q, 11) AS r1, pg_temp.r(q, 12) AS r2, pg_temp.r(q, 13) AS r3
    FROM generate_series(1, 600) AS q
)
SELECT b.q, b.owner_n, b.type,
       CASE WHEN b.r1 < 0.1 THEN 'a1' WHEN b.r1 < 0.35 THEN 'a2' WHEN b.r1 < 0.7 THEN 'b1'
            WHEN b.r1 < 0.92 THEN 'b2' ELSE 'c1' END AS level,
       CASE b.type
         WHEN 'single_choice' THEN (ARRAY['grammar', 'vocabulary', 'reading', 'listening'])[1 + floor(b.r2 * 4)::int]
         WHEN 'true_false' THEN (ARRAY['reading', 'listening'])[1 + floor(b.r2 * 2)::int]
         WHEN 'short_answer' THEN (ARRAY['writing', 'writing', 'writing', 'grammar', 'vocabulary'])[1 + floor(b.r2 * 5)::int]
         ELSE 'writing' END AS skill,
       CASE b.type WHEN 'short_answer' THEN 3 WHEN 'essay' THEN 8 ELSE 1 END::numeric AS points,
       floor(b.r3 * 4)::int AS key_ordinal,
       CASE WHEN b.q % 2 = 0 THEN pg_temp.vn(t0.d - 90 + floor(b.r2 * 45)::int, '20:00')
            ELSE pg_temp.vn(t0.d + floor(b.r3 * ((SELECT today FROM k) - t0.d - 30))::int, '20:30') END AS created_at
  FROM b CROSS JOIN t0;

ALTER TABLE bank ADD COLUMN id uuid, ADD COLUMN prompt text, ADD COLUMN opts text[], ADD COLUMN sample text;
UPDATE bank SET id = pg_temp.tid(created_at, 4, q);
UPDATE bank b SET
  prompt = CASE b.skill
    WHEN 'grammar' THEN format('%s ___ %s %s. (%s)',
      (ARRAY['She', 'My brother', 'The students', 'Our teacher', 'They', 'I', 'The manager', 'Nobody'])[b.q % 8 + 1],
      (ARRAY['to the market', 'the report', 'English', 'a new flat', 'the bus', 'dinner', 'the meeting', 'football'])[(b.q / 8) % 8 + 1],
      (ARRAY['since 2019', 'last weekend', 'every morning', 'by the time we arrived', 'next Monday', 'for three years', 'when it started to rain', 'at the moment'])[(b.q / 64) % 8 + 1],
      'G' || b.q)
    WHEN 'vocabulary' THEN format('Choose the word closest in meaning to "%s" in: %s (V%s)',
      (ARRAY['reluctant', 'demolish', 'commuter', 'efficient', 'generous', 'reliable', 'crowded', 'ancient', 'rapid', 'fragile'])[b.q % 10 + 1],
      (ARRAY['The council plans a change.', 'He spoke to the class.', 'We met at the station.', 'It was a long day.', 'They bought a house.'])[(b.q / 10) % 5 + 1],
      b.q)
    WHEN 'reading' THEN format('Read the passage about %s. According to the writer, %s (R%s)',
      (ARRAY['a floating market', 'a new metro line', 'coffee farming', 'a school garden', 'the Mekong delta', 'street food', 'a mountain village', 'recycling'])[b.q % 8 + 1],
      (ARRAY['what changed first?', 'why did people move?', 'what is the main problem?', 'who benefits most?', 'what happens next?'])[(b.q / 8) % 5 + 1],
      b.q)
    WHEN 'listening' THEN format('Listen to the %s. %s (L%s)',
      (ARRAY['tour guide', 'phone call to a language school', 'radio interview', 'lecture on climate', 'conversation at a hotel', 'announcement at the airport'])[b.q % 6 + 1],
      (ARRAY['Where does it begin?', 'How long does it last?', 'What should visitors bring?', 'When does the course start?', 'How will the caller pay?'])[(b.q / 6) % 5 + 1],
      b.q)
    ELSE CASE b.type
      WHEN 'essay' THEN format('Some people think %s. Discuss both views and give your own opinion. Write at least 250 words. (W%s)',
        (ARRAY['students should study online', 'cities should ban private cars', 'tourism harms local culture', 'children should learn two languages early', 'work from home is better for everyone'])[b.q % 5 + 1], b.q)
      ELSE format('Write two or three sentences about %s. (S%s)',
        (ARRAY['your neighbourhood', 'your journey to class', 'a festival in your hometown', 'your favourite teacher', 'a recent trip', 'your weekend'])[b.q % 6 + 1], b.q)
    END
  END,
  opts = CASE b.type
    WHEN 'true_false' THEN ARRAY['True', 'False']
    WHEN 'single_choice' THEN CASE b.skill
      WHEN 'grammar' THEN ARRAY['has gone', 'went', 'goes', 'was going']
      WHEN 'vocabulary' THEN ARRAY['unwilling', 'eager', 'careless', 'curious']
      WHEN 'reading' THEN ARRAY['The prices', 'The weather', 'The roads', 'The schools']
      ELSE ARRAY['At the main square', 'At the museum', 'At the bus station', 'At the river'] END
  END,
  sample = CASE WHEN b.type IN ('short_answer', 'essay')
    THEN 'A model answer: clear sentences, the target tense and two linking words.' END;

INSERT INTO app.questions (id, type, prompt, points, sample_answer, tags, created_by, owner_id, created_at, updated_at,
                           level, skill)
SELECT b.id, b.type::app.question_type, b.prompt, b.points, b.sample,
       ARRAY[b.skill, b.level, 'unit-' || (b.q % 12 + 1)], s.id, s.id, b.created_at, b.created_at, b.level, b.skill
  FROM bank b JOIN staff s ON s.n = b.owner_n;

-- The key: true / false's first option is True, so its key ordinal is 0 or 1.
UPDATE bank SET key_ordinal = key_ordinal % 2 WHERE type = 'true_false';

INSERT INTO app.question_options (id, question_id, ordinal, text, is_correct)
SELECT pg_temp.fid(5, b.q * 8 + o.i - 1), b.id, o.i - 1, o.text, o.i - 1 = b.key_ordinal
  FROM bank b CROSS JOIN LATERAL unnest(b.opts) WITH ORDINALITY AS o(text, i)
 WHERE b.opts IS NOT NULL;

-- -------------------------------------------------------------------------------- tests
-- Test j belongs to teacher (j - 1) % 7 + 1, who writes one every 25 days from six weeks
-- before the first term, so by the second term each has eight or nine. Version 1 is published
-- three days after; version 2 four to ten months later, and never after a week ago.
CREATE TEMP TABLE test ON COMMIT DROP AS
SELECT j, (j - 1) % 7 + 1 AS owner_n, (j - 1) / 7 AS nth,
       pg_temp.vn(t0.d - 42 + ((j - 1) / 7) * 25 + (j % 7) * 2, '20:00') AS created_at
  FROM generate_series(1, 60) AS j CROSS JOIN t0;

ALTER TABLE test ADD COLUMN v1_at timestamptz, ADD COLUMN v2_at timestamptz, ADD COLUMN id uuid, ADD COLUMN title text,
                 ADD COLUMN n_auto int, ADD COLUMN n_manual int;
UPDATE test SET v1_at = created_at + interval '3 days';
UPDATE test SET v2_at = least(v1_at + (120 + floor(pg_temp.r(j, 21) * 180)::int) * interval '1 day',
                              (SELECT now_at FROM k) - interval '7 days'),
                id = pg_temp.tid(created_at, 6, j),
                title = format((ARRAY['Unit %s Grammar Check', 'Reading Practice %s', 'Listening Quiz %s',
                                      'Mid-term Mock %s', 'Writing Task Practice %s', 'Vocabulary Quiz %s'])[j % 6 + 1],
                               (j - 1) / 6 + 1)
                        || CASE j % 6 WHEN 5 THEN ': ' || (ARRAY['Travel', 'Food', 'Work', 'Health', 'Housing',
                                                                'Nature', 'Sport', 'Media', 'School', 'Money'])[(j - 1) / 6 + 1]
                                      ELSE '' END,
                n_auto = 9 + floor(pg_temp.r(j, 22) * 6)::int,
                n_manual = CASE WHEN pg_temp.r(j, 23) < 0.15 THEN 0 ELSE 1 + floor(pg_temp.r(j, 24) * 2)::int END;

-- Version 1: the owner's questions written before the test, auto-marked ones first.
CREATE TEMP TABLE pick ON COMMIT DROP AS
SELECT t.j, x.q, x.manual, x.rk
  FROM test t
  CROSS JOIN LATERAL (
    SELECT b.q, b.type IN ('short_answer', 'essay') AS manual,
           row_number() OVER (PARTITION BY b.type IN ('short_answer', 'essay') ORDER BY pg_temp.r(t.j * 1000 + b.q, 25)) AS rk
      FROM bank b
     WHERE b.owner_n = t.owner_n AND b.created_at < t.created_at
  ) x
 WHERE (NOT x.manual AND x.rk <= t.n_auto) OR (x.manual AND x.rk <= t.n_manual);

-- vq: the frozen questions of both versions. Version v of test j is vid (j - 1) * 2 + v.
-- Version 2 drops version 1's last auto-marked question for one the owner wrote since, when
-- there is one.
CREATE TEMP TABLE vq ON COMMIT DROP AS
WITH v1 AS (
  SELECT p.j, (p.j - 1) * 2 + 1 AS vid, p.q, p.manual,
         row_number() OVER (PARTITION BY p.j ORDER BY p.manual, p.rk) AS pos
    FROM pick p
), swap AS (
  SELECT t.j,
         (SELECT b.q FROM bank b
           WHERE b.owner_n = t.owner_n AND b.type IN ('single_choice', 'true_false')
             AND b.created_at < t.v2_at AND b.q NOT IN (SELECT q FROM pick WHERE pick.j = t.j)
           ORDER BY pg_temp.r(t.j * 1000 + b.q, 26) LIMIT 1) AS new_q,
         (SELECT max(v1.pos) FROM v1 WHERE v1.j = t.j AND NOT v1.manual) AS old_pos
    FROM test t
)
SELECT v1.j, v1.vid, v1.q, v1.manual, v1.pos FROM v1
UNION ALL
SELECT v1.j, v1.vid + 1, CASE WHEN v1.pos = s.old_pos AND s.new_q IS NOT NULL THEN s.new_q ELSE v1.q END,
       v1.manual, v1.pos
  FROM v1 JOIN swap s ON s.j = v1.j;

ALTER TABLE vq ADD COLUMN sec int, ADD COLUMN ord int, ADD COLUMN type text, ADD COLUMN points numeric,
               ADD COLUMN level text, ADD COLUMN skill text, ADD COLUMN key_ordinal int, ADD COLUMN n_opts int;
UPDATE vq SET sec = CASE WHEN manual THEN 1 ELSE 0 END;
UPDATE vq v SET type = b.type, points = b.points, level = b.level, skill = b.skill, key_ordinal = b.key_ordinal,
                n_opts = coalesce(array_length(b.opts, 1), 0)
  FROM bank b WHERE b.q = v.q;
UPDATE vq v SET ord = x.ord
  FROM (SELECT vid, pos, (row_number() OVER (PARTITION BY vid, sec ORDER BY pos) - 1)::int AS ord FROM vq) x
 WHERE x.vid = v.vid AND x.pos = v.pos;

CREATE TEMP TABLE ver ON COMMIT DROP AS
SELECT t.j, (t.j - 1) * 2 + v AS vid, v, pg_temp.fid(9, (t.j - 1) * 2 + v) AS id,
       CASE v WHEN 1 THEN t.v1_at ELSE t.v2_at END AS published_at,
       (SELECT sum(points) FROM vq WHERE vq.vid = (t.j - 1) * 2 + v) AS total_points,
       (SELECT bool_or(manual) FROM vq WHERE vq.vid = (t.j - 1) * 2 + v) AS has_manual,
       (SELECT count(*) FROM vq WHERE vq.vid = (t.j - 1) * 2 + v)::int AS n_questions
  FROM test t CROSS JOIN generate_series(1, 2) AS v;

INSERT INTO app.tests (id, title, description, status, current_version, last_published_version, created_by, owner_id,
                       created_at, updated_at, updated_by)
SELECT t.id, t.title, 'Đề của trung tâm, dùng cho các lớp của giáo viên.', 'published', 2, 2, s.id, s.id,
       t.created_at, t.v2_at, s.id
  FROM test t JOIN staff s ON s.n = t.owner_n;

-- The draft as version 2 left it.
INSERT INTO app.test_sections (id, test_id, ordinal, title, instructions)
SELECT DISTINCT pg_temp.fid(7, vq.j * 4 + vq.sec), t.id, vq.sec,
       CASE vq.sec WHEN 0 THEN 'Part 1 · Choose the answer' ELSE 'Part 2 · Write' END,
       CASE vq.sec WHEN 0 THEN 'Choose the best answer.' ELSE 'Write full sentences. Your teacher marks this part.' END
  FROM vq JOIN test t ON t.j = vq.j WHERE vq.vid % 2 = 0;

INSERT INTO app.test_section_questions (id, test_section_id, ordinal, question_id)
SELECT pg_temp.fid(8, vq.j * 32 + vq.pos), pg_temp.fid(7, vq.j * 4 + vq.sec), vq.ord, b.id
  FROM vq JOIN bank b ON b.q = vq.q WHERE vq.vid % 2 = 0;

INSERT INTO app.test_versions (id, test_id, version, total_points, published_at, published_by, delivery_version, change_note)
SELECT v.id, t.id, v.v, v.total_points, v.published_at, s.id, 'group_v1',
       CASE v.v WHEN 1 THEN 'Bản đầu tiên.' ELSE 'Thay một câu trắc nghiệm, sửa lời dẫn câu 1.' END
  FROM ver v JOIN test t ON t.j = v.j JOIN staff s ON s.n = t.owner_n;

INSERT INTO app.test_version_sections (id, test_version_id, ordinal, title, instructions)
SELECT DISTINCT pg_temp.fid(10, vq.vid * 4 + vq.sec), pg_temp.fid(9, vq.vid), vq.sec,
       CASE vq.sec WHEN 0 THEN 'Part 1 · Choose the answer' ELSE 'Part 2 · Write' END,
       CASE vq.sec WHEN 0 THEN 'Choose the best answer.' ELSE 'Write full sentences. Your teacher marks this part.' END
  FROM vq;

INSERT INTO app.test_version_questions (id, test_version_section_id, ordinal, source_question_id, type, prompt, points,
                                        sample_answer, level, skill)
SELECT pg_temp.fid(11, vq.vid * 32 + vq.pos), pg_temp.fid(10, vq.vid * 4 + vq.sec), vq.ord, b.id,
       b.type::app.question_type,
       -- Version 1 froze the first prompt with the slip version 2 corrected.
       CASE WHEN vq.pos = 1 AND vq.vid % 2 = 1 THEN regexp_replace(b.prompt, ' ', '  ') ELSE b.prompt END,
       b.points, b.sample, b.level, b.skill
  FROM vq JOIN bank b ON b.q = vq.q;

INSERT INTO app.test_version_options (id, test_version_question_id, ordinal, text, is_correct)
SELECT pg_temp.fid(12, (vq.vid * 32 + vq.pos) * 8 + o.i - 1), pg_temp.fid(11, vq.vid * 32 + vq.pos), o.i - 1, o.text,
       o.i - 1 = b.key_ordinal
  FROM vq JOIN bank b ON b.q = vq.q CROSS JOIN LATERAL unnest(b.opts) WITH ORDINALITY AS o(text, i)
 WHERE b.opts IS NOT NULL;

-- ------------------------------------------------------------------------- assignments
-- The class-terms in order, and assignment i in class-term (i - 1) * 104 / 900: eight or nine
-- a class a term, seven in ten of them tests (i * 7 % 10 below 7, so they interleave with the
-- homework), opening from the term's sixth day to its 97th. In the current term each class's
-- second-to-last opened in the last few days, and its last opens in the next few, a third of
-- those still a draft. A test closes two to four days after it opens, homework six; nothing
-- closes after the term's last day.
CREATE TEMP TABLE ct ON COMMIT DROP AS
SELECT (row_number() OVER (ORDER BY t.n, c.c) - 1)::int AS ix, c.c, c.id AS class_id, c.teacher_n, c.teacher_id,
       t.n AS term_n, t.starts_on, t.ends_on
  FROM cls c JOIN term t ON t.n BETWEEN c.s_term AND c.e_term;

CREATE TEMP TABLE asg ON COMMIT DROP AS
WITH placed AS (
  SELECT i, ((i - 1) * (SELECT count(*) FROM ct) / 900)::int AS ix FROM generate_series(1, 900) AS i
), counted AS (
  SELECT p.i, p.ix, (p.i - min(p.i) OVER (PARTITION BY p.ix))::int AS jx, (count(*) OVER (PARTITION BY p.ix))::int AS m
    FROM placed p
), timed AS (
  SELECT x.i, x.jx, x.m, ct.*, (x.i * 7) % 10 < 7 AS is_test,
         CASE WHEN ct.term_n = 9 AND x.jx = x.m - 1
              THEN (SELECT today FROM k) - ct.starts_on + 2 + ct.c % 5
              WHEN ct.term_n = 9 AND x.jx = x.m - 2
              THEN (SELECT today FROM k) - ct.starts_on - 1 - ct.c % 3
              ELSE 5 + (x.jx * 92) / x.m END AS open_day
    FROM counted x JOIN ct ON ct.ix = x.ix
)
SELECT t.*,
       pg_temp.vn(t.starts_on + t.open_day, CASE WHEN t.i % 2 = 0 THEN '08:00'::time ELSE '19:00'::time END) AS opens_at,
       pg_temp.vn(t.starts_on + least(111, t.open_day + CASE WHEN t.is_test THEN 2 + t.i % 3 ELSE 6 END), '21:00') AS closes_at
  FROM timed t;

ALTER TABLE asg ADD COLUMN j int, ADD COLUMN vid int, ADD COLUMN id uuid, ADD COLUMN mode text, ADD COLUMN max_attempts int,
                ADD COLUMN duration int, ADD COLUMN weight int, ADD COLUMN after_close boolean,
                ADD COLUMN published_at timestamptz, ADD COLUMN created_at timestamptz, ADD COLUMN sibling int;

-- The test: the teacher's tests whose first version was out a day before it opens, taken in
-- turn through the class's term, so a class sees a test once a term while the teacher has
-- enough; the version the newest such.
UPDATE asg a SET j = x.j
  FROM (SELECT a2.i, t.j
          FROM asg a2
          CROSS JOIN LATERAL (
            SELECT t.j, row_number() OVER (ORDER BY t.j) - 1 AS rn, count(*) OVER () AS cnt
              FROM test t WHERE t.owner_n = a2.teacher_n AND t.v1_at < a2.opens_at - interval '1 day'
          ) t
         WHERE t.rn = (a2.jx + a2.c + a2.term_n) % t.cnt) x
 WHERE x.i = a.i;
UPDATE asg a SET vid = (a.j - 1) * 2 + CASE WHEN t.v2_at < a.opens_at - interval '1 day' THEN 2 ELSE 1 END
  FROM test t WHERE t.j = a.j;

UPDATE asg SET
  mode = CASE WHEN NOT is_test AND pg_temp.r(i, 32) < 0.5 THEN 'flexible' ELSE 'strict' END,
  duration = CASE WHEN is_test THEN (ARRAY[30, 45, 60])[1 + floor(pg_temp.r(i, 33) * 3)::int]
                  ELSE (ARRAY[20, 30])[1 + floor(pg_temp.r(i, 33) * 2)::int] END,
  weight = CASE WHEN is_test THEN CASE WHEN pg_temp.r(i, 34) < 0.03 THEN 0
                                       ELSE (ARRAY[10, 15, 20, 25])[1 + floor(pg_temp.r(i, 35) * 4)::int] END
                ELSE (ARRAY[5, 10, 15, 20])[1 + floor(pg_temp.r(i, 35) * 4)::int] END,
  after_close = is_test AND pg_temp.r(i, 36) < 0.3,
  sibling = CASE WHEN pg_temp.r(i, 37) < 0.1 THEN
              (SELECT c2.c FROM ct c2 WHERE c2.term_n = asg.term_n AND c2.teacher_n = asg.teacher_n AND c2.c <> asg.c
                ORDER BY pg_temp.r(asg.i * 100 + c2.c, 38) LIMIT 1) END;
UPDATE asg SET max_attempts = CASE WHEN mode = 'flexible' THEN 3 WHEN NOT is_test THEN 2
                                   WHEN pg_temp.r(i, 39) < 0.4 THEN 2 ELSE 1 END;
UPDATE asg SET
  published_at = CASE WHEN opens_at > (SELECT now_at FROM k) AND pg_temp.r(i, 40) < 0.33 THEN NULL
                      ELSE least(opens_at - interval '2 days', (SELECT now_at FROM k) - interval '1 hour') END;
UPDATE asg SET created_at = coalesce(published_at, least(opens_at - interval '2 days', (SELECT now_at FROM k) - interval '2 hours'))
                            - interval '3 hours';
UPDATE asg SET id = pg_temp.tid(created_at, 13, i);

INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes, max_attempts, shuffle_questions, shuffle_options,
   review_show_score, review_show_correct_answers, review_show_explanations, review_release, review_show_class_average,
   integrity_require_fullscreen, integrity_block_copy_paste, integrity_max_focus_loss, integrity_on_limit_exceeded,
   created_by, created_at, updated_at, published_at, student_note, mode, gradebook_category, gradebook_weight)
SELECT a.id, t.id, v.id, a.opens_at, a.closes_at, a.duration, a.max_attempts, a.is_test, a.is_test,
       true, NOT a.is_test OR a.after_close, NOT a.is_test, CASE WHEN a.after_close THEN 'after_close' ELSE 'on_submit' END,
       a.i % 4 = 0,
       a.is_test, a.is_test, CASE WHEN a.is_test THEN 2 ELSE 0 END, 'flag',
       a.teacher_id, a.created_at, a.created_at, a.published_at,
       CASE WHEN a.i % 9 = 0 THEN 'Làm bài trong một lần, không mở tài liệu.' END,
       a.mode::app.assignment_mode, CASE WHEN a.is_test THEN 'test' ELSE 'homework' END, a.weight
  FROM asg a JOIN test t ON t.j = a.j JOIN ver v ON v.vid = a.vid;

CREATE TEMP TABLE asg_class ON COMMIT DROP AS
SELECT a.i, a.class_id, a.c FROM asg a
UNION ALL
SELECT a.i, c.id, c.c FROM asg a JOIN cls c ON c.c = a.sibling;

INSERT INTO app.assignment_classes (assignment_id, class_id)
SELECT a.id, x.class_id FROM asg_class x JOIN asg a ON a.i = x.i;

-- Each published assignment that has opened, with every member of its classes who had
-- joined by then: the pairs attempts are drawn from.
CREATE TEMP TABLE pair ON COMMIT DROP AS
SELECT DISTINCT ON (a.i, m.s) a.i, m.s, m.student_id, a.id AS assignment_id, a.opens_at, a.closes_at, a.duration,
       a.max_attempts, a.mode, a.is_test, a.after_close, a.vid, a.teacher_id, a.teacher_n
  FROM asg a
  JOIN asg_class x ON x.i = a.i
  JOIN mem m ON m.class_id = x.class_id AND m.joined_at <= a.opens_at
 WHERE a.published_at IS NOT NULL AND a.opens_at <= (SELECT now_at FROM k)
 ORDER BY a.i, m.s;

CREATE INDEX ON pair (i, s);

-- Extensions: one pair in 150 of the assignments already closed was given three more days.
CREATE TEMP TABLE ext ON COMMIT DROP AS
SELECT p.i, p.s, p.closes_at + interval '3 days' AS closes_at, p.teacher_id,
       p.closes_at - interval '1 day' AS created_at
  FROM pair p
 WHERE p.closes_at < (SELECT now_at FROM k) - interval '3 days' AND pg_temp.r(p.i * 1000 + p.s, 41) < 0.0067;

INSERT INTO app.assignment_student_overrides (assignment_id, student_id, closes_at, reason, created_by, created_at, updated_at)
SELECT a.id, s.id, e.closes_at, 'Ốm, có giấy của phụ huynh; gia hạn ba ngày.', e.teacher_id, e.created_at, e.created_at
  FROM ext e JOIN asg a ON a.i = e.i JOIN st s ON s.s = e.s;

-- ---------------------------------------------------------------------------- attempts
-- A first attempt for nine pairs in ten, the more diligent students more often; second
-- attempts where the assignment allows one and there is time, up to 24,000 in all. A student
-- starts at a point in the window that leans late and spends 35 to 95 % of the time limit; on
-- what is open now, one pair in seventeen is in the middle of it. One who has never signed in
-- takes nothing.
CREATE TEMP TABLE cand ON COMMIT DROP AS
SELECT p.*, coalesce(e.closes_at, p.closes_at) AS close_for,
       s.diligence, s.ability, s.slyness,
       CASE WHEN p.closes_at > (SELECT now_at FROM k) AND pg_temp.r(p.i * 1000 + p.s, 48) < 0.06
            THEN greatest(p.opens_at, (SELECT now_at FROM k) - p.duration * 0.2 * interval '1 minute')
            ELSE p.opens_at + (coalesce(e.closes_at, p.closes_at) - p.opens_at - p.duration * interval '1 minute')
                              * (0.03 + 0.92 * power(pg_temp.r(p.i * 1000 + p.s, 42), 0.6)) END AS start1,
       p.duration * (0.35 + 0.6 * pg_temp.r(p.i * 1000 + p.s, 43)) * interval '1 minute' AS took1,
       p.duration * (0.35 + 0.6 * pg_temp.r(p.i * 1000 + p.s, 44)) * interval '1 minute' AS took2,
       pg_temp.r(p.i * 1000 + p.s, 45) / s.diligence AS hand_rank,
       pg_temp.r(p.i * 1000 + p.s, 46) AS again_rank
  FROM pair p
  JOIN st s ON s.s = p.s AND NOT s.fresh
  LEFT JOIN ext e ON e.i = p.i AND e.s = p.s;

CREATE TEMP TABLE att ON COMMIT DROP AS
WITH first AS (
  SELECT c.*, 1 AS no, c.start1 AS started_at, c.start1 + c.took1 AS ends_at
    FROM cand c
   WHERE c.start1 <= (SELECT now_at FROM k)
   ORDER BY c.hand_rank
   LIMIT (SELECT round(0.9 * count(*)) FROM cand WHERE start1 <= (SELECT now_at FROM k))
), second AS (
  SELECT f.*, f.ends_at + interval '1 hour'
              + (f.close_for - f.ends_at - interval '1 hour' - f.duration * interval '1 minute')
                * (0.1 + 0.8 * pg_temp.r(f.i * 1000 + f.s, 47)) AS start2
    FROM first f
   WHERE f.max_attempts >= 2 AND f.ends_at <= (SELECT now_at FROM k)
     AND f.close_for - f.ends_at > f.duration * interval '1 minute' + interval '2 hours'
)
SELECT i, s, student_id, assignment_id, opens_at, close_for, duration, max_attempts, mode, is_test, after_close, vid,
       teacher_id, teacher_n, ability, slyness, no, started_at, ends_at
  FROM first
UNION ALL
SELECT * FROM (
  SELECT i, s, student_id, assignment_id, opens_at, close_for, duration, max_attempts, mode, is_test, after_close, vid,
         teacher_id, teacher_n, ability, slyness, 2, start2, start2 + took2
    FROM second
   WHERE start2 <= (SELECT now_at FROM k)
   ORDER BY again_rank
   LIMIT greatest(0, 24000 - (SELECT count(*) FROM first))
) x;

CREATE INDEX ON att (i, s);

ALTER TABLE att ADD COLUMN n int, ADD COLUMN id uuid, ADD COLUMN status text, ADD COLUMN flagged boolean DEFAULT false,
                ADD COLUMN submitted_at timestamptz, ADD COLUMN deadline_at timestamptz, ADD COLUMN graded_at timestamptz,
                ADD COLUMN has_manual boolean, ADD COLUMN focus int DEFAULT 0, ADD COLUMN retaken boolean DEFAULT false,
                ADD COLUMN score numeric;
UPDATE att a SET n = x.n FROM (SELECT i, s, no, row_number() OVER (ORDER BY started_at, i, s, no)::int AS n FROM att) x
 WHERE x.i = a.i AND x.s = a.s AND x.no = a.no;
UPDATE att a SET id = pg_temp.tid(a.started_at, 14, a.n),
                 deadline_at = a.started_at + a.duration * interval '1 minute',
                 has_manual = v.has_manual,
                 status = CASE WHEN a.ends_at > (SELECT now_at FROM k) THEN 'in_progress' ELSE 'graded' END,
                 submitted_at = CASE WHEN a.ends_at > (SELECT now_at FROM k) THEN NULL ELSE a.ends_at END
  FROM ver v WHERE v.vid = a.vid;
UPDATE att a SET retaken = true WHERE a.no = 1 AND EXISTS (SELECT 1 FROM att b WHERE b.i = a.i AND b.s = a.s AND b.no = 2);

-- 1 % voided, a retaken first attempt most often; 5 % waiting for a mark, on a paper with a
-- hand-marked question, more of them recent than old, one in seven handed in by the timer;
-- 3 % flagged, on a paper with a leaving rule (a test's two absences, or flexible's first),
-- the slyer students more often.
CREATE TEMP TABLE total ON COMMIT DROP AS SELECT count(*)::int AS n FROM att;

UPDATE att SET status = 'voided'
 WHERE n IN (SELECT n FROM att WHERE status = 'graded'
              ORDER BY pg_temp.r(n, 51) - CASE WHEN retaken THEN 0.6 ELSE 0 END
              LIMIT (SELECT round(0.01 * n) FROM total));
UPDATE att SET status = CASE WHEN pg_temp.r(n, 53) < 0.15 THEN 'timed_out' ELSE 'submitted' END
 WHERE n IN (SELECT n FROM att WHERE status = 'graded' AND has_manual
              ORDER BY pg_temp.r(n, 52) * (1 + extract(epoch FROM (SELECT now_at FROM k) - ends_at) / 86400 / 45)
              LIMIT (SELECT round(0.05 * n) FROM total));
UPDATE att SET submitted_at = deadline_at WHERE status = 'timed_out';
UPDATE att SET flagged = true
 WHERE n IN (SELECT n FROM att WHERE status <> 'in_progress' AND (is_test OR mode = 'flexible')
              ORDER BY pg_temp.r(n, 54) / slyness
              LIMIT (SELECT round(0.03 * n) FROM total));

-- Graded: an auto-marked paper when it is handed in, a hand-marked one two hours to two days
-- later, never after now.
UPDATE att SET graded_at = CASE WHEN NOT has_manual THEN submitted_at
                                ELSE greatest(submitted_at, least(submitted_at + (2 + 46 * pg_temp.r(n, 55)) * interval '1 hour',
                                                                  (SELECT now_at FROM k) - interval '5 minutes')) END
 WHERE status IN ('graded', 'voided');

-- Counted absences: a test flags above two, so a flagged one has three to five and the rest
-- none to two; flexible flags at the first, so a flagged one has one or two and the rest none;
-- strict homework has no rule, and one in seven of its papers has one.
UPDATE att a SET focus = CASE
    WHEN a.is_test AND a.flagged THEN 3 + floor(pg_temp.r(a.n, 56) * 3)::int
    WHEN a.is_test THEN CASE WHEN pg_temp.r(a.n, 56) < 0.7 THEN 0 WHEN pg_temp.r(a.n, 56) < 0.88 THEN 1 ELSE 2 END
    WHEN a.mode = 'flexible' AND a.flagged THEN 1 + CASE WHEN pg_temp.r(a.n, 56) < 0.3 THEN 1 ELSE 0 END
    WHEN a.mode = 'flexible' THEN 0
    ELSE CASE WHEN pg_temp.r(a.n, 56) < 0.15 THEN 1 ELSE 0 END END;

-- Answers: every frozen question, in order. An auto-marked one is right by the student's
-- ability against its level; one in thirty is left blank (no row). A hand-marked one is always
-- answered and marked in half points, unless the attempt waits for its mark. In progress: the
-- first half is saved, nothing is marked.
CREATE TEMP TABLE ans ON COMMIT DROP AS
SELECT a.n, a.id AS attempt_id, q.vid, q.pos, q.type, q.points, q.manual, q.key_ordinal, q.n_opts,
       pg_temp.fid(11, q.vid * 32 + q.pos) AS question_id,
       pg_temp.r(a.n::bigint * 64 + q.pos, 61) <
         least(0.97, greatest(0.05, a.ability + 0.25 - CASE q.level WHEN 'a1' THEN -0.15 WHEN 'a2' THEN -0.05
                                                              WHEN 'b1' THEN 0.05 WHEN 'b2' THEN 0.15 ELSE 0.25 END)) AS is_right,
       least(1.0, greatest(0.0, a.ability + 0.1 + (pg_temp.r(a.n::bigint * 64 + q.pos, 62) - 0.5) * 0.5
                                - CASE q.level WHEN 'a1' THEN -0.15 WHEN 'a2' THEN -0.05 WHEN 'b1' THEN 0.05
                                               WHEN 'b2' THEN 0.15 ELSE 0.25 END)) AS frac,
       a.status, a.graded_at, a.submitted_at, a.started_at, a.teacher_id
  FROM att a
  JOIN vq q ON q.vid = a.vid
 WHERE CASE WHEN a.status = 'in_progress' THEN q.pos <= (SELECT count(*) FROM vq x WHERE x.vid = a.vid) / 2
            ELSE q.manual OR pg_temp.r(a.n::bigint * 64 + q.pos, 63) >= 0.033 END;

ALTER TABLE ans ADD COLUMN auto_score numeric, ADD COLUMN manual_score numeric;
UPDATE ans SET auto_score = CASE WHEN manual OR status = 'in_progress' THEN NULL WHEN is_right THEN points ELSE 0 END,
               manual_score = CASE WHEN manual AND status IN ('graded', 'voided') THEN round(points * frac * 2) / 2 END;

UPDATE att a SET score = x.earned
  FROM (SELECT n, sum(coalesce(manual_score, auto_score, 0)) AS earned FROM ans GROUP BY n) x
 WHERE x.n = a.n;

INSERT INTO app.attempts
  (id, assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
   started_at, deadline_at, submitted_at, graded_at, score_earned, score_total, focus_loss_count, flagged, void_reason,
   teacher_note, active_ms, active_reported_at)
SELECT a.id, a.assignment_id, v.id, a.student_id, a.no, a.status::app.attempt_status, pg_temp.fid(15, a.n),
       hashint8extended(a.n, 15) & 2147483647, sha256(convert_to(a.id::text, 'UTF8')),
       a.started_at, least(a.deadline_at, a.close_for), a.submitted_at, a.graded_at,
       CASE WHEN a.status <> 'in_progress' THEN a.score END,
       CASE WHEN a.status <> 'in_progress' THEN v.total_points END,
       a.focus, a.flagged,
       CASE WHEN a.status = 'voided' THEN
         (ARRAY['Dùng điện thoại trong giờ kiểm tra; cho làm lại.', 'Làm bài cùng bạn; hủy lượt này.',
                'Mất kết nối giữa chừng; cho làm lại.'])[1 + floor(pg_temp.r(a.n, 57) * 3)::int] END,
       CASE WHEN a.status = 'graded' AND pg_temp.r(a.n, 58) < 0.05 THEN
         (ARRAY['Làm tốt, chú ý phần viết.', 'Xem lại thì hiện tại hoàn thành.', 'Tiến bộ rõ so với bài trước.',
                'Cần đọc kỹ đề hơn.'])[1 + floor(pg_temp.r(a.n, 59) * 4)::int] END,
       pg_temp.ms((coalesce(a.submitted_at, (SELECT now_at FROM k)) - a.started_at) * (0.8 + 0.18 * pg_temp.r(a.n, 60))),
       coalesce(a.submitted_at, (SELECT now_at FROM k))
  FROM att a JOIN ver v ON v.vid = a.vid;

INSERT INTO app.attempt_answers
  (attempt_id, question_id, payload, requires_manual, auto_score, manual_score, grader_comment, graded_by, graded_at, updated_at)
SELECT x.attempt_id, x.question_id,
       CASE x.type
         WHEN 'single_choice' THEN jsonb_build_object('type', 'choice', 'optionIds', jsonb_build_array(
           pg_temp.fid(12, (x.vid * 32 + x.pos) * 8
                           + CASE WHEN x.is_right THEN x.key_ordinal
                                  ELSE (x.key_ordinal + 1 + floor(pg_temp.r(x.n::bigint * 64 + x.pos, 64) * 3)::int) % 4 END)::text))
         WHEN 'true_false' THEN jsonb_build_object('type', 'true_false', 'value', (x.key_ordinal = 0) = x.is_right)
         ELSE jsonb_build_object('type', 'text', 'value',
           CASE WHEN x.frac >= 0.7 THEN 'I have lived here since 2019. The new park has opened near my house, so we often walk there in the evening.'
                WHEN x.frac >= 0.4 THEN 'I live here since 2019. There is a new park near my house and we go there.'
                ELSE 'I not sure. Park is new.' END)
       END,
       x.manual, x.auto_score, x.manual_score,
       CASE WHEN x.manual_score IS NOT NULL AND pg_temp.r(x.n::bigint * 64 + x.pos, 65) < 0.4 THEN
         CASE WHEN x.frac >= 0.8 THEN 'Đúng ý, câu rõ ràng.' WHEN x.frac >= 0.5 THEN 'Ý đúng nhưng còn lỗi ngữ pháp.'
              ELSE 'Chưa trả lời đúng yêu cầu; xem lại bài.' END END,
       CASE WHEN x.manual_score IS NOT NULL THEN x.teacher_id END,
       CASE WHEN x.manual_score IS NOT NULL THEN x.graded_at END,
       coalesce(CASE WHEN x.manual_score IS NOT NULL THEN x.graded_at END, x.submitted_at,
                x.started_at + interval '1 minute' * x.pos)
  FROM ans x;

-- --------------------------------------------------------------------- integrity events
-- Each attempt's log: the server's start, then groups spread over its time. A counted
-- absence is tab_hidden and tab_visible with awayMs at or above the assignment's 3,000 ms,
-- inside fullscreen_exit and fullscreen_enter on a test, so their number is focus_loss_count;
-- the other groups are window_blur and window_focus or tab_hidden and tab_visible under
-- 3,000 ms, or network_offline and network_online. Homework is sometimes pasted into; a
-- paper the timer handed in ends with timer_expired. client_seq is the offset in ms, as the
-- client sends it: even for the groups, odd for the paste, so none repeats. The number of
-- groups is set so the log holds about 1,000,000 events.
CREATE TEMP TABLE ev ON COMMIT DROP AS
SELECT a.n, a.id AS attempt_id, pg_temp.fid(15, a.n) AS session_id, a.started_at, a.is_test, a.focus AS c,
       pg_temp.ms(coalesce(a.submitted_at, (SELECT now_at FROM k)) - a.started_at) AS dur_ms,
       a.status = 'timed_out' AS timer,
       NOT a.is_test AND pg_temp.r(a.n, 71) < 0.3 AS pasted
  FROM att a;

CREATE TEMP TABLE ev_fixed ON COMMIT DROP AS
SELECT sum(1 + c * CASE WHEN is_test THEN 4 ELSE 2 END + timer::int + pasted::int) AS fixed, count(*) AS n FROM ev;

ALTER TABLE ev ADD COLUMN gt int;
UPDATE ev SET gt = c + least(greatest(CASE WHEN c > 0 THEN 1 ELSE 0 END,
                                      round((1000000 - (SELECT fixed FROM ev_fixed)) / (2.0 * (SELECT n FROM ev_fixed))
                                            * (0.4 + 1.2 * pg_temp.r(n, 72)))::int),
                             greatest(0, (dur_ms / 5000)::int - 1 - c));

INSERT INTO app.attempt_events (attempt_id, session_id, kind, occurred_at, received_at, client_seq, meta)
SELECT e.attempt_id, e.session_id, x.kind, e.started_at + x.off * interval '1 millisecond',
       e.started_at + (x.off + x.lag) * interval '1 millisecond', x.seq, x.meta
  FROM ev e
  CROSS JOIN LATERAL (
    SELECT 'start'::text AS kind, 0::bigint AS off, 0::bigint AS lag, NULL::int AS seq, NULL::jsonb AS meta
    UNION ALL
    SELECT 'timer_expired', e.dur_ms, 400, e.dur_ms::int, NULL WHERE e.timer
    UNION ALL
    SELECT 'paste', 2 * ((e.dur_ms * 37 / 100) / 2) + 1, 900, (2 * ((e.dur_ms * 37 / 100) / 2) + 1)::int, NULL WHERE e.pasted
  ) x
UNION ALL
SELECT e.attempt_id, e.session_id, y.kind, e.started_at + y.off * interval '1 millisecond',
       e.started_at + (y.off + 300 + (pg_temp.r(e.n::bigint * 64 + g.g, 75) * 2500)::bigint) * interval '1 millisecond',
       y.off::int, y.meta
  FROM ev e
  CROSS JOIN LATERAL generate_series(1, e.gt) AS g(g)
  CROSS JOIN LATERAL (
    SELECT floor((g.g - 0.5) * e.dur_ms / (e.gt + 1.0))::bigint AS base,
           e.dur_ms / (e.gt + 1.0) AS slot,
           floor(g.g * (e.c + 1.0) / (e.gt + 1)) > floor((g.g - 1) * (e.c + 1.0) / (e.gt + 1)) AS counted,
           pg_temp.r(e.n::bigint * 64 + g.g, 73) AS h,
           pg_temp.r(e.n::bigint * 64 + g.g, 74) AS h2
  ) s
  CROSS JOIN LATERAL (
    SELECT 2 * ((s.base + 3000 + floor(s.h2 * greatest(0, s.slot / 2 - 4000))::bigint) / 2) AS vis_at,
           200 + 2 * (floor(s.h2 * least(2700, s.slot * 0.4))::bigint / 2) AS away_s
  ) w
  CROSS JOIN LATERAL (
    SELECT * FROM (VALUES
      (1, CASE WHEN s.counted AND e.is_test THEN 'fullscreen_exit' END, 2 * (s.base / 2), NULL::jsonb),
      (2, CASE WHEN s.counted THEN 'tab_hidden' END, 2 * (s.base / 2) + 40, NULL),
      (3, CASE WHEN s.counted THEN 'tab_visible' END, w.vis_at + 40,
          jsonb_build_object('awayMs', w.vis_at - 2 * (s.base / 2))),
      (4, CASE WHEN s.counted AND e.is_test THEN 'fullscreen_enter' END, w.vis_at + 640, NULL),
      (5, CASE WHEN NOT s.counted THEN CASE WHEN s.h < 0.55 THEN 'window_blur' WHEN s.h < 0.93 THEN 'tab_hidden'
                                            ELSE 'network_offline' END END, 2 * (s.base / 2), NULL),
      (6, CASE WHEN NOT s.counted THEN CASE WHEN s.h < 0.55 THEN 'window_focus' WHEN s.h < 0.93 THEN 'tab_visible'
                                            ELSE 'network_online' END END, 2 * (s.base / 2) + w.away_s,
          CASE WHEN s.h < 0.93 THEN jsonb_build_object('awayMs', w.away_s) END)
    ) AS v(ord, kind, off, meta)
    WHERE v.kind IS NOT NULL
  ) y;

-- ----------------------------------------------------------------- sessions and registers
-- Each class meets twice a week in each of its terms: a series a weekday a term, in the
-- class's room, from the term's first such day to its last day. Of the occurrences that have
-- ended, 3,000 had their register taken and are stored with it (a mark for each member who
-- had joined by then, by the class's teacher when the session ended); thirty more were
-- cancelled. The rest stay virtual, as the product leaves an occurrence nobody touched.
CREATE TEMP TABLE series ON COMMIT DROP AS
SELECT ct.ix * 2 + p.w AS sn, pg_temp.fid(16, ct.ix * 2 + p.w) AS id, ct.c, ct.class_id, ct.teacher_id, ct.term_n,
       p.weekday, p.start_time, p.minutes, c.room, ct.starts_on + (p.weekday - 1) AS starts_on, ct.ends_on
  FROM ct JOIN cls c ON c.c = ct.c JOIN pattern p ON p.pattern = c.pattern;

INSERT INTO app.class_session_series (id, class_id, weekday, start_time, duration_minutes, room, starts_on, ends_on,
                                      time_zone, created_by, created_at, updated_at)
SELECT s.id, s.class_id, s.weekday, s.start_time, s.minutes, s.room, s.starts_on, s.ends_on, 'Asia/Ho_Chi_Minh',
       s.teacher_id, pg_temp.vn(s.starts_on - 10, '09:00'), pg_temp.vn(s.starts_on - 10, '09:00')
  FROM series s;

CREATE TEMP TABLE occ ON COMMIT DROP AS
SELECT s.*, w.w AS week, (s.starts_on + 7 * w.w) AS on_date, pg_temp.vn(s.starts_on + 7 * w.w, s.start_time) AS starts_at
  FROM series s
  CROSS JOIN LATERAL generate_series(0, (s.ends_on - s.starts_on) / 7) AS w(w)
 WHERE pg_temp.vn(s.starts_on + 7 * w.w, s.start_time) + s.minutes * interval '1 minute' < (SELECT now_at FROM k)
   AND EXISTS (SELECT 1 FROM mem m WHERE m.class_id = s.class_id
                                     AND m.joined_at <= pg_temp.vn(s.starts_on + 7 * w.w, s.start_time));

ALTER TABLE occ ADD COLUMN state text;
UPDATE occ SET state = 'marked'
 WHERE (sn, week) IN (SELECT sn, week FROM occ ORDER BY pg_temp.r(sn * 100 + week, 81) LIMIT 3000);
UPDATE occ SET state = 'cancelled'
 WHERE (sn, week) IN (SELECT sn, week FROM occ WHERE state IS NULL ORDER BY pg_temp.r(sn * 100 + week, 82) LIMIT 30);

INSERT INTO app.class_sessions (id, class_id, series_id, series_date, starts_at, duration_minutes, note, cancelled_at,
                                created_by, created_at, updated_at)
SELECT pg_temp.tid(o.starts_at, 17, o.sn * 64 + o.week), o.class_id, o.id, o.on_date, o.starts_at, o.minutes,
       CASE WHEN o.state = 'cancelled' THEN 'Nghỉ lễ; học bù tuần sau.' END,
       CASE WHEN o.state = 'cancelled' THEN o.starts_at - interval '2 days' END,
       o.teacher_id,
       CASE WHEN o.state = 'cancelled' THEN o.starts_at - interval '2 days' ELSE o.starts_at + o.minutes * interval '1 minute' END,
       CASE WHEN o.state = 'cancelled' THEN o.starts_at - interval '2 days' ELSE o.starts_at + o.minutes * interval '1 minute' END
  FROM occ o WHERE o.state IS NOT NULL;

INSERT INTO app.attendance_marks (session_id, student_id, status, marked_by, marked_at, note)
SELECT pg_temp.tid(o.starts_at, 17, o.sn * 64 + o.week), m.student_id,
       CASE WHEN x.h < s.truancy THEN 'absent' WHEN x.h < s.truancy + 0.05 THEN 'late' ELSE 'present' END,
       o.teacher_id, o.starts_at + (o.minutes + 5 + floor(x.h * 25)::int) * interval '1 minute',
       CASE WHEN x.h < s.truancy / 3 THEN 'Xin phép nghỉ.' END
  FROM occ o
  JOIN mem m ON m.class_id = o.class_id AND m.joined_at <= o.starts_at
  JOIN st s ON s.s = m.s
  CROSS JOIN LATERAL (SELECT pg_temp.r((o.sn * 100 + o.week) * 1000 + m.s, 83) AS h) x
 WHERE o.state = 'marked';

-- ------------------------------------------------------------------------------ activity
-- A year of activity days (R5, the Admin console's window): a student on two to six days in
-- ten while in a class, and on every day they started an attempt; a teacher on most weekdays;
-- the Admin on most days. A student whose classes have ended was last in the app a few days
-- after; a disabled one not after being disabled; the eight newest never.
CREATE TEMP TABLE span ON COMMIT DROP AS
SELECT s.s, s.id, s.diligence,
       (least(s.joined_p, coalesce(s.joined_q, s.joined_p)) AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS from_day,
       least((SELECT today FROM k), (s.disabled_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date,
             (SELECT max(CASE WHEN c.archived_at IS NULL THEN (SELECT today FROM k) ELSE c.last_day + 10 END)
                FROM mem m JOIN cls c ON c.c = m.c WHERE m.s = s.s)) AS to_day
  FROM st s WHERE NOT s.fresh;

INSERT INTO app.user_activity_days (user_id, day)
SELECT x.id, d.d::date
  FROM span x
  CROSS JOIN LATERAL generate_series(greatest(x.from_day, (SELECT today FROM k) - 364), x.to_day, interval '1 day') AS d(d)
 WHERE pg_temp.r(x.s::bigint * 100000 + (d.d::date - date '2000-01-01'), 85) < 0.2 + 0.4 * x.diligence
UNION
SELECT a.student_id, (a.started_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date
  FROM att a WHERE (a.started_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date >= (SELECT today FROM k) - 364
UNION
SELECT f.id, d.d::date
  FROM staff f
  CROSS JOIN LATERAL generate_series((SELECT today FROM k) - 364, (SELECT today FROM k), interval '1 day') AS d(d)
 WHERE pg_temp.r(f.n::bigint * 100000 + (d.d::date - date '2000-01-01'), 86)
       < CASE WHEN extract(isodow FROM d.d) <= 5 THEN 0.85 ELSE 0.35 END;

-- Signed in: last active on the last of those days or at the last hand-in, whichever is
-- later; last signed in on that day or up to six days before (DG-54, as 08 applies it).
UPDATE app.users u
   SET last_active_at = x.last_active,
       last_sign_in_at = greatest(u.created_at, x.last_active - floor(pg_temp.r(x.ukey, 87) * 6) * interval '1 day'
                                                  - interval '2 hours'),
       last_sign_in_method = 'password'
  FROM (
    SELECT y.user_id, max(y.ukey) AS ukey, least((SELECT now_at FROM k), max(y.at)) AS last_active
      FROM (
        SELECT d.user_id, 0 AS ukey, pg_temp.vn(max(d.day), '20:30') AS at FROM app.user_activity_days d GROUP BY d.user_id
        UNION ALL
        SELECT a.student_id, a.s, max(coalesce(a.submitted_at, a.started_at)) FROM att a GROUP BY a.student_id, a.s
      ) y
     GROUP BY y.user_id
  ) x
 WHERE u.id = x.user_id;

-- ------------------------------------------------------------------------------ messages
-- Threads (R7, F2): every class's channel, where its teacher posts; a direct thread between a
-- teacher and three in five of the students they teach, and between the Admin and one student
-- in ten; a colleague thread for three in five pairs of staff. 20,000 messages are shared out
-- by each thread's length and liveliness and spread over its life, which ends when the class
-- ends or the student is disabled. A reader has read up to the last message, except one in
-- four, who has not opened what others wrote in the last days; their notification item
-- (`msg:` + thread) holds the unread count.
CREATE TEMP TABLE people ON COMMIT DROP AS
SELECT n AS ukey, id, full_name, true AS staff FROM staff
UNION ALL
SELECT 1000 + s, id, full_name, false FROM st;

CREATE TEMP TABLE th ON COMMIT DROP AS
WITH raw AS (
  SELECT 'class' AS kind, c.id AS class_id, c.teacher_id AS staff_id, NULL::uuid AS student_id,
         NULL::uuid AS low_id, NULL::uuid AS high_id,
         c.created_at + interval '10 days' AS start_at,
         least((SELECT now_at FROM k), coalesce(c.archived_at - interval '7 days', (SELECT now_at FROM k))) AS end_at,
         1.0 AS liveliness, c.c::bigint AS key
    FROM cls c
  UNION ALL
  (SELECT DISTINCT ON (m.teacher_id, m.s) 'direct', NULL, m.teacher_id, m.student_id, NULL, NULL,
         m.joined_at + (3 + floor(pg_temp.r(m.s * 100 + m.c, 91) * 30)) * interval '1 day',
         least((SELECT now_at FROM k), coalesce(c.archived_at, (SELECT now_at FROM k)),
               coalesce(s.disabled_at, (SELECT now_at FROM k))),
         0.3 + 0.9 * pg_temp.r(m.s * 100 + m.c, 92), 100000 + m.s * 100 + m.c
    FROM mem m JOIN cls c ON c.c = m.c JOIN st s ON s.s = m.s
   WHERE NOT s.fresh AND pg_temp.r(m.s * 100 + m.c, 93) < 0.6
   ORDER BY m.teacher_id, m.s, m.joined_at DESC)
  UNION ALL
  SELECT 'direct', NULL, (SELECT id FROM staff WHERE n = 0), s.id, NULL, NULL,
         s.created_at + interval '5 days', least((SELECT now_at FROM k), coalesce(s.disabled_at, (SELECT now_at FROM k))),
         0.3, 200000 + s.s
    FROM st s WHERE NOT s.fresh AND pg_temp.r(s.s, 94) < 0.1
  UNION ALL
  SELECT 'colleague', NULL, NULL, NULL, least(a.id, b.id), greatest(a.id, b.id),
         pg_temp.vn((SELECT d FROM t0) + floor(pg_temp.r(a.n * 10 + b.n, 95) * 300)::int, '08:00'),
         (SELECT now_at FROM k) - interval '30 minutes', 1.5, 300000 + a.n * 10 + b.n
    FROM staff a JOIN staff b ON a.n < b.n
   WHERE pg_temp.r(a.n * 10 + b.n, 96) < 0.6
)
SELECT row_number() OVER (ORDER BY start_at, key)::int AS tn, r.*,
       extract(epoch FROM r.end_at - r.start_at) / 604800 * r.liveliness AS weight
  FROM raw r WHERE r.end_at > r.start_at + interval '1 day';

ALTER TABLE th ADD COLUMN n int, ADD COLUMN id uuid;
UPDATE th SET n = greatest(1, round(weight * 20000 / (SELECT sum(weight) FROM th))::int),
              id = pg_temp.tid(start_at, 18, tn);

CREATE TEMP TABLE msg ON COMMIT DROP AS
SELECT t.tn, t.kind, t.id AS conversation_id, x.k,
       t.start_at + (t.end_at - t.start_at) * ((x.k - 1) + pg_temp.r(t.tn * 10000 + x.k, 97)) / t.n AS at,
       CASE t.kind
         WHEN 'class' THEN t.staff_id
         WHEN 'colleague' THEN CASE WHEN pg_temp.r(t.tn * 10000 + x.k, 98) < 0.5 THEN t.low_id ELSE t.high_id END
         ELSE CASE WHEN pg_temp.r(t.tn * 10000 + x.k, 98) < CASE WHEN x.k = 1 THEN 0.75 ELSE 0.5 END
                   THEN t.staff_id ELSE t.student_id END
       END AS sender_id,
       pg_temp.r(t.tn * 10000 + x.k, 99) AS h
  FROM th t CROSS JOIN LATERAL generate_series(1, t.n) AS x(k);

ALTER TABLE msg ADD COLUMN mn int, ADD COLUMN id uuid, ADD COLUMN body text;
UPDATE msg m SET mn = x.mn FROM (SELECT tn, k, row_number() OVER (ORDER BY at, tn, k)::int AS mn FROM msg) x
 WHERE x.tn = m.tn AND x.k = m.k;
UPDATE msg m SET id = pg_temp.tid(m.at, 19, m.mn),
  body = CASE
    WHEN m.kind = 'class' THEN (ARRAY[
      'Thứ Sáu này lớp chuyển sang phòng khác vì trung tâm diễn tập phòng cháy.',
      'Nhắc lại: bài kiểm tra đóng lúc 21:00 tối nay. Nên làm trên laptop.',
      'Bài nghe tuần này mở đến thứ Năm. Các em nhớ đeo tai nghe.',
      'Chủ nhật này lớp nghỉ. Cả lớp học bù vào chiều thứ Bảy nhé.',
      'Cô đã chấm xong bài viết, các em xem nhận xét trong mục Kết quả.',
      'Tuần sau kiểm tra giữa kỳ, các em ôn Unit 4 đến Unit 6.'])[1 + floor(m.h * 6)::int]
    WHEN m.kind = 'colleague' THEN (ARRAY[
      'Anh gửi em đề nghe Unit 5, em xem giúp phần đáp án câu 7.',
      'Lớp tối thứ Tư mượn phòng 3 được không chị?',
      'Em đã chia sẻ bộ câu hỏi từ vựng, chị dùng thoải mái nhé.',
      'Cảm ơn anh, em sửa xong rồi.',
      'Tuần này mình họp chuyên môn lúc 17:00 thứ Năm.',
      'Chị xem giúp em điểm bài thi thử của lớp IELTS 6.5 với.'])[1 + floor(m.h * 6)::int]
    WHEN m.sender_id IN (SELECT id FROM staff) THEN (ARRAY[
      'Chào em, tuần này phần ngữ pháp của em tiến bộ rõ.',
      'Em nhớ làm bài về nhà trước thứ Năm nhé.',
      'Cô mở lại bài cho em đến thứ Sáu. Em xem lại phần nhận xét trước nhé.',
      'Điểm bài từ vựng tốt lắm!',
      'Buổi sau em đến sớm 10 phút để cô chữa bài viết.',
      'Em đã nộp bài chưa? Hệ thống chưa thấy lượt làm của em.'])[1 + floor(m.h * 6)::int]
    ELSE (ARRAY[
      'Dạ, em cảm ơn cô ạ!',
      'Cô ơi, em làm lại bài kiểm tra được không ạ?',
      'Lúc làm bài wifi nhà em bị rớt nên hệ thống tính là em rời khỏi bài ạ.',
      'Dạ em nộp rồi ạ.',
      'Em xin nghỉ buổi thứ Bảy vì nhà có việc ạ.',
      'Cô ơi câu 4 đáp án là gì vậy ạ?'])[1 + floor(m.h * 6)::int]
  END;

INSERT INTO app.conversations (id, kind, class_id, staff_id, student_id, created_at, last_message_at, colleague_low_id,
                               colleague_high_id)
SELECT t.id, t.kind, t.class_id, CASE WHEN t.kind = 'direct' THEN t.staff_id END, t.student_id, t.start_at,
       (SELECT max(m.at) FROM msg m WHERE m.tn = t.tn), t.low_id, t.high_id
  FROM th t;

INSERT INTO app.messages (id, conversation_id, sender_id, client_id, body, created_at)
SELECT m.id, m.conversation_id, m.sender_id, pg_temp.fid(20, m.mn), m.body, m.at FROM msg m;

-- Readers: both sides of a direct or colleague thread, and the members of a class who had
-- joined before its last post and have signed in.
CREATE TEMP TABLE reader ON COMMIT DROP AS
SELECT t.tn, t.kind, t.id AS conversation_id, u.user_id, t.class_id, t.staff_id, t.student_id, t.low_id, t.high_id,
       CASE WHEN pg_temp.r(t.tn * 10000 + p.ukey, 100) < 0.75 THEN (SELECT now_at FROM k)
            ELSE (SELECT now_at FROM k) - (1 + floor(pg_temp.r(t.tn * 10000 + p.ukey, 101) * 10)) * interval '1 day' END AS seen_until
  FROM th t
  CROSS JOIN LATERAL (
    SELECT t.staff_id AS user_id WHERE t.kind = 'direct'
    UNION ALL SELECT t.student_id WHERE t.kind = 'direct'
    UNION ALL SELECT t.low_id WHERE t.kind = 'colleague'
    UNION ALL SELECT t.high_id WHERE t.kind = 'colleague'
    UNION ALL SELECT m.student_id FROM mem m JOIN st s ON s.s = m.s
               WHERE t.kind = 'class' AND m.class_id = t.class_id AND NOT s.fresh
                 AND m.joined_at < (SELECT max(x.at) FROM msg x WHERE x.tn = t.tn)
  ) u
  JOIN people p ON p.id = u.user_id;

ALTER TABLE reader ADD COLUMN last_read uuid, ADD COLUMN read_msg_at timestamptz, ADD COLUMN read_at timestamptz, ADD COLUMN unread int,
                   ADD COLUMN last_in_at timestamptz, ADD COLUMN last_in_body text, ADD COLUMN last_in_sender uuid;
UPDATE reader r SET last_read = x.id, read_msg_at = x.at, read_at = least((SELECT now_at FROM k), x.at + interval '4 minutes')
  FROM (SELECT DISTINCT ON (r2.tn, r2.user_id) r2.tn, r2.user_id, m.id, m.at
          FROM reader r2 JOIN msg m ON m.tn = r2.tn
         WHERE m.at <= r2.seen_until OR m.sender_id = r2.user_id
         ORDER BY r2.tn, r2.user_id, m.at DESC) x
 WHERE x.tn = r.tn AND x.user_id = r.user_id;
UPDATE reader r SET unread = x.unread, last_in_at = x.at, last_in_body = x.body, last_in_sender = x.sender_id
  FROM (SELECT DISTINCT ON (r2.tn, r2.user_id) r2.tn, r2.user_id, m.at, m.body, m.sender_id,
               count(*) FILTER (WHERE m.at > coalesce(r2.read_msg_at, '-infinity'))
                 OVER (PARTITION BY r2.tn, r2.user_id) AS unread
          FROM reader r2 JOIN msg m ON m.tn = r2.tn AND m.sender_id <> r2.user_id
         ORDER BY r2.tn, r2.user_id, m.at DESC) x
 WHERE x.tn = r.tn AND x.user_id = r.user_id;

INSERT INTO app.conversation_reads (conversation_id, user_id, last_read_message_id, read_at)
SELECT conversation_id, user_id, last_read, read_at FROM reader WHERE last_read IS NOT NULL;

-- ------------------------------------------------------------------------- notifications
-- What the product would have written over the years (R4), each with the dedupe key, params
-- and target its producer uses: for students, an assignment opening, the 24-hour reminder to
-- one who had not handed in by then, a result once its score shows, an extension, a thread's
-- item; for teachers, papers handed in (one item a fifteen-minute bucket), a flagged attempt,
-- the hour before a close, the weekly summary, a thread's item. The newest 50,000 are kept, as
-- if older ones had been pruned. One older than a week was read within a day, nine in ten;
-- a newer one, two in five; a thread's item is unread while the thread is.
CREATE TEMP TABLE note (user_id uuid, kind text, dedupe_key text, params jsonb, target jsonb, created_at timestamptz,
                        read_at timestamptz, ukey bigint) ON COMMIT DROP;

-- assignment.opened, to every student the assignment reached.
INSERT INTO note
SELECT p.student_id, 'assignment.opened', 'opened:' || p.assignment_id,
       jsonb_build_object('title', t.title, 'closesAt', pg_temp.iso(coalesce(e.closes_at, p.closes_at))),
       jsonb_build_object('route', 'studentAssignment', 'assignmentId', p.assignment_id),
       p.opens_at, NULL, p.i * 1000 + p.s
  FROM pair p JOIN asg a ON a.i = p.i JOIN test t ON t.j = a.j
  LEFT JOIN ext e ON e.i = p.i AND e.s = p.s;

-- assignment.due_soon (24h), to a student with nothing handed in a day before their close.
INSERT INTO note
SELECT p.student_id, 'assignment.due_soon',
       'due_soon:' || p.assignment_id || ':' || floor(extract(epoch FROM coalesce(e.closes_at, p.closes_at)))::bigint || ':24h',
       jsonb_build_object('title', t.title, 'closesAt', pg_temp.iso(coalesce(e.closes_at, p.closes_at))),
       jsonb_build_object('route', 'studentAssignment', 'assignmentId', p.assignment_id),
       coalesce(e.closes_at, p.closes_at) - interval '24 hours', NULL, p.i * 1000 + p.s + 500000000
  FROM pair p JOIN asg a ON a.i = p.i JOIN test t ON t.j = a.j
  LEFT JOIN ext e ON e.i = p.i AND e.s = p.s
 WHERE coalesce(e.closes_at, p.closes_at) - interval '24 hours' BETWEEN p.opens_at AND (SELECT now_at FROM k)
   AND NOT EXISTS (SELECT 1 FROM att x WHERE x.i = p.i AND x.s = p.s AND x.submitted_at IS NOT NULL
                      AND x.submitted_at <= coalesce(e.closes_at, p.closes_at) - interval '24 hours');

-- result.ready: a graded attempt, when its score shows (at grading, or at the close).
INSERT INTO note
SELECT a.student_id, 'result.ready', 'ready:' || a.id, jsonb_build_object('title', t.title),
       jsonb_build_object('route', 'result', 'attemptId', a.id),
       CASE WHEN a.after_close THEN greatest(a.graded_at, a.close_for) ELSE a.graded_at END, NULL, a.n
  FROM att a JOIN asg g ON g.i = a.i JOIN test t ON t.j = g.j
 WHERE a.status = 'graded'
   AND CASE WHEN a.after_close THEN greatest(a.graded_at, a.close_for) ELSE a.graded_at END <= (SELECT now_at FROM k);

-- assignment.extended, to the student given more time.
INSERT INTO note
SELECT s.id, 'assignment.extended', 'extended:' || a.id,
       jsonb_build_object('title', t.title, 'closesAt', pg_temp.iso(e.closes_at)),
       jsonb_build_object('route', 'studentAssignment', 'assignmentId', a.id), e.created_at, NULL, e.i * 1000 + e.s
  FROM ext e JOIN asg a ON a.i = e.i JOIN test t ON t.j = a.j JOIN st s ON s.s = e.s;

-- attempt.submitted, to the assignment's teacher: the papers of each fifteen minutes.
INSERT INTO note
SELECT g.teacher_id, 'attempt.submitted', 'submitted:' || g.id || ':' || b.bucket,
       jsonb_build_object('title', t.title, 'count', b.n, 'toGrade', b.to_grade),
       jsonb_build_object('route', 'assignment', 'assignmentId', g.id), b.last_at, NULL, g.i * 100000 + b.bucket % 100000
  FROM (SELECT a.i, floor(extract(epoch FROM a.submitted_at) / 900)::bigint AS bucket, count(*)::int AS n,
               (count(*) FILTER (WHERE a.has_manual))::int AS to_grade, max(a.submitted_at) AS last_at
          FROM att a WHERE a.submitted_at IS NOT NULL GROUP BY 1, 2) b
  JOIN asg g ON g.i = b.i JOIN test t ON t.j = g.j;

-- attempt.flagged, to the teacher, when the paper is handed in.
INSERT INTO note
SELECT a.teacher_id, 'attempt.flagged', 'flagged:' || a.id,
       jsonb_build_object('studentName', s.full_name, 'title', t.title, 'focusLost', a.focus),
       jsonb_build_object('route', 'attempt', 'attemptId', a.id), a.submitted_at, NULL, a.n + 700000000
  FROM att a JOIN st s ON s.s = a.s JOIN asg g ON g.i = a.i JOIN test t ON t.j = g.j
 WHERE a.flagged;

-- assignment.closing, to the teacher an hour before the close, with who has not handed in.
INSERT INTO note
SELECT g.teacher_id, 'assignment.closing', 'closing:' || g.id || ':' || floor(extract(epoch FROM g.closes_at))::bigint,
       jsonb_build_object('title', t.title, 'notSubmitted',
         (SELECT count(*) FROM pair p WHERE p.i = g.i
             AND NOT EXISTS (SELECT 1 FROM att x WHERE x.i = p.i AND x.s = p.s AND x.submitted_at <= g.closes_at - interval '1 hour'))::int),
       jsonb_build_object('route', 'assignment', 'assignmentId', g.id), g.closes_at - interval '1 hour', NULL, g.i + 800000000
  FROM asg g JOIN test t ON t.j = g.j
 WHERE g.published_at IS NOT NULL AND g.closes_at - interval '1 hour' <= (SELECT now_at FROM k);

-- summary.weekly, to a teacher each Monday after a week with papers.
INSERT INTO note
SELECT a.teacher_id, 'summary.weekly', 'weekly:' || to_char(w.monday, 'IYYY-"W"IW'),
       jsonb_build_object('count', count(*)::int, 'toGrade', (count(*) FILTER (WHERE a.has_manual))::int,
                          'flagged', (count(*) FILTER (WHERE a.flagged))::int,
                          'classNames', (SELECT jsonb_agg(x.name ORDER BY x.name) FROM (
                             SELECT DISTINCT c.name FROM att b JOIN asg g ON g.i = b.i JOIN cls c ON c.c = g.c
                              WHERE b.teacher_id = a.teacher_id AND b.submitted_at IS NOT NULL
                                AND date_trunc('week', b.submitted_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date = w.monday
                              ORDER BY c.name LIMIT 5) x)),
       jsonb_build_object('route', 'dashboard'), pg_temp.vn(w.monday + 7, '07:00'), NULL,
       a.teacher_n * 100000 + (w.monday - date '2000-01-03') / 7 + 900000000
  FROM att a CROSS JOIN LATERAL (SELECT date_trunc('week', a.submitted_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS monday) w
 WHERE a.submitted_at IS NOT NULL AND pg_temp.vn(w.monday + 7, '07:00') <= (SELECT now_at FROM k)
 GROUP BY a.teacher_id, a.teacher_n, w.monday;

-- A thread's item, to each reader something was written to: message.received for staff,
-- message.from_teacher for a student.
INSERT INTO note
SELECT r.user_id, CASE WHEN p.staff THEN 'message.received' ELSE 'message.from_teacher' END, 'msg:' || r.conversation_id,
       jsonb_build_object('senderName', w.full_name, 'count', greatest(r.unread, 1), 'excerpt', left(r.last_in_body, 80))
         || CASE WHEN r.kind = 'class' THEN jsonb_build_object('className', c.name) ELSE '{}'::jsonb END,
       CASE WHEN p.staff THEN jsonb_build_object('route', 'messages')
                              || CASE WHEN r.kind = 'colleague' THEN jsonb_build_object('colleagueId', w.id)
                                      ELSE jsonb_build_object('studentId', r.student_id) END
            ELSE jsonb_build_object('route', 'studentMessages')
                 || CASE WHEN r.kind = 'class' THEN jsonb_build_object('classId', r.class_id)
                         ELSE jsonb_build_object('teacherId', r.staff_id) END END,
       r.last_in_at, CASE WHEN r.unread = 0 THEN r.read_at END, r.tn * 10000 + p.ukey + 950000000
  FROM reader r JOIN people p ON p.id = r.user_id JOIN people w ON w.id = r.last_in_sender
  LEFT JOIN cls c ON c.id = r.class_id
 WHERE r.last_in_at IS NOT NULL;

CREATE TEMP TABLE kept ON COMMIT DROP AS
SELECT n.*, row_number() OVER (ORDER BY n.created_at, n.ukey, n.kind)::int AS nn
  FROM (SELECT * FROM note WHERE created_at <= (SELECT now_at FROM k) ORDER BY created_at DESC, ukey, kind LIMIT 50000) n;

INSERT INTO app.notifications (id, user_id, kind, params, target, dedupe_key, created_at, updated_at, read_at)
SELECT pg_temp.tid(n.created_at, 21, n.nn), n.user_id, n.kind, n.params, n.target, n.dedupe_key, n.created_at, n.created_at,
       CASE WHEN n.kind IN ('message.received', 'message.from_teacher') THEN n.read_at
            WHEN n.created_at < (SELECT now_at FROM k) - interval '7 days'
              THEN CASE WHEN pg_temp.r(n.nn, 111) < 0.9
                        THEN least((SELECT now_at FROM k), n.created_at + (1 + floor(pg_temp.r(n.nn, 112) * 23)) * interval '1 hour') END
            WHEN pg_temp.r(n.nn, 111) < 0.4
              THEN least((SELECT now_at FROM k), n.created_at + (1 + floor(pg_temp.r(n.nn, 112) * 23)) * interval '1 hour') END
  FROM kept n;

-- A few chose email as well as the bell: one student in eight the 24-hour reminder, every
-- other teacher the weekly summary.
INSERT INTO app.notification_preferences (user_id, event, in_app, email, updated_at)
SELECT s.id, 'assignment.due_soon', true, true, s.created_at + interval '2 days' FROM st s WHERE pg_temp.r(s.s, 113) < 0.125
UNION ALL
SELECT f.id, 'summary.weekly', true, true, f.created_at + interval '30 days' FROM staff f WHERE f.n % 2 = 1;

-- ------------------------------------------------------------------------------- learn
-- Vocabulary and courses (R10). Sixty lists of fifty words: eight the Admin's, the rest the
-- Teachers'. A teacher gives their lists to each of their classes, one every three weeks, and
-- a student meets a list's words in order, ten a day of practice, the diligent further than
-- the others. Twelve courses of five units of five lessons: the Admin's eight are shared with
-- every teacher and followed by every class, the other four by their own teachers' classes. A
-- student finishes a course's lessons in order, over their time in the class, and a test
-- lesson by handing in its paper.

-- practised: the 100,000 days on which a student practised, the last of them yesterday at
-- the latest; nth counts a student's own.
CREATE TEMP TABLE practised ON COMMIT DROP AS
WITH chosen AS (
  SELECT x.s, x.id AS student_id, d.d::date AS day
    FROM span x
    CROSS JOIN LATERAL generate_series(x.from_day, least(x.to_day, (SELECT today FROM k) - 1), interval '1 day') AS d(d)
   ORDER BY pg_temp.r(x.s::bigint * 100000 + (d.d::date - date '2000-01-01'), 120) / x.diligence, x.s, d.d
   LIMIT 100000
)
SELECT c.*, row_number() OVER (PARTITION BY c.s ORDER BY c.day)::int AS nth FROM chosen c;
CREATE INDEX ON practised (s, nth);

CREATE TEMP TABLE topic ON COMMIT DROP AS
SELECT l::int, (l - 1)::int % 8 AS owner_n, x.noun, x.meaning,
       (ARRAY['a1', 'a2', 'b1', 'b2'])[(l - 1)::int % 4 + 1] AS level,
       pg_temp.vn(t0.d - 40 + (l::int - 1) / 8, '15:00') AS created_at
  FROM t0 CROSS JOIN unnest(
    ARRAY['house', 'garden', 'kitchen', 'street', 'market', 'school', 'teacher', 'student', 'lesson', 'book',
          'story', 'letter', 'picture', 'song', 'film', 'game', 'team', 'friend', 'family', 'child',
          'neighbour', 'doctor', 'nurse', 'farmer', 'driver', 'artist', 'writer', 'singer', 'dog', 'cat',
          'bird', 'horse', 'fish', 'tree', 'flower', 'river', 'lake', 'mountain', 'beach', 'island',
          'village', 'city', 'bridge', 'train', 'bus', 'boat', 'car', 'bicycle', 'journey', 'holiday',
          'hotel', 'restaurant', 'meal', 'breakfast', 'cake', 'fruit', 'shirt', 'dress', 'phone', 'computer'],
    ARRAY['ngôi nhà', 'khu vườn', 'nhà bếp', 'con phố', 'khu chợ', 'trường học', 'giáo viên', 'học sinh', 'bài học', 'quyển sách',
          'câu chuyện', 'lá thư', 'bức tranh', 'bài hát', 'bộ phim', 'trò chơi', 'đội', 'người bạn', 'gia đình', 'đứa trẻ',
          'người hàng xóm', 'bác sĩ', 'y tá', 'người nông dân', 'tài xế', 'hoạ sĩ', 'nhà văn', 'ca sĩ', 'con chó', 'con mèo',
          'con chim', 'con ngựa', 'con cá', 'cái cây', 'bông hoa', 'dòng sông', 'hồ nước', 'ngọn núi', 'bãi biển', 'hòn đảo',
          'ngôi làng', 'thành phố', 'cây cầu', 'đoàn tàu', 'xe buýt', 'con thuyền', 'ô tô', 'xe đạp', 'chuyến đi', 'kỳ nghỉ',
          'khách sạn', 'nhà hàng', 'bữa ăn', 'bữa sáng', 'cái bánh', 'trái cây', 'áo sơ mi', 'chiếc váy', 'điện thoại', 'máy tính']
  ) WITH ORDINALITY AS x(noun, meaning, l);

INSERT INTO app.word_lists (id, owner_id, name, level, description, created_by, created_at, updated_at)
SELECT pg_temp.tid(t.created_at, 22, t.l), f.id, 'Collocations: ' || t.noun, t.level,
       'Fifty adjectives to use with "' || t.noun || '".', f.id, t.created_at, t.created_at
  FROM topic t JOIN staff f ON f.n = t.owner_n;

CREATE TEMP TABLE word ON COMMIT DROP AS
SELECT t.l, (a.o - 1)::int AS ordinal, pg_temp.fid(23, t.l * 100 + a.o) AS id, pg_temp.tid(t.created_at, 22, t.l) AS list_id,
       a.adjective || ' ' || t.noun AS term, t.meaning || ' ' || a.vi AS meaning, t.created_at, t.owner_n,
       CASE WHEN a.o % 10 = 1 THEN pg_temp.tid(t.created_at, 29, t.l * 100 + a.o) END AS audio_id
  FROM topic t CROSS JOIN unnest(
    ARRAY['new', 'old', 'big', 'small', 'beautiful', 'ugly', 'good', 'bad', 'famous', 'strange',
          'quiet', 'noisy', 'clean', 'dirty', 'expensive', 'cheap', 'young', 'happy', 'sad', 'friendly',
          'dangerous', 'safe', 'interesting', 'boring', 'popular', 'ordinary', 'modern', 'traditional', 'local', 'foreign',
          'lovely', 'terrible', 'perfect', 'special', 'simple', 'important', 'favourite', 'familiar', 'unusual', 'wonderful',
          'tiny', 'huge', 'lucky', 'mysterious', 'peaceful', 'colourful', 'typical', 'unforgettable', 'remarkable', 'imaginary'],
    ARRAY['mới', 'cũ', 'lớn', 'nhỏ', 'đẹp', 'xấu', 'tốt', 'tệ', 'nổi tiếng', 'kỳ lạ',
          'yên tĩnh', 'ồn ào', 'sạch sẽ', 'bẩn', 'đắt tiền', 'rẻ', 'trẻ', 'vui vẻ', 'buồn', 'thân thiện',
          'nguy hiểm', 'an toàn', 'thú vị', 'nhàm chán', 'được ưa chuộng', 'bình thường', 'hiện đại', 'truyền thống', 'địa phương', 'nước ngoài',
          'đáng yêu', 'kinh khủng', 'hoàn hảo', 'đặc biệt', 'đơn giản', 'quan trọng', 'yêu thích', 'quen thuộc', 'khác thường', 'tuyệt vời',
          'tí hon', 'khổng lồ', 'may mắn', 'bí ẩn', 'thanh bình', 'nhiều màu sắc', 'điển hình', 'khó quên', 'đáng chú ý', 'tưởng tượng']
  ) WITH ORDINALITY AS a(adjective, vi, o);

INSERT INTO app.media_assets (id, kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256,
                              uploaded_by, owner_id, created_at)
SELECT w.audio_id, 'audio', 'media/volume/word-' || w.l || '-' || w.ordinal || '.mp3', 'audio/mpeg', 24000, 1500,
       replace(w.term, ' ', '-') || '.mp3', sha256(convert_to(w.audio_id::text, 'UTF8')), f.id, f.id, w.created_at
  FROM word w JOIN staff f ON f.n = w.owner_n WHERE w.audio_id IS NOT NULL;

INSERT INTO app.words (id, list_id, ordinal, term, part_of_speech, meaning, example, audio_asset_id, audio_asset_kind, created_at, updated_at)
SELECT w.id, w.list_id, w.ordinal, w.term, 'noun', w.meaning, 'We talked about the ' || w.term || ' in class today.',
       w.audio_id, CASE WHEN w.audio_id IS NOT NULL THEN 'audio'::app.media_kind END, w.created_at, w.created_at
  FROM word w;

CREATE TEMP TABLE deck ON COMMIT DROP AS
SELECT x.*, pg_temp.vn(x.day, '17:00') AS assigned_at,
       (row_number() OVER (ORDER BY x.c, x.l))::int AS n
  FROM (
    SELECT c.c, c.id AS class_id, c.teacher_id, t.l,
           c.first_day + 21 * (row_number() OVER (PARTITION BY c.c ORDER BY t.l) - 1)::int AS day
      FROM cls c JOIN topic t ON t.owner_n = c.teacher_n
  ) x WHERE x.day < (SELECT today FROM k);

INSERT INTO app.flashcard_assignments (id, word_list_id, class_id, new_words_per_day, daily_reminder, assigned_by, assigned_at)
SELECT pg_temp.tid(d.assigned_at, 24, d.n), pg_temp.tid(t.created_at, 22, t.l), d.class_id,
       (ARRAY[5, 10, 15, 20])[d.n % 4 + 1], d.n % 3 <> 0, d.teacher_id, d.assigned_at
  FROM deck d JOIN topic t ON t.l = d.l;

-- A word is met on one practised day and last reviewed on that day or a later one, more
-- often a recent one. The schedule is the scheduler's (vocabulary/domain): three days, then
-- each interval the last one times 2.5, and a forgotten word is due again in a minute.
CREATE TEMP TABLE review ON COMMIT DROP AS
WITH held AS (
  SELECT m.s, m.student_id, d.l, min(greatest(d.day, (m.joined_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)) AS day
    FROM mem m JOIN deck d ON d.c = m.c GROUP BY m.s, m.student_id, d.l
), open AS (
  SELECT h.*, x.lo, x.hi
    FROM held h
    CROSS JOIN LATERAL (SELECT min(p.nth) AS lo, max(p.nth) AS hi FROM practised p WHERE p.s = h.s AND p.day > h.day) x
   WHERE x.lo IS NOT NULL
), chosen AS (
  SELECT o.s, o.student_id, w.id AS word_id, w.l * 100 + w.ordinal AS n, o.hi,
         least(o.hi, o.lo + w.ordinal / 10) AS first_nth
    FROM open o JOIN word w ON w.l = o.l JOIN st ON st.s = o.s
   ORDER BY w.ordinal / 50.0 - 1.5 * st.diligence * (0.3 + 0.7 * pg_temp.r(o.s * 100 + o.l, 121)), o.s, w.id
   LIMIT 120000
), placed AS (
  SELECT c.*, c.first_nth + floor((c.hi - c.first_nth) * pg_temp.r(c.s::bigint * 10000 + c.n, 122) ^ 0.3)::int AS last_nth,
         pg_temp.r(c.s::bigint * 10000 + c.n, 123) AS luck
    FROM chosen c
), graded AS (
  SELECT p.*, f.day AS first_day, g.day AS last_day,
         CASE WHEN p.luck < 0.10 THEN 1 ELSE 3 END AS grade,
         CASE WHEN p.luck < 0.10 THEN 0 ELSE 1 + least(5, (p.last_nth - p.first_nth) / 6) END AS repetitions
    FROM placed p
    JOIN practised f ON f.s = p.s AND f.nth = p.first_nth
    JOIN practised g ON g.s = p.s AND g.nth = p.last_nth
)
SELECT g.*, (ARRAY[0, 3, 8, 20, 50, 125, 313])[g.repetitions + 1] AS interval_days,
       pg_temp.vn(g.first_day, '20:00') + (g.n % 1200) * interval '1 second' AS first_at,
       pg_temp.vn(g.last_day, '20:00') + (g.n % 1200 + CASE WHEN g.last_nth = g.first_nth THEN 0 ELSE 1 END) * interval '1 second' AS last_at
  FROM graded g;

INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_grade, last_review_id,
                              first_reviewed_at, last_reviewed_at)
SELECT r.student_id, r.word_id, CASE WHEN r.grade = 1 THEN 2.30 ELSE 2.50 END, r.interval_days, r.repetitions,
       CASE WHEN r.grade = 1 THEN 1 ELSE 0 END,
       r.last_at + CASE WHEN r.grade = 1 THEN interval '1 minute' ELSE r.interval_days * interval '1 day' END,
       r.grade, pg_temp.fid(25, r.s::bigint * 10000 + r.n), r.first_at, r.last_at
  FROM review r;

INSERT INTO app.practice_days (student_id, day, reviews)
SELECT p.student_id, p.day, 5 + floor(30 * pg_temp.r(p.s * 2000 + p.nth, 124))::int + coalesce(x.reviewed, 0)
  FROM practised p
  LEFT JOIN (SELECT s, last_nth, count(*)::int AS reviewed FROM review GROUP BY s, last_nth) x ON x.s = p.s AND x.last_nth = p.nth;

-- Courses. Course k is the Admin's up to 8, then teacher k - 8's. Every fourth opens all its
-- units at once; the others each after the one before. A unit is a reading, a video, a
-- listening lesson and flashcards, then a test in every other unit and a reading in the rest.
CREATE TEMP TABLE course ON COMMIT DROP AS
SELECT n, CASE WHEN n <= 8 THEN 0 ELSE n - 8 END AS owner_n, pg_temp.vn(t0.d - 30 + n, '11:00') AS created_at
  FROM t0 CROSS JOIN generate_series(1, 12) AS n;
ALTER TABLE course ADD COLUMN id uuid, ADD COLUMN owner_id uuid;
UPDATE course k SET id = pg_temp.tid(k.created_at, 26, k.n), owner_id = f.id FROM staff f WHERE f.n = k.owner_n;

INSERT INTO app.courses (id, owner_id, title, level, description, status, created_by, created_at, updated_at)
SELECT k.id, k.owner_id,
       (ARRAY['Everyday English', 'English for Travel', 'Reading Skills', 'Listening Skills', 'Grammar in Use', 'Writing Skills'])[(k.n - 1) % 6 + 1]
         || ' ' || ((k.n - 1) / 6 + 1),
       (ARRAY['a1', 'a2', 'b1', 'b2'])[(k.n - 1) % 4 + 1], 'Năm bài lớn, mỗi bài năm hoạt động.', 'published', k.owner_id, k.created_at, k.created_at
  FROM course k;

INSERT INTO app.content_shares (kind, course_id, grantee_id, access, granted_by, created_at, updated_at)
SELECT 'course', k.id, f.id, 'use', k.owner_id, k.created_at + interval '1 hour', k.created_at + interval '1 hour'
  FROM course k JOIN staff f ON f.n > 0 WHERE k.owner_n = 0;

INSERT INTO app.course_units (id, course_id, ordinal, title, release_rule, created_at, updated_at)
SELECT pg_temp.fid(27, k.n * 10 + u), k.id, u - 1, 'Unit ' || u, CASE WHEN u = 1 OR k.n % 4 = 0 THEN 'open' ELSE 'after_previous' END,
       k.created_at, k.created_at
  FROM course k CROSS JOIN generate_series(1, 5) AS u;

CREATE TEMP TABLE lesson ON COMMIT DROP AS
SELECT k.n AS course_n, k.id AS course_id, k.owner_id, k.owner_n, k.created_at, (u - 1) * 5 + o AS pos, u, o,
       pg_temp.fid(28, k.n * 100 + (u - 1) * 5 + o) AS id,
       CASE o WHEN 1 THEN 'reading' WHEN 2 THEN 'video' WHEN 3 THEN 'listening' WHEN 4 THEN 'flashcards'
              ELSE CASE WHEN (k.n + u) % 2 = 0 THEN 'test' ELSE 'reading' END END AS kind
  FROM course k CROSS JOIN generate_series(1, 5) AS u CROSS JOIN generate_series(1, 5) AS o;
-- A test lesson's test is one that was out before the first class began: the teachers' first
-- two each.
ALTER TABLE lesson ADD COLUMN media_id uuid, ADD COLUMN l int, ADD COLUMN j int;
UPDATE lesson SET media_id = CASE WHEN kind IN ('video', 'listening') THEN pg_temp.tid(created_at, 29, 10000 + course_n * 100 + pos) END,
                  l = CASE WHEN kind = 'flashcards' THEN owner_n + 1 + 8 * ((course_n + u) % 7) END,
                  j = CASE WHEN kind = 'test' THEN CASE WHEN owner_n = 0 THEN 1 + (course_n * 5 + u) % 14 ELSE owner_n + 7 * (u / 2 % 2) END END;

INSERT INTO app.media_assets (id, kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256,
                              uploaded_by, owner_id, created_at)
SELECT x.media_id, (CASE x.kind WHEN 'video' THEN 'video' ELSE 'audio' END)::app.media_kind,
       'media/volume/lesson-' || x.course_n || '-' || x.pos || CASE x.kind WHEN 'video' THEN '.mp4' ELSE '.mp3' END,
       CASE x.kind WHEN 'video' THEN 'video/mp4' ELSE 'audio/mpeg' END, 4000000, 240000,
       'unit-' || x.u || CASE x.kind WHEN 'video' THEN '.mp4' ELSE '.mp3' END,
       sha256(convert_to(x.media_id::text, 'UTF8')), x.owner_id, x.owner_id, x.created_at
  FROM lesson x WHERE x.media_id IS NOT NULL;

INSERT INTO app.course_lessons (id, unit_id, ordinal, kind, title, status, published_at, minutes, body, media_asset_id, media_asset_kind,
                                word_list_id, test_id, created_at, updated_at)
SELECT x.id, pg_temp.fid(27, x.course_n * 10 + x.u), x.o - 1, x.kind, 'Lesson ' || x.pos, 'published', x.created_at, 10 + x.pos % 4 * 5,
       CASE WHEN x.kind = 'reading' THEN jsonb_build_object('format', 'semantic_v1', 'blocks', (
         SELECT jsonb_agg(jsonb_build_object('type', 'paragraph', 'content', jsonb_build_array(jsonb_build_object('type', 'text', 'marks', '[]'::jsonb,
                  'text', 'Paragraph ' || b || '. The family moved to the village in the spring, and every morning they walked along the river to the market, where the farmers sold fruit, flowers and bread.'))) ORDER BY b)
           FROM generate_series(1, 8) AS b)) END,
       x.media_id, CASE x.kind WHEN 'video' THEN 'video' WHEN 'listening' THEN 'audio' END::app.media_kind,
       pg_temp.tid(t.created_at, 22, t.l), test.id, x.created_at, x.created_at
  FROM lesson x LEFT JOIN topic t ON t.l = x.l LEFT JOIN test ON test.j = x.j;

-- A class starts a course every three weeks, in the courses' order.
CREATE TEMP TABLE follow ON COMMIT DROP AS
SELECT c.c, c.id AS class_id, c.teacher_id, c.teacher_n, k.n AS course_n, k.id AS course_id, c.last_day, c.archived_at,
       c.first_day + 21 * ((k.n - 1) % 8) AS starts_on
  FROM cls c JOIN course k ON k.owner_n IN (0, c.teacher_n);

INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by, assigned_at)
SELECT f.course_id, f.class_id, f.starts_on, CASE WHEN f.course_n % 3 = 0 THEN 'unit_per_week' ELSE 'self_paced' END,
       f.teacher_id, pg_temp.vn(f.starts_on - 3, '10:00')
  FROM follow f;

-- How far each student went: the lessons nearest their own pace through the course, until
-- 50,000 that are not tests are done. Each is finished on its share of the time from the
-- course's start, or the student's own, to the end of their days.
CREATE TEMP TABLE done ON COMMIT DROP AS
WITH taking AS (
  SELECT DISTINCT ON (m.s, f.course_n) m.s, m.student_id, f.course_n, f.teacher_id, x.diligence,
         greatest(pg_temp.vn(f.starts_on, '16:00'), m.joined_at + interval '1 day') AS from_at,
         pg_temp.vn(least(x.to_day, (SELECT today FROM k) - 1), '16:00') AS to_at
    FROM mem m JOIN follow f ON f.c = m.c JOIN span x ON x.s = m.s
   ORDER BY m.s, f.course_n, f.archived_at IS NOT NULL, f.starts_on, f.c
), placed AS (
  SELECT t.*, l.id AS lesson_id, l.kind, l.pos, l.pos / 25.0 - 1.3 * t.diligence * pg_temp.r(t.s * 100 + t.course_n, 125) AS far,
         t.from_at + (t.to_at - t.from_at) * ((l.pos - 1 + pg_temp.r(t.s::bigint * 10000 + t.course_n * 100 + l.pos, 126)) / 25) AS at
    FROM taking t JOIN lesson l ON l.course_n = t.course_n
   WHERE t.to_at - t.from_at >= interval '35 days'
)
SELECT p.* FROM placed p
 WHERE (p.far, p.s, p.lesson_id) <= (SELECT x.far, x.s, x.lesson_id FROM placed x WHERE x.kind <> 'test'
                                      ORDER BY x.far, x.s, x.lesson_id OFFSET 49999 LIMIT 1);

INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at)
SELECT lesson_id, student_id, at FROM done WHERE kind <> 'test';

-- A test lesson is given as the product gives it: one assignment for each teacher whose
-- classes follow the course, opened with the first of them, on the version then out, closing
-- a year on and as often a year later as the course is still taken.
CREATE TEMP TABLE given ON COMMIT DROP AS
SELECT g.*, (row_number() OVER (ORDER BY g.lesson_id, g.teacher_id))::int + 10000 AS n, v.vid, v.id AS version_id, v.j AS test_j
  FROM (SELECT l.id AS lesson_id, l.j, f.teacher_id, f.course_n, pg_temp.vn(min(f.starts_on) - 3, '10:00') AS opens_at
          FROM lesson l JOIN follow f ON f.course_n = l.course_n WHERE l.kind = 'test'
         GROUP BY l.id, l.j, f.teacher_id, f.course_n) g
  CROSS JOIN LATERAL (SELECT v.vid, v.id, v.j FROM ver v WHERE v.j = g.j AND v.published_at <= g.opens_at ORDER BY v.v DESC LIMIT 1) v;
ALTER TABLE given ADD COLUMN id uuid;
UPDATE given SET id = pg_temp.tid(opens_at, 13, n);

INSERT INTO app.assignments (id, test_id, test_version_id, opens_at, closes_at, duration_minutes, max_attempts, created_by,
                             created_at, updated_at, published_at, course_lesson_id)
SELECT g.id, t.id, g.version_id, g.opens_at,
       g.opens_at + interval '365 days' * ceil(((SELECT today FROM k) + 30 - g.opens_at::date) / 365.0), 60, 1, g.teacher_id,
       g.opens_at, g.opens_at, g.opens_at, g.lesson_id
  FROM given g JOIN test t ON t.j = g.test_j;

INSERT INTO app.assignment_classes (assignment_id, class_id)
SELECT g.id, f.class_id FROM given g JOIN follow f ON f.course_n = g.course_n AND f.teacher_id = g.teacher_id;

-- Its papers are marked papers of the same version, handed in again under another name.
CREATE TEMP TABLE paper ON COMMIT DROP AS
WITH marked AS (
  SELECT a.vid, a.id, a.started_at, row_number() OVER (PARTITION BY a.vid ORDER BY a.n) - 1 AS rn, count(*) OVER (PARTITION BY a.vid) AS cnt
    FROM att a WHERE a.status = 'graded' AND a.focus = 0
)
SELECT d.s, d.student_id, d.at, g.id AS assignment_id, g.teacher_id, o.id AS copied_id, o.started_at AS copied_at,
       (row_number() OVER (ORDER BY d.at, d.s, d.lesson_id))::int + 100000 AS n
  FROM done d
  JOIN given g ON g.lesson_id = d.lesson_id AND g.teacher_id = d.teacher_id
  JOIN marked o ON o.vid = g.vid AND o.rn = floor(pg_temp.r(d.s * 100 + d.pos, 127) * o.cnt)
 WHERE d.kind = 'test';
ALTER TABLE paper ADD COLUMN id uuid;
UPDATE paper SET id = pg_temp.tid(at, 14, n);

INSERT INTO app.attempts
  (id, assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
   started_at, deadline_at, submitted_at, graded_at, score_earned, score_total, active_ms, active_reported_at)
SELECT p.id, p.assignment_id, a.test_version_id, p.student_id, 1, 'graded', pg_temp.fid(15, p.n), p.n, sha256(convert_to(p.id::text, 'UTF8')),
       p.at, p.at + interval '1 hour', p.at + (a.submitted_at - p.copied_at),
       least(p.at + (a.graded_at - p.copied_at), (SELECT now_at FROM k)), a.score_earned, a.score_total, a.active_ms,
       p.at + (a.submitted_at - p.copied_at)
  FROM paper p JOIN app.attempts a ON a.id = p.copied_id;

INSERT INTO app.attempt_answers
  (attempt_id, question_id, payload, requires_manual, auto_score, manual_score, grader_comment, graded_by, graded_at, updated_at)
SELECT p.id, x.question_id, x.payload, x.requires_manual, x.auto_score, x.manual_score, x.grader_comment,
       CASE WHEN x.graded_by IS NOT NULL THEN p.teacher_id END,
       CASE WHEN x.graded_at IS NOT NULL THEN least(p.at + (x.graded_at - p.copied_at), (SELECT now_at FROM k)) END,
       least(p.at + (x.updated_at - p.copied_at), (SELECT now_at FROM k))
  FROM paper p JOIN app.attempt_answers x ON x.attempt_id = p.copied_id;

-- Practice and lessons are activity too.
INSERT INTO app.user_activity_days (user_id, day)
SELECT student_id, day FROM practised WHERE day >= (SELECT today FROM k) - 364
UNION
SELECT student_id, (at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date FROM done WHERE (at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date >= (SELECT today FROM k) - 364
ON CONFLICT DO NOTHING;
UPDATE app.users u SET last_active_at = greatest(u.last_active_at, x.at)
  FROM (SELECT student_id, pg_temp.vn(max(day), '20:30') AS at FROM practised GROUP BY student_id) x
 WHERE u.id = x.student_id;

-- -------------------------------------------------------------------------------- checks
-- Refuse the seed when a count falls outside its band, or a row breaks a rule the product
-- keeps: attempts by members of a class the assignment reaches, scores that are the sum of
-- their answers, focus_loss_count as the leaving rule counts it, flags as the rule sets them,
-- marks as T-R8.6 takes them, every member tied to their teacher, words met through a class
-- and lessons finished in order.
CREATE FUNCTION pg_temp.band(label text, got numeric, lo numeric, hi numeric) RETURNS text
LANGUAGE plpgsql AS $$
BEGIN
  IF got IS NULL OR got < lo OR got > hi THEN
    RAISE EXCEPTION 'seed-volume: % is %, outside % to %', label, coalesce(got::text, 'NULL'), lo, hi;
  END IF;
  RETURN format('%s %s', label, got);
END;
$$;

CREATE FUNCTION pg_temp.none(label text, bad bigint) RETURNS text
LANGUAGE plpgsql AS $$
BEGIN
  IF bad <> 0 THEN
    RAISE EXCEPTION 'seed-volume: % : % row(s)', label, bad;
  END IF;
  RETURN NULL;
END;
$$;

DO $$
DECLARE
  attempts numeric := (SELECT count(*) FROM app.attempts a JOIN app.assignments g ON g.id = a.assignment_id WHERE g.course_lesson_id IS NULL);
  lines text[] := ARRAY[]::text[];
BEGIN
  lines := lines || pg_temp.band('admins', (SELECT count(*) FROM app.users u JOIN app.roles r ON r.id = u.role_id WHERE r.builtin_key = 'admin'), 1, 1);
  lines := lines || pg_temp.band('teachers', (SELECT count(*) FROM app.users u JOIN app.roles r ON r.id = u.role_id WHERE r.builtin_key = 'teacher'), 7, 7);
  lines := lines || pg_temp.band('students', (SELECT count(*) FROM app.users u JOIN app.roles r ON r.id = u.role_id WHERE r.builtin_key = 'student'), 400, 400);
  lines := lines || pg_temp.band('classes', (SELECT count(*) FROM app.classes), 24, 24);
  lines := lines || pg_temp.band('archived classes', (SELECT count(*) FROM app.classes WHERE archived_at IS NOT NULL), 12, 12);
  lines := lines || pg_temp.band('memberships', (SELECT count(*) FROM app.class_members), 560, 640);
  lines := lines || pg_temp.band('terms', (SELECT count(*) FROM app.terms), 9, 9);
  lines := lines || pg_temp.band('terms holding today',
    (SELECT count(*) FROM app.terms WHERE (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date BETWEEN starts_on AND ends_on), 1, 1);
  lines := lines || pg_temp.band('bank questions with level and skill',
    (SELECT count(*) FROM app.questions WHERE level IS NOT NULL AND skill IS NOT NULL AND deleted_at IS NULL), 600, 600);
  lines := lines || pg_temp.band('tests', (SELECT count(*) FROM app.tests WHERE status = 'published'), 60, 60);
  lines := lines || pg_temp.band('published versions', (SELECT count(*) FROM app.test_versions), 120, 120);
  lines := lines || pg_temp.band('assignments', (SELECT count(*) FROM app.assignments WHERE course_lesson_id IS NULL), 900, 900);
  lines := lines || pg_temp.band('% Test assignments',
    (SELECT round(100.0 * count(*) FILTER (WHERE gradebook_category = 'test') / count(*), 1) FROM app.assignments WHERE course_lesson_id IS NULL), 68, 72);
  lines := lines || pg_temp.band('gradebook weights in use', (SELECT count(DISTINCT gradebook_weight) FROM app.assignments), 4, 101);
  lines := lines || pg_temp.band('flexible assignments', (SELECT count(*) FROM app.assignments WHERE mode = 'flexible'), 80, 200);
  lines := lines || pg_temp.band('attempts', attempts, 23500, 24500);
  lines := lines || pg_temp.band('% waiting for grading',
    round(100 * (SELECT count(*) FROM app.attempts WHERE status IN ('submitted', 'timed_out') AND graded_at IS NULL) / attempts, 2), 4.5, 5.5);
  lines := lines || pg_temp.band('% voided', round(100 * (SELECT count(*) FROM app.attempts WHERE status = 'voided') / attempts, 2), 0.8, 1.2);
  lines := lines || pg_temp.band('% flagged', round(100 * (SELECT count(*) FROM app.attempts WHERE flagged) / attempts, 2), 2.7, 3.3);
  lines := lines || pg_temp.band('in progress', (SELECT count(*) FROM app.attempts WHERE status = 'in_progress'), 1, 200);
  lines := lines || pg_temp.band('answers', (SELECT count(*) FROM app.attempt_answers), 10 * attempts, 20 * attempts);
  lines := lines || pg_temp.band('integrity events', (SELECT count(*) FROM app.attempt_events), 950000, 1050000);
  lines := lines || pg_temp.band('sessions with a register',
    (SELECT count(*) FROM app.class_sessions s WHERE EXISTS (SELECT 1 FROM app.attendance_marks a WHERE a.session_id = s.id)), 2850, 3150);
  lines := lines || pg_temp.band('attendance marks', (SELECT count(*) FROM app.attendance_marks), 30000, 150000);
  lines := lines || pg_temp.band('activity days', (SELECT count(*) FROM app.user_activity_days), 30000, 150000);
  lines := lines || pg_temp.band('days with activity', (SELECT count(DISTINCT day) FROM app.user_activity_days), 360, 366);
  lines := lines || pg_temp.band('notifications', (SELECT count(*) FROM app.notifications), 49000, 51000);
  lines := lines || pg_temp.band('messages', (SELECT count(*) FROM app.messages), 19000, 21000);
  lines := lines || pg_temp.band('thread kinds', (SELECT count(DISTINCT kind) FROM app.conversations), 3, 3);
  lines := lines || pg_temp.band('word lists', (SELECT count(*) FROM app.word_lists), 60, 60);
  lines := lines || pg_temp.band('words', (SELECT count(*) FROM app.words), 3000, 3000);
  lines := lines || pg_temp.band('flashcard assignments', (SELECT count(*) FROM app.flashcard_assignments), 150, 200);
  lines := lines || pg_temp.band('word reviews', (SELECT count(*) FROM app.word_reviews), 120000, 120000);
  lines := lines || pg_temp.band('practice days', (SELECT count(*) FROM app.practice_days), 100000, 100000);
  lines := lines || pg_temp.band('courses', (SELECT count(*) FROM app.courses), 12, 12);
  lines := lines || pg_temp.band('units', (SELECT count(*) FROM app.course_units), 60, 60);
  lines := lines || pg_temp.band('lessons', (SELECT count(*) FROM app.course_lessons), 300, 300);
  lines := lines || pg_temp.band('course classes', (SELECT count(*) FROM app.course_classes), 200, 220);
  lines := lines || pg_temp.band('finished lessons', (SELECT count(*) FROM app.lesson_progress), 50000, 50000);
  lines := lines || pg_temp.band('papers of test lessons', (SELECT count(*) FROM app.attempts) - attempts, 3000, 9000);

  PERFORM pg_temp.none('attempt(s) by a student in no class the assignment reaches',
    (SELECT count(*) FROM app.attempts a
      WHERE NOT EXISTS (SELECT 1 FROM app.assignment_classes ac JOIN app.class_members m ON m.class_id = ac.class_id
                         WHERE ac.assignment_id = a.assignment_id AND m.user_id = a.student_id AND m.joined_at <= a.started_at)));
  PERFORM pg_temp.none('handed-in attempt(s) whose score is not the sum of their answers',
    (SELECT count(*) FROM app.attempts a
      WHERE a.status <> 'in_progress'
        AND (a.score_total IS DISTINCT FROM (SELECT v.total_points FROM app.test_versions v WHERE v.id = a.test_version_id)
             OR a.score_earned IS DISTINCT FROM (SELECT coalesce(sum(x.final_score), 0) FROM app.attempt_answers x WHERE x.attempt_id = a.id))));
  PERFORM pg_temp.none('graded attempt(s) with a hand-marked answer still unmarked',
    (SELECT count(*) FROM app.attempts a
      WHERE a.status IN ('graded', 'voided')
        AND EXISTS (SELECT 1 FROM app.attempt_answers x WHERE x.attempt_id = a.id AND x.requires_manual AND x.manual_score IS NULL)));
  PERFORM pg_temp.none('attempt(s) waiting for grading with nothing to mark',
    (SELECT count(*) FROM app.attempts a
      WHERE a.status IN ('submitted', 'timed_out')
        AND NOT EXISTS (SELECT 1 FROM app.attempt_answers x WHERE x.attempt_id = a.id AND x.requires_manual AND x.manual_score IS NULL)));
  PERFORM pg_temp.none('attempt(s) whose focus_loss_count is not their counted absences',
    (SELECT count(*) FROM app.attempts a
       JOIN app.assignments g ON g.id = a.assignment_id
       LEFT JOIN (SELECT e.attempt_id, count(*) AS n FROM app.attempt_events e
                   WHERE jsonb_typeof(e.meta->'awayMs') = 'number' AND (e.meta->>'awayMs')::numeric >= 3000
                   GROUP BY e.attempt_id) c ON c.attempt_id = a.id
      WHERE a.focus_loss_count <> coalesce(c.n, 0) OR g.integrity_min_away_ms <> 3000));
  PERFORM pg_temp.none('attempt(s) flagged other than by the leaving rule',
    (SELECT count(*) FROM app.attempts a JOIN app.assignments g ON g.id = a.assignment_id
      WHERE a.flagged <> CASE WHEN g.mode = 'flexible' THEN a.focus_loss_count > 0
                              ELSE g.integrity_max_focus_loss <> 0 AND a.focus_loss_count > greatest(0, g.integrity_max_focus_loss)
                                   AND g.integrity_on_limit_exceeded IN ('flag', 'auto_submit') END));
  PERFORM pg_temp.none('mark(s) T-R8.6 would refuse',
    (SELECT count(*) FROM app.attendance_marks a
       JOIN app.class_sessions r ON r.id = a.session_id
       JOIN app.classes c ON c.id = r.class_id
      WHERE r.starts_at > now() OR r.cancelled_at IS NOT NULL OR a.marked_by <> c.teacher_id OR a.marked_at < r.starts_at
         OR NOT EXISTS (SELECT 1 FROM app.class_members m WHERE m.class_id = r.class_id AND m.user_id = a.student_id)));
  PERFORM pg_temp.none('stored occurrence(s) on no date of their series',
    (SELECT count(*) FROM app.class_sessions r JOIN app.class_session_series s ON s.id = r.series_id
      WHERE extract(isodow FROM r.series_date) <> s.weekday OR r.series_date < s.starts_on OR r.series_date > s.ends_on
         OR r.starts_at <> (r.series_date + s.start_time) AT TIME ZONE s.time_zone));
  PERFORM pg_temp.none('member(s) not tied to their class''s teacher',
    (SELECT count(*) FROM app.class_members m JOIN app.classes c ON c.id = m.class_id
      WHERE NOT EXISTS (SELECT 1 FROM app.messaging_ties t WHERE t.staff_id = c.teacher_id AND t.student_id = m.user_id)));
  PERFORM pg_temp.none('assignment(s) closing on no day of a term (the Gradebook would not show them)',
    (SELECT count(*) FROM app.assignments a
      WHERE a.course_lesson_id IS NULL AND NOT EXISTS (SELECT 1 FROM app.terms t
                         WHERE (a.closes_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date BETWEEN t.starts_on AND t.ends_on)));
  PERFORM pg_temp.none('word(s) reviewed by a student in no class that has the list',
    (SELECT count(*) FROM app.word_reviews r JOIN app.words w ON w.id = r.word_id
      WHERE NOT EXISTS (SELECT 1 FROM app.flashcard_assignments f JOIN app.class_members m ON m.class_id = f.class_id
                         WHERE f.word_list_id = w.list_id AND m.user_id = r.student_id
                           AND greatest(f.assigned_at, m.joined_at) <= r.first_reviewed_at)));
  PERFORM pg_temp.none('word(s) last reviewed on a day without practice',
    (SELECT count(*) FROM app.word_reviews r
      WHERE r.last_reviewed_at > now()
         OR NOT EXISTS (SELECT 1 FROM app.practice_days d
                         WHERE d.student_id = r.student_id AND d.day = (r.last_reviewed_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date)));
  PERFORM pg_temp.none('published test lesson(s) not given to a teacher whose class has the course',
    (SELECT count(*) FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
       JOIN app.course_classes cc ON cc.course_id = u.course_id JOIN app.classes c ON c.id = cc.class_id
      WHERE l.kind = 'test' AND NOT EXISTS (
        SELECT 1 FROM app.assignments a JOIN app.assignment_classes ac ON ac.assignment_id = a.id
         WHERE a.course_lesson_id = l.id AND a.created_by = c.teacher_id AND ac.class_id = c.id AND a.closes_at > now())));
  PERFORM pg_temp.none('finished lesson(s) with the one before not finished',
    (WITH finished AS (
       SELECT student_id, lesson_id FROM app.lesson_progress
       UNION
       SELECT a.student_id, g.course_lesson_id FROM app.attempts a JOIN app.assignments g ON g.id = a.assignment_id WHERE g.course_lesson_id IS NOT NULL
     ), placed AS (
       SELECT l.id, lag(l.id) OVER (PARTITION BY u.course_id ORDER BY u.ordinal, l.ordinal) AS before
         FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id)
     SELECT count(*) FROM finished f JOIN placed p ON p.id = f.lesson_id
      WHERE p.before IS NOT NULL AND (f.student_id, p.before) NOT IN (SELECT student_id, lesson_id FROM finished)));
  PERFORM pg_temp.none('student(s) with an attempt who never signed in',
    (SELECT count(DISTINCT a.student_id) FROM app.attempts a JOIN app.users u ON u.id = a.student_id WHERE u.last_sign_in_at IS NULL));

  RAISE NOTICE 'seed-volume: %', array_to_string(lines, '; ');
END $$;

COMMIT;

-- Statistics for the planner, on the tables of schema app (a bare ANALYZE would warn about
-- the shared catalogs the migrate role cannot analyse).
DO $$
DECLARE
  t text;
BEGIN
  FOR t IN SELECT tablename FROM pg_tables WHERE schemaname = 'app' ORDER BY tablename LOOP
    EXECUTE format('ANALYZE app.%I', t);
  END LOOP;
END $$;
