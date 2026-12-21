-- Development seed, part fifteen: results for Insights (R9, T-R9.13), shaped like the Teacher
-- deck's GB_COLS, GB, repKpis, repTrend, repSkills and repWatch and the Student deck's GRADES.
--
-- Relies on 06 (giaovien@quizzivy.com, Trần Thị Lan, …000000000601), 08 (her four classes,
-- …0000008003NN, their members, …0000008001NN named and …0000008002NN fillers, her tests and
-- assignments, …0000008005NN and …0000008007NN) and 13 (Term 3, …000000001301, whose first day
-- every date here counts from). It adds no account, class or member, so no messaging tie.
--
-- The Gradebook of IELTS 6.5 Evening in Term 3 is GB_COLS, the six columns in the order of
-- their close (the deck draws Reading Mock before Writing T1; 08 closes Writing first):
--   Unit 1 Quiz              Test 10       new test, closes in the term's first week
--   Unit 2 Listening         Test 10       new test, closes in its second week
--   Vocabulary Quiz: Travel  Homework 20   08's test, version 1, closes in its sixth week
--   Writing Task 1 Practice  Test 15       08's assignment …800705 (closed), weight set here
--   Mid-term Reading Mock    Test 25       08's assignment …800706 (open), weight set here
--   Present Perfect vs Past  Homework 20   08's test, opened yesterday, closes in six days; its
--                                          score is withheld from students (Grades: "submitted")
-- so the header reads tests 60%, homework 40%. The deck's eight students hold GB's values
-- where a test allows them: Unit 1 Quiz and Unit 2 Listening (20 points, two hand-graded
-- answers) exactly, the two five-point 08 tests at the band GB's value falls in (60, 80 or
-- 100), Writing and Reading as 08 graded them, with 08's pending and in-progress cells. Two
-- cells differ from GB on purpose: Đặng Quốc Huy's earlier scores are higher (70, 66; GB's
-- own 55 and 49 would not give the "Average dropped 12 pts" GB's watch list shows him with),
-- and Phạm Thu Hà did the vocabulary quiz (GB's blank there would put her on the watch list
-- once 08's Reading Mock closes). Lê Hoàng Nam's first Unit 1 Quiz (95) is voided and his
-- retake (78) counts; Bùi Ngọc Mai's Unit 2 Listening is graded (80) beside a second attempt
-- waiting for grading.
--
-- The other classes, so "All classes" and every class tab of Reports have both periods:
--   Vocabulary check · Unit 1   new, Foundation A, TOEIC and Kids, closes in week one
--   Unit 3 · Grammar check      new, the same three classes, closes in week four
--   Unit 4 · Listening          08's test, TOEIC and Kids, closes in week eight
--
-- Two periods: with the first seed in the term's ninth week, Reports' "8 weeks" is weeks two
-- to nine and its previous period ends with week one. Week one and the days before it hold
-- the first period's results (the two first-week closes, and Quốc Huy's early Unit 2
-- Listening); weeks two to nine the second's, rising a little week by week.
--
-- The watch list, one student a reason, each meeting no other:
--   Đặng Quốc Huy    average dropped (68 to 56.1: Unit 1 Quiz and Unit 2 Listening before,
--                    08's Writing and the vocabulary quiz since)
--   Lê Hoàng Nam     3 flagged attempts in range (08's Reading Mock, Unit 2 Listening, the
--                    vocabulary quiz)
--   Ngô Thanh Tùng   missed Unit 2 Listening and the vocabulary quiz
--   Hoàng Đức Minh   has never signed in. 08 puts him in IELTS 6.5 Evening as well as Kids
--                    Starters B, where he would miss every closed assignment, so each one
--                    of his classes' assignments in the term gives him until the term's end
--                    (an override, "not given an account yet")
-- Every other student misses at most one assignment in range, has one flagged attempt at
-- most, and has fewer than two scores before the range or no drop of ten points. 08's open
-- assignments change that as they close: five days after the first seed its Present Perfect
-- (Foundation A, nobody's attempt) closes, and Thu Hà, in progress on the Reading Mock, then
-- has missed two, as she would in the product.
--
-- Signing in (DG-54, as 08 applies it): a student who took a test has signed in. Quốc Huy
-- (08 left him out, on a temporary password) and Đặng Gia Sơn (hocvien.kids.51, 08's
-- seventeenth student without an attempt) take this seed's tests, so each is given 08's
-- sign-in and activity on the days of their attempts; everyone with an attempt here gets an
-- activity day on its day. "Active students" is repKpis' "−3": Gia Sơn, Vũ Quang Uyên
-- (hocvien.foundation.25) and Đỗ Quang Dương (hocvien.toeic600.41), none with an attempt in
-- the last eight days, were last in the app nine days before the seed and not since, whatever
-- 09's activity gave them.
--
-- Nguyễn Gia Bảo's Grades (the Student deck's student, in Evening and Foundation A): Unit 1
-- Quiz 66, Unit 2 Listening 58, the vocabulary quiz 60, 08's Writing 55.6, Vocabulary check
-- 10 / 15, Unit 3 · Grammar check 8 / 10 and 08's Listening shown; the Reading Mock being
-- graded; Present Perfect withheld; skills grammar, vocabulary, writing and listening.
--
-- Dates are days of Term 3 in Asia/Ho_Chi_Minh, read from 13's stored row, except what must
-- follow 08's now()-relative rows (Present Perfect's window and attempts, Gia Sơn's last
-- attempt). Every close is a day of Term 3. Rows that exist are left as they are: a test, an
-- assignment, an attempt or an override is written once, and 08's two weights only while
-- still at the default (Test, 10). Fixed ids …00000150 + a kind + a number (pg_temp.sid);
-- the kinds are listed with the function. The whole file is one transaction.

BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM app.terms WHERE id = '01935000-0000-7000-8000-000000001301')
     OR NOT EXISTS (SELECT 1 FROM app.classes WHERE id = '01935000-0000-7000-8000-000000800301') THEN
    RAISE EXCEPTION 'seed 15: Term 3 (13) or Lan''s classes (08) are missing; apply every seed in order';
  END IF;
END $$;

-- Kinds: 1 tests, 2 versions, 3 draft sections, 4 bank questions, 5 draft members, 6 frozen
-- sections, 7 frozen questions, 8 assignments; 0x20 + test bank options and 0x30 + test frozen
-- options (n = question * 4 + option); 0x40 + assignment first attempts and 0x60 + assignment
-- second attempts, 0x80 and 0xa0 + assignment their sessions (n = the student's code below).
CREATE FUNCTION pg_temp.sid(kind int, n int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT ('01935000-0000-7000-8000-00000150' || lpad(to_hex(kind), 2, '0') || lpad(to_hex(n), 2, '0'))::uuid
$$;

CREATE FUNCTION pg_temp.lan() RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$ SELECT '01935000-0000-7000-8000-000000000601'::uuid $$;

-- 08's ids: classes, tests and assignments by number.
CREATE FUNCTION pg_temp.s08(kind int, n int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT ('01935000-0000-7000-8000-00000080' || lpad(to_hex(kind), 2, '0') || lpad(to_hex(n), 2, '0'))::uuid
$$;

-- A student's code: 08's named student n is n (1 to 10), its filler n is 16 + n (17 to 75).
CREATE FUNCTION pg_temp.stu(code int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE WHEN code <= 16 THEN pg_temp.s08(1, code) ELSE pg_temp.s08(2, code - 16) END
$$;

-- Day d of Term 3 (0 is its first Monday) at hm, in the centre's zone.
CREATE FUNCTION pg_temp.on_day(d int, hm text) RETURNS timestamptz
LANGUAGE sql STABLE AS $$
  SELECT ((t.starts_on + d) + hm::time) AT TIME ZONE 'Asia/Ho_Chi_Minh'
    FROM app.terms t WHERE t.id = '01935000-0000-7000-8000-000000001301'
$$;

-- --------------------------------------------------------------------- tests
-- Four tests Lan wrote before the term, published once, the draft as published.
CREATE TEMP TABLE new_tests (n int PRIMARY KEY) ON COMMIT DROP;

WITH written AS (
  INSERT INTO app.tests (id, title, description, status, current_version, last_published_version,
                         created_by, owner_id, created_at, updated_at)
  SELECT pg_temp.sid(1, v.n), v.title, v.description, 'published', 1, 1, pg_temp.lan(), pg_temp.lan(),
         pg_temp.on_day(-75, '20:00'), pg_temp.on_day(-70, '20:00')
    FROM (VALUES
      (1, 'Unit 1 Quiz',                'Ngữ pháp, từ vựng và hai câu viết ngắn của Unit 1.'),
      (2, 'Unit 2 Listening',           'Hai bài nghe: một chuyến tham quan và một cuộc gọi đặt khóa học.'),
      (3, 'Vocabulary check · Unit 1',  'Kiểm tra từ vựng Unit 1 cho các lớp nền tảng.'),
      (4, 'Unit 3 · Grammar check',     'Quá khứ đơn, hiện tại hoàn thành, so sánh nhất và câu điều kiện.')
    ) AS v(n, title, description)
  ON CONFLICT (id) DO NOTHING
  RETURNING id
)
INSERT INTO new_tests SELECT get_byte(decode(substr(replace(id::text, '-', ''), 31, 2), 'hex'), 0) FROM written;

-- The questions: test, number, section, type, skill, points, prompt, options (single choice),
-- the right one (1-based), a sample answer (short answer).
CREATE TEMP TABLE spec (t int, q int, sec int, type text, skill text, points numeric, prompt text,
                        opts text[], correct int, sample text) ON COMMIT DROP;
INSERT INTO spec VALUES
  (1, 1, 0, 'single_choice', 'grammar', 1, 'She ___ in Da Nang since 2019.', '{has lived,lives,lived,is living}', 1, NULL),
  (1, 2, 0, 'single_choice', 'grammar', 1, 'By the time we arrived, the film ___.', '{started,had started,has started,was starting}', 2, NULL),
  (1, 3, 0, 'single_choice', 'grammar', 1, 'If I ___ more free time, I would learn the guitar.', '{have,will have,had,would have}', 3, NULL),
  (1, 4, 0, 'single_choice', 'grammar', 1, 'Neither the teacher nor the students ___ ready for the fire drill.', '{was,were,is,has been}', 2, NULL),
  (1, 5, 0, 'single_choice', 'vocabulary', 1, 'Choose the word closest in meaning to "reluctant".', '{eager,curious,unwilling,careless}', 3, NULL),
  (1, 6, 0, 'single_choice', 'vocabulary', 1, 'The council plans to ___ the old market and build a car park.', '{demolish,demonstrate,deliver,deny}', 1, NULL),
  (1, 7, 0, 'single_choice', 'vocabulary', 1, 'Someone who travels to work every day is a ___.', '{tourist,commuter,passenger,pilot}', 2, NULL),
  (1, 8, 0, 'single_choice', 'vocabulary', 1, 'Which word completes the phrase "make a ___"?', '{homework,photo,research,decision}', 4, NULL),
  (1, 9, 1, 'short_answer', 'writing', 6, 'Write two sentences about a change in your neighbourhood. Use the present perfect.', NULL, NULL,
     'A new park has opened near my house. Two cafés on my street have closed since last year.'),
  (1, 10, 1, 'short_answer', 'writing', 6, 'Describe your journey to class in three or four sentences.', NULL, NULL,
     'I usually take the number 8 bus. It takes about twenty minutes. When it rains, my father drives me.'),
  (2, 1, 0, 'single_choice', 'listening', 1, 'Where does the tour begin?', '{At the museum,At the bus station,At the main square,At the river}', 3, NULL),
  (2, 2, 0, 'single_choice', 'listening', 1, 'How long does the walking tour last?', '{45 minutes,An hour and a half,Two hours,Three hours}', 2, NULL),
  (2, 3, 0, 'single_choice', 'listening', 1, 'What does the guide say about the old bridge?', '{It is closed to cars.,It was rebuilt last year.,It is the oldest in the country.,It is being repaired.}', 1, NULL),
  (2, 4, 0, 'single_choice', 'listening', 1, 'Which building can visitors not go inside today?', '{The library,The theatre,The town hall,The cathedral}', 3, NULL),
  (2, 5, 0, 'single_choice', 'listening', 1, 'What should visitors bring?', '{An umbrella,Comfortable shoes,A student card,Some cash}', 2, NULL),
  (2, 6, 1, 'single_choice', 'listening', 1, 'Which course does the student choose?', '{Evening conversation,Weekend writing,Business English,Exam preparation}', 4, NULL),
  (2, 7, 1, 'single_choice', 'listening', 1, 'When does the course start?', '{3 March,13 March,30 March,3 May}', 2, NULL),
  (2, 8, 1, 'single_choice', 'listening', 1, 'How will the student pay?', '{In cash,By bank transfer,By credit card,In two parts}', 2, NULL),
  (2, 9, 1, 'short_answer', 'listening', 6, 'Write the two things the student must bring on the first day.', NULL, NULL,
     'A passport photo and the result of the placement test.'),
  (2, 10, 1, 'short_answer', 'listening', 6, 'Write the address of the school and how the student will get there.', NULL, NULL,
     '24 Lý Thường Kiệt Street, by the number 5 bus.'),
  (3, 1, 0, 'single_choice', 'vocabulary', 1, 'We can ___ energy by turning off the lights we are not using.', '{spend,save,hold,waste}', 2, NULL),
  (3, 2, 0, 'single_choice', 'vocabulary', 1, 'The ___ in the city centre is terrible at rush hour.', '{travel,trip,traffic,journey}', 3, NULL),
  (3, 3, 0, 'single_choice', 'vocabulary', 1, 'She lives in a small flat on the third ___.', '{floor,ground,level,stair}', 1, NULL),
  (3, 4, 0, 'single_choice', 'vocabulary', 1, 'This jacket is too expensive. Do you have anything ___?', '{poorer,lower,fewer,cheaper}', 4, NULL),
  (3, 5, 0, 'single_choice', 'vocabulary', 1, 'I''m ___ in learning more about photography.', '{interesting,interested,interest,interests}', 2, NULL),
  (3, 6, 0, 'single_choice', 'vocabulary', 1, 'Please ___ the form and give it to the receptionist.', '{fill in,fill up,full in,fill on}', 1, NULL),
  (3, 7, 0, 'single_choice', 'vocabulary', 1, 'The opposite of "crowded" is ___.', '{busy,empty,noisy,full}', 2, NULL),
  (3, 8, 0, 'single_choice', 'vocabulary', 1, 'He couldn''t find his keys. He had ___ them at the office.', '{forgotten,left,lost,missed}', 2, NULL),
  (3, 9, 0, 'single_choice', 'vocabulary', 1, 'Our teacher gave us a lot of useful ___.', '{advices,advice,advise,advising}', 2, NULL),
  (3, 10, 0, 'short_answer', 'vocabulary', 6, 'Write three sentences about your hometown. Use at least three words from Unit 1.', NULL, NULL,
     'My hometown is quiet, but the traffic is heavy in the morning. We live on the second floor of an old building. People there save energy by riding bicycles.'),
  (4, 1, 0, 'single_choice', 'grammar', 1, 'I ___ to the cinema last weekend.', '{go,went,have gone,was go}', 2, NULL),
  (4, 2, 0, 'single_choice', 'grammar', 1, '___ you ever eaten durian?', '{Have,Did,Were,Do}', 1, NULL),
  (4, 3, 0, 'single_choice', 'grammar', 1, 'They ___ football when it started to rain.', '{played,have played,were playing,play}', 3, NULL),
  (4, 4, 0, 'single_choice', 'grammar', 1, 'This is the ___ book I have ever read.', '{more interesting,much interesting,interestingest,most interesting}', 4, NULL),
  (4, 5, 0, 'single_choice', 'grammar', 1, 'We have lived here ___ ten years.', '{for,since,during,from}', 1, NULL),
  (4, 6, 0, 'single_choice', 'grammar', 1, 'If it rains tomorrow, we ___ at home.', '{stay,will stay,would stay,stayed}', 2, NULL),
  (4, 7, 0, 'short_answer', 'grammar', 4, 'Rewrite each sentence so it means the same. (a) I started learning English three years ago. → I have … (b) It''s the first time I''ve been to Hà Nội. → I have never …', NULL, NULL,
     'I have learnt English for three years. I have never been to Hà Nội before.');

CREATE TEMP TABLE sections (t int, sec int, title text, instructions text, level text) ON COMMIT DROP;
INSERT INTO sections VALUES
  (1, 0, 'Grammar and vocabulary', 'Choose the best answer.', 'b1'),
  (1, 1, 'Writing', 'Write full sentences. Each answer is marked by your teacher.', 'b1'),
  (2, 0, 'Part 1 · A tour of the town', 'You will hear a guide talking to visitors. The recording is played twice in class.', 'b1'),
  (2, 1, 'Part 2 · Booking a course', 'You will hear a student phoning a language school.', 'b1'),
  (3, 0, 'Words in context', 'Choose the best word for each sentence, then write about your hometown.', 'a2'),
  (4, 0, 'Choose the correct form', 'Choose the correct form, then rewrite the two sentences.', 'a2');

INSERT INTO app.questions (id, type, prompt, points, sample_answer, tags, created_by, owner_id, created_at, updated_at, level, skill)
SELECT pg_temp.sid(4, s.t * 16 + s.q), s.type::app.question_type, s.prompt, s.points, s.sample,
       ARRAY[CASE s.t WHEN 1 THEN 'unit-1' WHEN 2 THEN 'unit-2' WHEN 3 THEN 'unit-1' ELSE 'unit-3' END, s.skill],
       pg_temp.lan(), pg_temp.lan(), pg_temp.on_day(-75, '20:00'), pg_temp.on_day(-75, '20:00'), x.level, s.skill
  FROM spec s JOIN sections x ON x.t = s.t AND x.sec = s.sec
 WHERE s.t IN (SELECT n FROM new_tests);

INSERT INTO app.question_options (id, question_id, ordinal, text, is_correct)
SELECT pg_temp.sid(32 + s.t, s.q * 4 + o.i::int - 1), pg_temp.sid(4, s.t * 16 + s.q), o.i::int - 1, o.text, o.i = s.correct
  FROM spec s CROSS JOIN LATERAL unnest(s.opts) WITH ORDINALITY AS o(text, i)
 WHERE s.t IN (SELECT n FROM new_tests);

INSERT INTO app.test_sections (id, test_id, ordinal, title, instructions)
SELECT pg_temp.sid(3, x.t * 2 + x.sec), pg_temp.sid(1, x.t), x.sec, x.title, x.instructions
  FROM sections x WHERE x.t IN (SELECT n FROM new_tests);

INSERT INTO app.test_section_questions (id, test_section_id, ordinal, question_id)
SELECT pg_temp.sid(5, s.t * 16 + s.q), pg_temp.sid(3, s.t * 2 + s.sec),
       (row_number() OVER (PARTITION BY s.t, s.sec ORDER BY s.q) - 1)::int, pg_temp.sid(4, s.t * 16 + s.q)
  FROM spec s WHERE s.t IN (SELECT n FROM new_tests);

-- Version 1, as publish freezes it: the draft's sections, questions and options.
INSERT INTO app.test_versions (id, test_id, version, total_points, published_at, published_by, delivery_version, change_note)
SELECT pg_temp.sid(2, s.t), pg_temp.sid(1, s.t), 1, sum(s.points), pg_temp.on_day(-70, '20:00'), pg_temp.lan(),
       'group_v1', 'Bản đầu tiên.'
  FROM spec s WHERE s.t IN (SELECT n FROM new_tests) GROUP BY s.t;

INSERT INTO app.test_version_sections (id, test_version_id, ordinal, title, instructions)
SELECT pg_temp.sid(6, x.t * 2 + x.sec), pg_temp.sid(2, x.t), x.sec, x.title, x.instructions
  FROM sections x WHERE x.t IN (SELECT n FROM new_tests);

INSERT INTO app.test_version_questions (id, test_version_section_id, ordinal, source_question_id, type, prompt, points,
                                        sample_answer, level, skill)
SELECT pg_temp.sid(7, s.t * 16 + s.q), pg_temp.sid(6, s.t * 2 + s.sec),
       (row_number() OVER (PARTITION BY s.t, s.sec ORDER BY s.q) - 1)::int, pg_temp.sid(4, s.t * 16 + s.q),
       s.type::app.question_type, s.prompt, s.points, s.sample, x.level, s.skill
  FROM spec s JOIN sections x ON x.t = s.t AND x.sec = s.sec
 WHERE s.t IN (SELECT n FROM new_tests);

INSERT INTO app.test_version_options (id, test_version_question_id, ordinal, text, is_correct)
SELECT pg_temp.sid(48 + s.t, s.q * 4 + o.i::int - 1), pg_temp.sid(7, s.t * 16 + s.q), o.i::int - 1, o.text, o.i = s.correct
  FROM spec s CROSS JOIN LATERAL unnest(s.opts) WITH ORDINALITY AS o(text, i)
 WHERE s.t IN (SELECT n FROM new_tests);

-- --------------------------------------------------------------- assignments
-- n, the test and version (this seed's, or 08's by its version id), the classes, the window,
-- the time limit, attempts, the gradebook category and weight, whether the score shows.
INSERT INTO app.assignments
  (id, test_id, test_version_id, opens_at, closes_at, duration_minutes, max_attempts,
   review_show_score, review_show_correct_answers, review_show_explanations, review_release,
   integrity_require_fullscreen, integrity_max_focus_loss, integrity_on_limit_exceeded,
   created_by, created_at, published_at, gradebook_category, gradebook_weight)
SELECT pg_temp.sid(8, v.n), v.test_id, v.version_id, v.opens, v.closes, v.minutes, v.attempts,
       v.shows, v.shows, v.shows, 'on_submit', v.fullscreen, CASE WHEN v.fullscreen THEN 2 ELSE 0 END, 'flag',
       pg_temp.lan(), v.opens - interval '2 hours', v.opens - interval '2 hours', v.category, v.weight
  FROM (VALUES
    -- IELTS 6.5 Evening
    (1, pg_temp.sid(1, 1), pg_temp.sid(2, 1), pg_temp.on_day(-12, '08:00'), pg_temp.on_day(2, '21:00'), 30, 2, true, true, 'test', 10),
    (2, pg_temp.sid(1, 2), pg_temp.sid(2, 2), pg_temp.on_day(-2, '08:00'), pg_temp.on_day(10, '21:00'), 30, 2, true, true, 'test', 10),
    (3, pg_temp.s08(5, 3), (SELECT id FROM app.test_versions WHERE test_id = pg_temp.s08(5, 3) AND version = 1),
        pg_temp.on_day(29, '08:00'), pg_temp.on_day(40, '21:00'), 20, 1, true, false, 'homework', 20),
    (4, pg_temp.s08(5, 4), (SELECT id FROM app.test_versions WHERE test_id = pg_temp.s08(5, 4) AND version = 1),
        now() - interval '20 hours', now() + interval '6 days', 20, 1, false, false, 'homework', 20),
    -- IELTS Foundation A, TOEIC 600 Weekend and Kids Starters B
    (5, pg_temp.sid(1, 3), pg_temp.sid(2, 3), pg_temp.on_day(-11, '08:00'), pg_temp.on_day(3, '21:00'), 25, 1, true, false, 'homework', 15),
    (6, pg_temp.sid(1, 4), pg_temp.sid(2, 4), pg_temp.on_day(9, '08:00'), pg_temp.on_day(27, '21:00'), 20, 1, true, false, 'test', 20),
    -- TOEIC 600 Weekend and Kids Starters B
    (7, pg_temp.s08(5, 2), (SELECT id FROM app.test_versions WHERE test_id = pg_temp.s08(5, 2) AND version = 1),
        pg_temp.on_day(43, '08:00'), pg_temp.on_day(54, '21:00'), 30, 1, true, false, 'test', 25)
  ) AS v(n, test_id, version_id, opens, closes, minutes, attempts, shows, fullscreen, category, weight)
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.assignment_classes (assignment_id, class_id)
SELECT pg_temp.sid(8, v.n), pg_temp.s08(3, v.class_n)
  FROM (VALUES (1, 1), (2, 1), (3, 1), (4, 1), (5, 2), (5, 3), (5, 4), (6, 2), (6, 3), (6, 4), (7, 3), (7, 4)) AS v(n, class_n)
ON CONFLICT DO NOTHING;

-- 08's Writing and Reading Mock are the deck's Writing T1 (Test 15) and Reading Mock (Test 25).
UPDATE app.assignments a
   SET gradebook_weight = v.weight
  FROM (VALUES (5, 15), (1, 25)) AS v(n, weight)
 WHERE a.id = pg_temp.s08(7, v.n) AND a.gradebook_category = 'test' AND a.gradebook_weight = 10;

-- Hoàng Đức Minh has no account yet: every assignment of his classes in the term waits for him
-- until its last day, so none is missed and "Has never signed in" is his one reason.
INSERT INTO app.assignment_student_overrides (assignment_id, student_id, closes_at, reason, created_by, created_at)
SELECT a.id, pg_temp.stu(6), (t.ends_on + time '21:00') AT TIME ZONE 'Asia/Ho_Chi_Minh',
       'Chưa nhận được tài khoản; gia hạn đến hết học kỳ.', pg_temp.lan(), least(a.opens_at, now())
  FROM app.assignments a
  CROSS JOIN app.terms t
 WHERE t.id = '01935000-0000-7000-8000-000000001301'
   AND a.id IN (pg_temp.sid(8, 1), pg_temp.sid(8, 2), pg_temp.sid(8, 3), pg_temp.sid(8, 4), pg_temp.sid(8, 5),
                pg_temp.sid(8, 6), pg_temp.sid(8, 7), pg_temp.s08(7, 1), pg_temp.s08(7, 3))
ON CONFLICT DO NOTHING;

-- ------------------------------------------------------------------ attempts
-- put_attempt writes one attempt of the student with code `code` at `pct` percent of the
-- version's points, handed in at `submitted` after `minutes`. Right answers are taken in
-- order on the automatically marked questions up to their share of the target, the rest of
-- the target goes to the hand-marked answers (two decimals, as the grading form takes them),
-- so a test with hand-marked answers reaches pct exactly and one without reaches the nearest
-- score at or below it. outcome is graded, pending (handed in, hand-marked answers waiting)
-- or voided (graded, then voided with void_reason). The score is the sum of the answers, as
-- submit and grading leave it.
CREATE TEMP TABLE plan (question_id uuid, type text, points numeric, manual boolean, ordinal int,
                        is_right boolean, score numeric, sample text) ON COMMIT DROP;

CREATE FUNCTION pg_temp.put_attempt(asg_n int, code int, no int, outcome text, pct numeric, submitted timestamptz,
                                    minutes int, flagged boolean, note text, void_reason text)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  aid uuid := pg_temp.sid(CASE WHEN no = 1 THEN 64 ELSE 96 END + asg_n, code);
  session uuid := pg_temp.sid(CASE WHEN no = 1 THEN 128 ELSE 160 END + asg_n, code);
  student uuid := pg_temp.stu(code);
  asg record;
  started timestamptz := submitted - minutes * interval '1 minute';
  graded timestamptz;
  target numeric;
  auto_total numeric;
  manual_total numeric;
  earned numeric := 0;
  left_over numeric;
  q record;
BEGIN
  IF EXISTS (SELECT 1 FROM app.attempts WHERE id = aid) THEN
    RETURN;
  END IF;
  SELECT a.test_version_id, a.duration_minutes, v.total_points INTO asg
    FROM app.assignments a JOIN app.test_versions v ON v.id = a.test_version_id
   WHERE a.id = pg_temp.sid(8, asg_n);

  TRUNCATE plan;
  INSERT INTO plan
  SELECT f.id, f.type::text, f.points, f.type IN ('short_answer', 'essay'),
         row_number() OVER (ORDER BY s.ordinal, f.ordinal)::int, false, NULL, f.sample_answer
    FROM app.test_version_questions f
    JOIN app.test_version_sections s ON s.id = f.test_version_section_id
   WHERE s.test_version_id = asg.test_version_id;

  target := round(asg.total_points * pct / 100, 2);
  SELECT coalesce(sum(points) FILTER (WHERE NOT manual), 0), coalesce(sum(points) FILTER (WHERE manual), 0)
    INTO auto_total, manual_total FROM plan;

  -- Automatically marked answers: first up to their share of the target, then as many more
  -- as the hand-marked answers cannot make up.
  FOR q IN SELECT * FROM plan WHERE NOT manual ORDER BY ordinal LOOP
    IF earned + q.points <= target * auto_total / asg.total_points + 0.001 THEN
      UPDATE plan SET is_right = true, score = q.points WHERE question_id = q.question_id;
      earned := earned + q.points;
    END IF;
  END LOOP;
  FOR q IN SELECT * FROM plan WHERE NOT manual AND NOT is_right ORDER BY ordinal LOOP
    IF target - earned > manual_total + 0.001 AND earned + q.points <= target + 0.001 THEN
      UPDATE plan SET is_right = true, score = q.points WHERE question_id = q.question_id;
      earned := earned + q.points;
    END IF;
  END LOOP;
  UPDATE plan SET score = 0 WHERE NOT manual AND score IS NULL;

  -- Hand-marked answers share what is left, in proportion to their points.
  left_over := least(greatest(target - earned, 0), manual_total);
  FOR q IN SELECT * FROM plan WHERE manual ORDER BY ordinal LOOP
    UPDATE plan
       SET score = least(q.points, round(left_over * q.points / manual_total, 2)),
           is_right = left_over * q.points / manual_total >= q.points / 2
     WHERE question_id = q.question_id;
  END LOOP;
  IF manual_total > 0 THEN
    UPDATE plan SET score = score + (left_over - (SELECT sum(score) FROM plan WHERE manual))
     WHERE question_id = (SELECT question_id FROM plan WHERE manual ORDER BY ordinal DESC LIMIT 1)
       AND score + (left_over - (SELECT sum(score) FROM plan WHERE manual)) BETWEEN 0 AND points;
  END IF;

  graded := CASE WHEN outcome = 'pending' THEN NULL
                 WHEN manual_total > 0 THEN least(submitted + interval '20 hours', now())
                 ELSE submitted END;

  INSERT INTO app.attempts
    (id, assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
     started_at, deadline_at, submitted_at, graded_at, flagged, focus_loss_count, score_total, teacher_note, void_reason)
  VALUES (aid, pg_temp.sid(8, asg_n), asg.test_version_id, student, no,
          CASE outcome WHEN 'pending' THEN 'submitted' WHEN 'voided' THEN 'voided' ELSE 'graded' END::app.attempt_status,
          session, abs(hashtext(aid::text)), sha256('dev-seed-beacon'::bytea),
          started, started + asg.duration_minutes * interval '1 minute', submitted, graded, flagged,
          CASE WHEN flagged THEN 3 ELSE 0 END, asg.total_points, note, void_reason);

  INSERT INTO app.attempt_answers
    (attempt_id, question_id, payload, requires_manual, auto_score, manual_score, grader_comment, graded_by, graded_at, updated_at)
  SELECT aid, p.question_id,
         CASE p.type
           WHEN 'short_answer' THEN jsonb_build_object('type', 'text', 'value',
             CASE WHEN p.is_right THEN coalesce(p.sample, 'I think the answer is in the second part.') ELSE 'I am not sure.' END)
           WHEN 'fill_blank' THEN jsonb_build_object('type', 'fill_blank', 'values', (
             SELECT jsonb_object_agg(b.id::text, CASE WHEN p.is_right THEN (SELECT min(x.answer) FROM app.test_version_blank_answers x WHERE x.test_version_blank_id = b.id) ELSE 'banana' END)
               FROM app.test_version_blanks b WHERE b.test_version_question_id = p.question_id))
           ELSE jsonb_build_object('type', 'choice', 'optionIds', (
             SELECT coalesce(jsonb_agg(o.id::text ORDER BY o.ordinal), '[]'::jsonb)
               FROM app.test_version_options o
              WHERE o.test_version_question_id = p.question_id
                AND CASE WHEN p.is_right THEN o.is_correct
                         ELSE o.ordinal = (SELECT min(w.ordinal) FROM app.test_version_options w
                                            WHERE w.test_version_question_id = p.question_id AND NOT w.is_correct) END))
         END,
         p.manual,
         CASE WHEN NOT p.manual THEN p.score END,
         CASE WHEN p.manual AND outcome <> 'pending' THEN p.score END,
         CASE WHEN p.manual AND outcome <> 'pending' THEN
           CASE WHEN p.score >= p.points * 0.8 THEN 'Đúng ý, câu rõ ràng.'
                WHEN p.score >= p.points * 0.5 THEN 'Ý đúng nhưng còn lỗi ngữ pháp.'
                ELSE 'Chưa trả lời đúng yêu cầu; xem lại bài.' END END,
         CASE WHEN p.manual AND outcome <> 'pending' THEN pg_temp.lan() END,
         CASE WHEN p.manual AND outcome <> 'pending' THEN graded END,
         coalesce(graded, submitted)
    FROM plan p;

  UPDATE app.attempts
     SET score_earned = (SELECT coalesce(sum(final_score), 0) FROM app.attempt_answers WHERE attempt_id = aid)
   WHERE id = aid;

  IF flagged THEN
    INSERT INTO app.attempt_events (attempt_id, session_id, kind, occurred_at, received_at, client_seq)
    SELECT aid, session, e.kind, started + e.at, started + e.at, e.seq
      FROM (VALUES
        (0, 'fullscreen_exit',  interval '4 minutes'),
        (1, 'fullscreen_enter', interval '4 minutes 20 seconds'),
        (2, 'tab_hidden',       interval '9 minutes'),
        (3, 'tab_visible',      interval '9 minutes 40 seconds'),
        (4, 'fullscreen_exit',  interval '13 minutes'),
        (5, 'fullscreen_enter', interval '13 minutes 15 seconds')
      ) AS e(seq, kind, at)
     WHERE started + e.at < submitted;
  END IF;
END;
$$;

-- What each student handed in: the assignment, the student's code, the attempt, the outcome,
-- the percent and when. The deck's students are written out; the fillers follow from a mark
-- of their own, a little noise and a drift of a point every five days over the term, and
-- each misses at most one assignment in range.
CREATE TEMP TABLE results (asg int, code int, no int, outcome text, pct numeric, at timestamptz, minutes int,
                           flagged boolean, note text, void_reason text) ON COMMIT DROP;

INSERT INTO results
SELECT v.asg, v.code, v.no, v.outcome, v.pct, pg_temp.on_day(v.d, v.hm), v.minutes, v.flagged, v.note, v.void_reason
  FROM (VALUES
    -- Unit 1 Quiz (Evening, closes day 2)
    (1, 1, 1, 'graded', 92, -6, '19:40', 24, false, 'Rất tốt; chú ý mạo từ trong câu viết.', NULL),
    (1, 2, 1, 'voided', 95, -8, '20:15', 18, true, NULL, 'Dùng điện thoại trong giờ kiểm tra; cho làm lại.'),
    (1, 2, 2, 'graded', 78, 1, '19:30', 27, false, NULL, NULL),
    (1, 3, 1, 'graded', 81, -5, '18:50', 26, false, NULL, NULL),
    (1, 4, 1, 'graded', 66, -4, '20:05', 29, false, 'Phần viết còn thiếu thì hiện tại hoàn thành.', NULL),
    (1, 5, 1, 'graded', 88, -7, '19:10', 22, false, NULL, NULL),
    (1, 7, 1, 'graded', 70, -3, '20:30', 28, false, NULL, NULL),
    (1, 8, 1, 'graded', 95, -9, '18:20', 21, false, NULL, NULL),
    (1, 9, 1, 'graded', 74, -2, '19:55', 25, false, NULL, NULL),
    (1, 10, 1, 'graded', 62, 1, '20:40', 30, false, NULL, NULL),
    -- Unit 2 Listening (Evening, closes day 10; Quốc Huy hands it in in the first week)
    (2, 1, 1, 'graded', 85, 8, '19:20', 23, false, NULL, NULL),
    (2, 2, 1, 'graded', 64, 8, '20:10', 27, true, NULL, NULL),
    (2, 3, 1, 'graded', 77, 9, '19:05', 25, false, NULL, NULL),
    (2, 4, 1, 'graded', 58, 7, '20:25', 29, false, 'Nghe lại phần 2, chú ý ngày tháng và con số.', NULL),
    (2, 5, 1, 'graded', 90, 8, '18:45', 21, false, NULL, NULL),
    (2, 7, 1, 'graded', 66, 1, '19:50', 28, false, NULL, NULL),
    (2, 8, 1, 'graded', 92, 7, '18:30', 20, false, NULL, NULL),
    (2, 9, 1, 'graded', 80, 7, '19:35', 26, false, 'Lần hai có phần viết, cô chấm trong tuần.', NULL),
    (2, 9, 2, 'pending', 88, 9, '20:00', 24, false, NULL, NULL),
    -- Vocabulary Quiz: Travel (Evening, closes day 40; five points, so 60, 80 or 100)
    (3, 1, 1, 'graded', 80, 31, '19:15', 12, false, NULL, NULL),
    (3, 2, 1, 'graded', 60, 33, '20:20', 15, true, NULL, NULL),
    (3, 3, 1, 'graded', 60, 38, '19:45', 14, false, NULL, NULL),
    (3, 4, 1, 'graded', 60, 36, '20:35', 16, false, NULL, NULL),
    (3, 5, 1, 'graded', 80, 30, '18:55', 11, false, NULL, NULL),
    (3, 7, 1, 'graded', 40, 39, '20:50', 17, false, NULL, NULL),
    (3, 8, 1, 'graded', 100, 30, '18:40', 10, false, NULL, NULL),
    (3, 9, 1, 'graded', 60, 35, '19:25', 13, false, NULL, NULL),
    -- Vocabulary check · Unit 1 (Foundation A, TOEIC, Kids; closes day 3)
    (5, 3, 1, 'graded', 80, -2, '19:10', 18, false, NULL, NULL),
    (5, 4, 1, 'graded', 66.67, -1, '20:00', 21, false, NULL, NULL),
    (5, 5, 1, 'graded', 85, -3, '18:35', 16, false, NULL, NULL),
    (5, 8, 1, 'graded', 85, -4, '18:15', 15, false, NULL, NULL),
    -- Unit 3 · Grammar check (Foundation A, TOEIC, Kids; closes day 27)
    (6, 3, 1, 'graded', 75, 16, '19:30', 14, false, NULL, NULL),
    (6, 4, 1, 'graded', 80, 15, '20:10', 16, false, NULL, NULL),
    (6, 5, 1, 'graded', 85, 11, '18:50', 12, false, NULL, NULL),
    (6, 8, 1, 'graded', 90, 18, '18:20', 11, false, NULL, NULL),
    -- Unit 4 · Listening (TOEIC, Kids; closes day 54)
    (7, 5, 1, 'graded', 80, 46, '19:00', 24, false, NULL, NULL),
    (7, 8, 1, 'graded', 88, 44, '18:30', 22, false, NULL, NULL)
  ) AS v(asg, code, no, outcome, pct, d, hm, minutes, flagged, note, void_reason);

-- Present Perfect vs Past Simple (Evening): opened twenty hours before the seed; everyone
-- but Quốc Huy, Đức Minh and two fillers has done it. Five points: 40, 60, 80 or 100.
INSERT INTO results
SELECT 4, v.code, 1, 'graded', v.pct, now() - (2 + v.code % 15) * interval '1 hour', 9 + v.code % 6, false, NULL, NULL
  FROM (VALUES (1, 80), (2, 60), (3, 80), (4, 60), (5, 80), (8, 100), (9, 60), (10, 60)) AS v(code, pct);

-- The fillers. mark is 55 to 90 by the code; the drift is a point every five days around
-- day 35; a code in `skip` has no attempt.
CREATE FUNCTION pg_temp.mark(code int, asg int, d int) RETURNS numeric
LANGUAGE sql IMMUTABLE AS $$
  SELECT least(98, greatest(35, 55 + (code * 37) % 36 + ((code * 13 + asg * 7) % 11) - 5 + (d - 35) / 5.0))
$$;

INSERT INTO results
SELECT f.asg, f.code, 1, 'graded',
       CASE WHEN f.coarse THEN least(100, greatest(40, round((pg_temp.mark(f.code, f.asg, f.d) + f.lift) / 20) * 20))
            ELSE round(pg_temp.mark(f.code, f.asg, f.d) + f.lift, 2) END,
       pg_temp.on_day(f.d, (time '17:00' + (f.code % 5) * interval '40 minutes')::text), f.minutes, false, NULL, NULL
  FROM (
    SELECT w.asg, c.code, w.coarse, w.lift, w.minutes,
           w.first_day + (c.code * 7 + w.asg * 3) % (w.last_day - w.first_day + 1) AS d
      FROM (VALUES
        -- asg, classes' codes, first and last day handed in, coarse, lift, minutes, skip
        (1, 17, 30, -10, 1, false, 0, 24, '{21,27}'::int[]),
        (2, 17, 30, 7, 10, false, -15, 25, '{18,23}'),
        (3, 17, 30, 29, 40, true, -8, 14, '{17,20,25,28}'),
        (5, 31, 75, -9, 2, false, 0, 19, '{35,41,49,56,62,69,73}'),
        (6, 31, 75, 9, 27, false, -4, 15, '{46,48,51,53}'),
        (7, 45, 75, 43, 54, false, 0, 23, '{45,47,50,52,67}')
      ) AS w(asg, first_code, last_code, first_day, last_day, coarse, lift, minutes, skip)
      CROSS JOIN LATERAL generate_series(w.first_code, w.last_code) AS c(code)
     WHERE c.code <> ALL (w.skip)
  ) AS f;

INSERT INTO results
SELECT 4, c.code, 1, 'graded', least(100, greatest(40, round((pg_temp.mark(c.code, 4, 57) + 4) / 20) * 20)),
       now() - (2 + c.code % 17) * interval '1 hour', 8 + c.code % 7, false, NULL, NULL
  FROM generate_series(17, 30) AS c(code)
 WHERE c.code NOT IN (22, 26);

-- Đặng Gia Sơn (hocvien.kids.51) last handed something in nine days before the seed.
INSERT INTO results
SELECT 7, 67, 1, 'graded', 72,
       least(now() - interval '9 days', a.closes_at - interval '2 hours'), 21, false, NULL, NULL
  FROM app.assignments a WHERE a.id = pg_temp.sid(8, 7);

SELECT pg_temp.put_attempt(r.asg, r.code, r.no, r.outcome, r.pct, r.at, r.minutes, r.flagged, r.note, r.void_reason)
  FROM results r
 ORDER BY r.at, r.asg, r.code, r.no;

-- ------------------------------------------------------------------ signing in
-- DG-54 as 08 applies it: a student who took a test has signed in, first when they first
-- started one, last active when they last handed one in. Only those with no sign-in yet.
WITH seen AS (
  SELECT a.student_id, min(a.started_at) AS first_seen, least(max(coalesce(a.submitted_at, a.started_at)), now()) AS last_seen
    FROM app.attempts a
   WHERE a.student_id IN (SELECT student_id FROM app.attempts WHERE id::text LIKE '01935000-0000-7000-8000-00000150%')
   GROUP BY a.student_id
)
UPDATE app.users u
   SET last_sign_in_at = seen.first_seen,
       last_sign_in_method = 'password',
       last_active_at = seen.last_seen
  FROM seen
 WHERE u.id = seen.student_id
   AND u.last_sign_in_at IS NULL;

-- An activity day on the day of each of this seed's attempts, and of every attempt of the
-- two it signs in.
INSERT INTO app.user_activity_days (user_id, day)
SELECT DISTINCT a.student_id, (a.started_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date
  FROM app.attempts a
 WHERE a.id::text LIKE '01935000-0000-7000-8000-00000150%'
    OR a.student_id IN (pg_temp.stu(7), pg_temp.stu(67))
ON CONFLICT DO NOTHING;

-- repKpis' "Active students −3": three pupils who were in the app last week and not this
-- week (Reports reads today and the six days before, against the seven before those). 09
-- gives everyone who has signed in activity by a hash of the day, and runs again before this
-- file on every seed, so the days are set here each time: nine days ago, nothing since.
INSERT INTO app.user_activity_days (user_id, day)
SELECT x.id, (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 9
  FROM unnest(ARRAY[pg_temp.stu(16 + 51), pg_temp.stu(16 + 25), pg_temp.stu(16 + 41)]) AS x(id)
ON CONFLICT DO NOTHING;

DELETE FROM app.user_activity_days d
 WHERE d.user_id IN (pg_temp.stu(16 + 51), pg_temp.stu(16 + 25), pg_temp.stu(16 + 41))
   AND d.day > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 9;

UPDATE app.users u
   SET last_active_at = least(u.last_active_at, ((now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 9 + time '19:30') AT TIME ZONE 'Asia/Ho_Chi_Minh')
 WHERE u.id IN (pg_temp.stu(16 + 51), pg_temp.stu(16 + 25), pg_temp.stu(16 + 41));

-- ---------------------------------------------------------------- attendance
-- 13's registers give week one and weeks two to eight the same rate to a tenth, so the
-- Attendance KPI would show no change. Two TOEIC students were away on the term's first
-- Saturday instead of present: week one, the previous period of "8 weeks", drops by about a
-- point, as repKpis' "+1%" has it. No mark of the deck's eight moves.
UPDATE app.attendance_marks a
   SET status = 'absent'
  FROM app.class_sessions s
  JOIN app.class_session_series x ON x.id = s.series_id
 WHERE a.session_id = s.id
   AND x.id = '01935000-0000-7000-8000-000000001316' AND s.series_date = x.starts_on
   AND a.student_id IN (pg_temp.stu(16 + 47), pg_temp.stu(16 + 48))
   AND a.status = 'present';

COMMIT;
