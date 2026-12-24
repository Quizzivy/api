-- Seed self-check. Runs last.
--
-- The seed writes frozen version rows directly, which is the one path that
-- skips publish's validation (internal/tests/publish/validate.go) -- and so
-- the one path that can produce data the product cannot. A choice question
-- with no options renders as a prompt and nothing else, and every answer a
-- client builds for it is rejected as invalid. Refuse the seed instead.
DO $$
DECLARE
  bad text;
BEGIN
  -- Bank: choice questions carry at least two options and a correct one.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.questions q
   WHERE q.type IN ('single_choice', 'multiple_choice')
     AND q.deleted_at IS NULL
     AND (SELECT count(*) FROM app.question_options o WHERE o.question_id = q.id) < 2;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: bank choice question(s) with fewer than two options: %', bad;
  END IF;

  -- Ties: every member is tied to their class's teacher, as the binary writes it with the
  -- enrolment (shared/ties). Since 00179 no trigger writes it, so a seed that adds a member
  -- writes the tie too, or the teacher cannot write to the student first.
  SELECT string_agg(m.class_id::text || '/' || m.user_id::text, ', ') INTO bad
    FROM app.class_members m
    JOIN app.classes c ON c.id = m.class_id
   WHERE c.teacher_id <> m.user_id
     AND NOT EXISTS (SELECT 1 FROM app.messaging_ties t WHERE t.staff_id = c.teacher_id AND t.student_id = m.user_id);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: member(s) not tied to their class''s teacher: %', bad;
  END IF;

  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.questions q
   WHERE q.type IN ('single_choice', 'multiple_choice')
     AND q.deleted_at IS NULL
     AND NOT EXISTS (SELECT 1 FROM app.question_options o
                      WHERE o.question_id = q.id AND o.is_correct);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: bank choice question(s) with no correct option: %', bad;
  END IF;

  -- Frozen: the same rules, on the rows a student actually answers.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type IN ('single_choice', 'multiple_choice')
     AND (SELECT count(*) FROM app.test_version_options o
           WHERE o.test_version_question_id = q.id) < 2;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen choice question(s) with fewer than two options: %', bad;
  END IF;

  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type IN ('single_choice', 'multiple_choice')
     AND NOT EXISTS (SELECT 1 FROM app.test_version_options o
                      WHERE o.test_version_question_id = q.id AND o.is_correct);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen choice question(s) with no correct option: %', bad;
  END IF;

  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type = 'single_choice'
     AND (SELECT count(*) FROM app.test_version_options o
           WHERE o.test_version_question_id = q.id AND o.is_correct) > 1;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen single_choice question(s) with more than one correct option: %', bad;
  END IF;

  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type = 'fill_blank'
     AND NOT EXISTS (SELECT 1 FROM app.test_version_blanks b
                      WHERE b.test_version_question_id = q.id);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen fill_blank question(s) with no blanks: %', bad;
  END IF;

  -- A seeded answer must point at options that exist on its own question.
  -- Seeded rows only: every seed id starts with 01935000-, and what students
  -- and tests wrote into a dev database since is not the seed's to vouch for.
  SELECT string_agg(a.attempt_id::text || '/' || a.question_id::text, ', ') INTO bad
    FROM app.attempt_answers a
   WHERE a.attempt_id::text LIKE '01935000-%'
     AND jsonb_typeof(a.payload->'optionIds') = 'array'
     AND EXISTS (
       SELECT 1 FROM jsonb_array_elements_text(a.payload->'optionIds') chosen(id)
        WHERE NOT EXISTS (SELECT 1 FROM app.test_version_options o
                           WHERE o.id::text = chosen.id
                             AND o.test_version_question_id = a.question_id));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: attempt answer(s) choosing options that do not exist: %', bad;
  END IF;

  -- R2's access model: the built-in roles exist, and every row it scopes by
  -- has the column it reads (T-R2.11).
  IF (SELECT count(*) FROM app.roles
       WHERE builtin_key IN ('admin', 'teacher', 'assistant', 'student')) <> 4 THEN
    RAISE EXCEPTION 'seed: the four built-in roles are not all present';
  END IF;

  SELECT string_agg(email, ', ') INTO bad FROM app.users WHERE role_id IS NULL;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: user(s) without role_id: %', bad;
  END IF;

  SELECT string_agg(id::text, ', ') INTO bad FROM app.classes WHERE teacher_id IS NULL;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: class(es) without teacher_id: %', bad;
  END IF;

  SELECT string_agg(owned.kind || ' ' || owned.id::text, ', ') INTO bad
    FROM (SELECT 'test' AS kind, id FROM app.tests WHERE owner_id IS NULL
          UNION ALL SELECT 'question', id FROM app.questions WHERE owner_id IS NULL
          UNION ALL SELECT 'question group', id FROM app.question_groups WHERE owner_id IS NULL
          UNION ALL SELECT 'media asset', id FROM app.media_assets WHERE owner_id IS NULL) owned;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: row(s) without owner_id: %', bad;
  END IF;

  RAISE NOTICE 'seed: invariants hold';
END $$;

-- 08's teacher workspace (T-R4.51): the rows exist in the shapes the Teacher
-- deck's fixtures need. Every id here starts 01935000-0000-7000-8000-00000080.
DO $$
DECLARE
  lan constant uuid := '01935000-0000-7000-8000-000000000601';
  mine constant text := '01935000-0000-7000-8000-00000080%';
  showcase uuid;
  bad text;
  found int;
BEGIN
  SELECT count(*) INTO found FROM app.tests WHERE id::text LIKE mine AND owner_id = lan AND created_by = lan;
  IF found <> 7 THEN
    RAISE EXCEPTION 'seed: expected seven tests owned by the teacher, found %', found;
  END IF;

  -- One test with three versions and a draft ahead of the third: a bank
  -- question in the draft that the third version does not hold, and a prompt
  -- the bank has since corrected.
  SELECT count(*) INTO found
    FROM app.tests t
   WHERE t.id::text LIKE mine AND t.status = 'published' AND t.current_version = 3 AND t.last_published_version = 3
     AND (SELECT count(*) FROM app.test_versions v WHERE v.test_id = t.id) = 3
     AND EXISTS (SELECT 1 FROM app.test_sections s JOIN app.test_section_questions m ON m.test_section_id = s.id
                  WHERE s.test_id = t.id
                    AND NOT EXISTS (SELECT 1 FROM app.test_version_questions f
                                      JOIN app.test_version_sections vs ON vs.id = f.test_version_section_id
                                      JOIN app.test_versions v ON v.id = vs.test_version_id AND v.test_id = t.id AND v.version = 3
                                     WHERE f.source_question_id = m.question_id))
     AND EXISTS (SELECT 1 FROM app.test_version_questions f
                   JOIN app.questions q ON q.id = f.source_question_id
                   JOIN app.test_version_sections vs ON vs.id = f.test_version_section_id
                   JOIN app.test_versions v ON v.id = vs.test_version_id AND v.test_id = t.id AND v.version = 3
                  WHERE f.prompt <> q.prompt);
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: expected one published test with three versions and a draft ahead, found %', found;
  END IF;

  -- A version is written as publish writes it.
  SELECT string_agg(v.id::text, ', ') INTO bad
    FROM app.test_versions v
   WHERE v.test_id::text LIKE mine
     AND (v.delivery_version <> 'group_v1'
          OR v.total_points IS DISTINCT FROM (SELECT sum(f.points)
                                                FROM app.test_version_questions f
                                                JOIN app.test_version_sections vs ON vs.id = f.test_version_section_id
                                               WHERE vs.test_version_id = v.id));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: version(s) not written as publish writes them: %', bad;
  END IF;

  SELECT count(*) INTO found FROM app.media_assets
   WHERE id::text LIKE mine AND owner_id = lan AND uploaded_by = lan AND deleted_at IS NULL;
  IF found <> 8 THEN
    RAISE EXCEPTION 'seed: expected eight media files owned by the teacher, found %', found;
  END IF;

  SELECT string_agg(c.name || '=' || c.members, ', ') INTO bad
    FROM (SELECT c.name, (SELECT count(*) FROM app.class_members m WHERE m.class_id = c.id) AS members
            FROM app.classes c WHERE c.id::text LIKE mine AND c.teacher_id = lan) c
   WHERE (c.name, c.members) NOT IN (('IELTS 6.5 Evening', 24), ('IELTS Foundation A', 16), ('TOEIC 600 Weekend', 22), ('Kids Starters B', 12));
  SELECT count(*) INTO found FROM app.classes WHERE id::text LIKE mine AND teacher_id = lan;
  IF bad IS NOT NULL OR found <> 4 THEN
    RAISE EXCEPTION 'seed: expected four classes with the deck''s members, found % (off: %)', found, bad;
  END IF;

  SELECT count(DISTINCT CASE
           WHEN a.published_at IS NULL THEN 'draft'
           WHEN a.closed_at IS NOT NULL AND now() >= a.closed_at THEN 'closed'
           WHEN now() < a.opens_at THEN 'scheduled'
           WHEN now() < a.closes_at THEN 'open'
           ELSE 'closed' END) INTO found
    FROM app.assignments a WHERE a.id::text LIKE mine AND a.created_by = lan;
  IF found <> 4 THEN
    RAISE EXCEPTION 'seed: expected assignments in all four statuses, found % statuses', found;
  END IF;

  SELECT count(*) INTO found FROM app.attempts a
   WHERE a.assignment_id::text LIKE mine AND a.flagged AND a.focus_loss_count > 0
     AND EXISTS (SELECT 1 FROM app.attempt_events e WHERE e.attempt_id = a.id AND e.kind = 'fullscreen_exit');
  IF found < 1 THEN
    RAISE EXCEPTION 'seed: no flagged attempt with its integrity events';
  END IF;

  SELECT count(DISTINCT a.id) INTO found FROM app.attempts a
    JOIN app.attempt_answers aa ON aa.attempt_id = a.id
   WHERE a.assignment_id::text LIKE mine AND a.status IN ('submitted', 'timed_out')
     AND aa.requires_manual AND aa.manual_score IS NULL;
  IF found <> 14 THEN
    RAISE EXCEPTION 'seed: expected fourteen attempts waiting to be graded, found %', found;
  END IF;

  SELECT string_agg(a.id::text, ', ') INTO bad FROM app.attempts a
   WHERE a.assignment_id::text LIKE mine AND a.status IN ('submitted', 'graded', 'timed_out')
     AND a.score_earned IS DISTINCT FROM (SELECT coalesce(sum(aa.final_score), 0) FROM app.attempt_answers aa WHERE aa.attempt_id = a.id);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: attempt(s) whose score is not the sum of their answers: %', bad;
  END IF;

  -- Four imports in four states; the pasted one is in review with two open
  -- actions and one thing to confirm.
  SELECT string_agg(i.status, ', ' ORDER BY i.status) INTO bad
    FROM app.word_imports i WHERE i.id::text LIKE mine AND i.created_by = lan;
  IF bad IS DISTINCT FROM 'committed, failed, needs_review, processing' THEN
    RAISE EXCEPTION 'seed: expected four imports in four states, found %', bad;
  END IF;
  SELECT count(*) INTO found
    FROM app.word_imports i
    JOIN app.word_import_sources s ON s.import_id = i.id AND s.format = 'text' AND s.characters > 0
    JOIN app.word_import_drafts d ON d.import_id = i.id
   WHERE i.id::text LIKE mine AND i.status = 'needs_review' AND d.open_action_count = 2 AND d.open_confirm_count = 1;
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: no pasted-text import in review with two open actions and one to confirm';
  END IF;
  SELECT count(*) INTO found
    FROM app.word_import_commits c JOIN app.tests t ON t.id = c.test_id
   WHERE c.import_id::text LIKE mine AND t.owner_id = lan AND t.status = 'draft';
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: the committed import does not point at a draft test';
  END IF;

  -- One test holds a question of each content kind, in the bank and in its
  -- published version.
  SELECT t.id INTO showcase FROM app.tests t WHERE t.id::text LIKE mine AND t.title LIKE 'Unit 4%';
  SELECT string_agg(kind.name, ', ') INTO bad
    FROM (VALUES
      ('table and link'), ('two gaps'), ('markdown'), ('audio'), ('image with alt')
    ) AS kind(name)
   WHERE NOT EXISTS (
     SELECT 1
       FROM app.test_sections s
       JOIN app.test_section_questions m ON m.test_section_id = s.id
       JOIN app.questions q ON q.id = m.question_id
      WHERE s.test_id = showcase
        AND CASE kind.name
              WHEN 'table and link' THEN jsonb_path_exists(q.prompt_content, '$.blocks[*] ? (@.type == "table")')
                                     AND jsonb_path_exists(q.prompt_content, '$.** ? (@.type == "link")')
              WHEN 'two gaps' THEN q.type = 'fill_blank' AND q.prompt_content IS NOT NULL
                               AND (SELECT count(*) FROM app.question_blanks b WHERE b.question_id = q.id AND b.gap_id IS NOT NULL) = 2
              WHEN 'markdown' THEN q.prompt_content IS NULL AND q.prompt LIKE '%**%'
              WHEN 'audio' THEN q.media_asset_kind = 'audio' AND q.transcript IS NOT NULL
              ELSE q.media_asset_kind = 'image' AND q.media_alt IS NOT NULL END);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: the content-kind test lacks: %', bad;
  END IF;
  SELECT count(*) INTO found
    FROM app.test_version_questions f
    JOIN app.test_version_sections vs ON vs.id = f.test_version_section_id
    JOIN app.test_versions v ON v.id = vs.test_version_id
   WHERE v.test_id = showcase AND (f.prompt_content IS NOT NULL OR f.media_alt IS NOT NULL OR f.media_asset_kind = 'audio');
  IF found < 4 THEN
    RAISE EXCEPTION 'seed: the content-kind test''s version froze fewer rich questions than the bank holds: %', found;
  END IF;

  RAISE NOTICE 'seed: teacher workspace holds';
END $$;

-- The Admin console (09): the deck's shape, so every screen and state of
-- /admin has rows to draw.
DO $$
DECLARE
  found integer;
  bad text;
BEGIN
  SELECT count(*) INTO found FROM app.users u JOIN app.roles r ON r.id = u.role_id WHERE r.builtin_key = 'admin';
  IF found < 3 THEN
    RAISE EXCEPTION 'seed: expected at least three Admins, found %', found;
  END IF;
  SELECT count(*) INTO found FROM app.users u JOIN app.roles r ON r.id = u.role_id WHERE r.builtin_key = 'teacher';
  IF found < 9 THEN
    RAISE EXCEPTION 'seed: expected at least nine Teachers, found %', found;
  END IF;
  SELECT count(*) INTO found
    FROM app.users u JOIN app.roles r ON r.id = u.role_id AND r.builtin_key = 'teacher'
   WHERE u.disabled_at IS NOT NULL AND EXISTS (SELECT 1 FROM app.classes c WHERE c.teacher_id = u.id);
  IF found < 1 THEN
    RAISE EXCEPTION 'seed: expected a disabled Teacher who teaches a class, found %', found;
  END IF;

  SELECT string_agg(s.status, ', ') INTO bad
    FROM (VALUES ('active'), ('must_change_password'), ('never_signed_in'), ('disabled')) AS s(status)
   WHERE NOT EXISTS (
     SELECT 1 FROM app.users u JOIN app.roles r ON r.id = u.role_id AND r.builtin_key = 'student'
      WHERE CASE s.status
              WHEN 'disabled' THEN u.disabled_at IS NOT NULL
              WHEN 'must_change_password' THEN u.disabled_at IS NULL AND u.must_change_password
              WHEN 'never_signed_in' THEN u.disabled_at IS NULL AND NOT u.must_change_password AND u.last_sign_in_at IS NULL
              ELSE u.disabled_at IS NULL AND NOT u.must_change_password AND u.last_sign_in_at IS NOT NULL END);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: no student in status %', bad;
  END IF;

  SELECT count(*) INTO found FROM app.classes WHERE archived_at IS NOT NULL;
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: expected one archived class, found %', found;
  END IF;
  SELECT count(*) INTO found FROM app.roles WHERE builtin_key IS NULL AND name = 'Tổ trưởng';
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: the custom role Tổ trưởng is missing';
  END IF;

  SELECT string_agg(c.category, ', ') INTO bad
    FROM (VALUES ('user'), ('class'), ('attempt'), ('test'), ('media_asset'), ('word_import')) AS c(category)
   WHERE NOT EXISTS (SELECT 1 FROM app.audit_log a WHERE a.entity = c.category);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: no audit entry about %', bad;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM app.audit_log WHERE actor_user_id IS NULL) THEN
    RAISE EXCEPTION 'seed: no audit entry written by the system';
  END IF;

  SELECT count(DISTINCT day) INTO found FROM app.user_activity_days WHERE day > (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date - 14;
  IF found <> 14 THEN
    RAISE EXCEPTION 'seed: expected fourteen days of activity, found %', found;
  END IF;

  RAISE NOTICE 'seed: admin console holds';
END $$;

-- R6's types (T-R6.14): the publish rules T-R6.4 holds a frozen question to,
-- on every frozen row, then 10's paper holds one question of each type.
DO $$
DECLARE
  paper constant uuid := '01935000-0000-7000-8000-000000001002';
  bad text;
BEGIN
  -- tfng: the three fixed options in their fixed order, exactly one correct.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type = 'tfng'
     AND ((SELECT array_agg(o.text ORDER BY o.ordinal) FROM app.test_version_options o
            WHERE o.test_version_question_id = q.id) IS DISTINCT FROM ARRAY['True', 'False', 'Not given']
          OR (SELECT count(*) FROM app.test_version_options o
               WHERE o.test_version_question_id = q.id AND o.is_correct) <> 1);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen tfng question(s) without True, False, Not given and one key: %', bad;
  END IF;

  -- true / false: two options, one correct.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.type = 'true_false'
     AND ((SELECT count(*) FROM app.test_version_options o WHERE o.test_version_question_id = q.id) <> 2
          OR (SELECT count(*) FROM app.test_version_options o
               WHERE o.test_version_question_id = q.id AND o.is_correct) <> 1);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen true_false question(s) without two options and one key: %', bad;
  END IF;

  -- "Choose N": N correct options, and at least one more option than N.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE q.select_count IS NOT NULL
     AND ((SELECT count(*) FROM app.test_version_options o
            WHERE o.test_version_question_id = q.id AND o.is_correct) <> q.select_count
          OR (SELECT count(*) FROM app.test_version_options o
               WHERE o.test_version_question_id = q.id) <= q.select_count);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen "choose N" question(s) whose keys do not number N: %', bad;
  END IF;

  -- Matching: 2 to 12 choices, none marked correct; 2 to 20 items; without
  -- reuse, no more items than choices and no choice keyed twice.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
    CROSS JOIN LATERAL (
      SELECT (SELECT count(*) FROM app.test_version_options o WHERE o.test_version_question_id = q.id) AS choices,
             (SELECT count(*) FROM app.test_version_options o
               WHERE o.test_version_question_id = q.id AND o.is_correct) AS keyed,
             (SELECT count(*) FROM app.test_version_match_items i WHERE i.test_version_question_id = q.id) AS items,
             (SELECT count(DISTINCT i.correct_option_id) FROM app.test_version_match_items i
               WHERE i.test_version_question_id = q.id) AS answers) n
   WHERE q.type = 'matching'
     AND (n.choices NOT BETWEEN 2 AND 12 OR n.keyed <> 0 OR n.items NOT BETWEEN 2 AND 20
          OR (NOT q.match_allow_reuse AND (n.items > n.choices OR n.answers <> n.items)));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen matching question(s) that break the choice or item rules: %', bad;
  END IF;

  SELECT string_agg(DISTINCT i.test_version_question_id::text, ', ') INTO bad
    FROM app.test_version_match_items i
    JOIN app.test_version_questions q ON q.id = i.test_version_question_id
   WHERE q.type <> 'matching';
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: match items on frozen question(s) that are not matching: %', bad;
  END IF;

  -- Essays: at most six criteria, labels distinct; nothing else has a rubric.
  SELECT string_agg(q.id::text, ', ') INTO bad
    FROM app.test_version_questions q
   WHERE EXISTS (SELECT 1 FROM app.test_version_rubric_criteria c WHERE c.test_version_question_id = q.id)
     AND (q.type <> 'essay'
          OR (SELECT count(*) FROM app.test_version_rubric_criteria c WHERE c.test_version_question_id = q.id) > 6
          OR (SELECT count(DISTINCT lower(btrim(c.label))) FROM app.test_version_rubric_criteria c
               WHERE c.test_version_question_id = q.id)
             <> (SELECT count(*) FROM app.test_version_rubric_criteria c WHERE c.test_version_question_id = q.id));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen rubric(s) that break the essay rules: %', bad;
  END IF;

  -- Media in a prompt or an explanation: every asset the content names has
  -- its reference row, and no row names an asset the content does not.
  SELECT string_agg(DISTINCT coalesce(named.qid, ref.qid)::text, ', ') INTO bad
    FROM (SELECT q.id AS qid, f.field, (b.block->>'assetId')::uuid AS asset
            FROM app.test_version_questions q
            CROSS JOIN LATERAL (VALUES ('prompt', q.prompt_content), ('explanation', q.explanation_content)) f(field, doc)
            CROSS JOIN LATERAL jsonb_array_elements(coalesce(f.doc->'blocks', '[]'::jsonb)) b(block)
           WHERE b.block->>'type' IN ('image', 'audio') AND b.block ? 'assetId') named
    FULL JOIN (SELECT r.test_version_question_id AS qid, r.field, r.media_asset_id AS asset
                 FROM app.test_version_question_media_references r) ref
      ON ref.qid = named.qid AND ref.field = named.field AND ref.asset = named.asset
   WHERE named.qid IS NULL OR ref.qid IS NULL;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: frozen question(s) whose media references differ from their content: %', bad;
  END IF;

  -- 10's paper: one question of every type, a group, four criteria and media
  -- in a prompt and an explanation.
  SELECT string_agg(t.type::text, ', ') INTO bad
    FROM unnest(enum_range(NULL::app.question_type)) AS t(type)
   WHERE NOT EXISTS (
     SELECT 1 FROM app.test_version_questions q
       JOIN app.test_version_sections s ON s.id = q.test_version_section_id
      WHERE s.test_version_id = paper AND q.type = t.type);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: the every-type paper has no question of type %', bad;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM app.test_version_groups g
                   JOIN app.test_version_sections s ON s.id = g.test_version_section_id
                  WHERE s.test_version_id = paper)
     OR (SELECT count(*) FROM app.test_version_rubric_criteria c
           JOIN app.test_version_questions q ON q.id = c.test_version_question_id
           JOIN app.test_version_sections s ON s.id = q.test_version_section_id
          WHERE s.test_version_id = paper) <> 4
     OR (SELECT count(DISTINCT r.field) FROM app.test_version_question_media_references r
           JOIN app.test_version_questions q ON q.id = r.test_version_question_id
           JOIN app.test_version_sections s ON s.id = q.test_version_section_id
          WHERE s.test_version_id = paper) <> 2 THEN
    RAISE EXCEPTION 'seed: the every-type paper lacks its reading group, four criteria or prompt and explanation media';
  END IF;

  RAISE NOTICE 'seed: question types hold';
END $$;

-- 11's collaboration (T-R7.24): grants, question sets and messages as the API writes
-- them, then the decks' shapes. Every id 11 fixes starts 01935000-0000-7000-8000-00000110,
-- and its messages are those of its threads.
DO $$
DECLARE
  mine constant text := '01935000-0000-7000-8000-00000110%';
  lan constant uuid := '01935000-0000-7000-8000-000000000601';
  minh constant uuid := '01935000-0000-7000-8000-000000000602';
  khang constant uuid := '01935000-0000-7000-8000-000001100601';
  admin constant uuid := '01935000-0000-7000-8000-0000000000a1';
  bad text;
  found integer;
BEGIN
  -- A grant names a live resource of another teacher, enabled, and is given by its owner.
  SELECT string_agg(g.id::text, ', ') INTO bad
    FROM app.content_shares g
    LEFT JOIN app.tests t ON t.id = g.test_id AND t.deleted_at IS NULL
    LEFT JOIN app.question_sets s ON s.id = g.question_set_id AND s.deleted_at IS NULL
    JOIN app.users u ON u.id = g.grantee_id
    JOIN app.roles r ON r.id = u.role_id
   WHERE g.id::text LIKE mine
     AND (coalesce(t.owner_id, s.owner_id) IS NULL
          OR coalesce(t.owner_id, s.owner_id) = g.grantee_id
          OR g.granted_by <> coalesce(t.owner_id, s.owner_id)
          OR r.builtin_key IS DISTINCT FROM 'teacher' OR u.disabled_at IS NOT NULL);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: grant(s) not as the share command writes them: %', bad;
  END IF;

  -- Both ways between Lan and R2's second teacher: SHARE_IN (a test and a set to Lan, Can
  -- edit and Can use) and SHARE_0 (Lan's test and set to Minh).
  SELECT count(DISTINCT g.kind || ':' || g.access) INTO found
    FROM app.content_shares g
    LEFT JOIN app.tests t ON t.id = g.test_id
    LEFT JOIN app.question_sets s ON s.id = g.question_set_id
   WHERE g.id::text LIKE mine AND g.grantee_id = lan AND coalesce(t.owner_id, s.owner_id) = minh;
  IF found < 2 OR NOT EXISTS (
       SELECT 1 FROM app.content_shares g
         LEFT JOIN app.tests t ON t.id = g.test_id
         LEFT JOIN app.question_sets s ON s.id = g.question_set_id
        WHERE g.id::text LIKE mine AND g.grantee_id = minh AND coalesce(t.owner_id, s.owner_id) = lan AND g.kind = 'test')
     OR NOT EXISTS (
       SELECT 1 FROM app.content_shares g JOIN app.question_sets s ON s.id = g.question_set_id
        WHERE g.id::text LIKE mine AND g.grantee_id = minh AND s.owner_id = lan) THEN
    RAISE EXCEPTION 'seed: Lan and Minh do not share a test and a question set both ways';
  END IF;

  -- A set holds its owner's live standalone questions, and is not empty.
  SELECT string_agg(DISTINCT s.id::text, ', ') INTO bad
    FROM app.question_sets s
    LEFT JOIN app.question_set_items i ON i.set_id = s.id
    LEFT JOIN app.questions q ON q.id = i.question_id
   WHERE s.id::text LIKE mine
     AND (i.set_id IS NULL OR q.owner_id <> s.owner_id OR q.context_group_id IS NOT NULL OR q.deleted_at IS NOT NULL);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: question set(s) empty or holding what is not the owner''s standalone question: %', bad;
  END IF;

  -- The round trip: a published test of Minh's that nobody shares, holding a question
  -- another of his tests' drafts holds, so a co-editor's edit of it forks.
  SELECT count(*) INTO found
    FROM app.tests t
   WHERE t.id::text LIKE mine AND t.owner_id = minh AND t.status = 'published' AND t.deleted_at IS NULL
     AND NOT EXISTS (SELECT 1 FROM app.content_shares g WHERE g.test_id = t.id)
     AND EXISTS (SELECT 1 FROM app.test_sections s
                   JOIN app.test_section_questions m ON m.test_section_id = s.id
                   JOIN app.test_section_questions other ON other.question_id = m.question_id
                   JOIN app.test_sections os ON os.id = other.test_section_id AND os.test_id <> t.id
                   JOIN app.tests ot ON ot.id = os.test_id AND ot.deleted_at IS NULL AND ot.owner_id = minh
                  WHERE s.test_id = t.id);
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: expected one unshared published test of Minh''s holding a question another test uses, found %', found;
  END IF;

  -- A thread is shaped as the first post makes it: a direct thread's pair is tied and only
  -- they write in it, a channel only its class's teacher; last_message_at is its newest
  -- post; ids order its posts as their times do.
  SELECT string_agg(v.id::text, ', ') INTO bad
    FROM app.conversations v
    LEFT JOIN app.classes c ON c.id = v.class_id
   WHERE v.id::text LIKE mine
     AND ((v.kind = 'direct' AND NOT EXISTS (SELECT 1 FROM app.messaging_ties t
                                              WHERE t.staff_id = v.staff_id AND t.student_id = v.student_id))
          OR EXISTS (SELECT 1 FROM app.messages m
                      WHERE m.conversation_id = v.id
                        AND m.sender_id <> ALL (CASE v.kind WHEN 'direct' THEN ARRAY[v.staff_id, v.student_id]
                                                            ELSE ARRAY[c.teacher_id] END))
          OR v.last_message_at IS DISTINCT FROM (SELECT max(m.created_at) FROM app.messages m WHERE m.conversation_id = v.id)
          OR EXISTS (SELECT 1 FROM app.messages a JOIN app.messages b ON b.conversation_id = a.conversation_id
                      WHERE a.conversation_id = v.id AND a.id < b.id AND a.created_at >= b.created_at));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: thread(s) not shaped as posting makes them: %', bad;
  END IF;

  -- A read pointer names a message of its thread, read by a participant or a member of
  -- the class; and in 08's roster, by someone who has signed in.
  SELECT string_agg(r.conversation_id::text || '/' || r.user_id::text, ', ') INTO bad
    FROM app.conversation_reads r
    JOIN app.conversations v ON v.id = r.conversation_id
    JOIN app.users u ON u.id = r.user_id
   WHERE v.id::text LIKE mine
     AND (NOT EXISTS (SELECT 1 FROM app.messages m WHERE m.id = r.last_read_message_id AND m.conversation_id = v.id)
          OR (v.kind = 'direct' AND r.user_id <> ALL (ARRAY[v.staff_id, v.student_id]))
          OR (v.kind = 'class' AND NOT EXISTS (SELECT 1 FROM app.class_members cm WHERE cm.class_id = v.class_id AND cm.user_id = r.user_id)
                               AND NOT EXISTS (SELECT 1 FROM app.classes c WHERE c.id = v.class_id AND c.teacher_id = r.user_id))
          OR (u.id::text LIKE '01935000-0000-7000-8000-00000080%' AND u.last_sign_in_at IS NULL));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: read pointer(s) no reader could have left: %', bad;
  END IF;

  -- The Teacher deck's CONVS: Lan's unread direct messages are Nam's two and Thu Hà's one.
  SELECT string_agg(u.full_name || '=' || n.unread, ', ' ORDER BY u.full_name) INTO bad
    FROM app.conversations v
    JOIN app.users u ON u.id = v.student_id
    CROSS JOIN LATERAL (
      SELECT count(*) AS unread FROM app.messages m
       WHERE m.conversation_id = v.id AND m.sender_id <> lan
         AND m.id > coalesce((SELECT r.last_read_message_id FROM app.conversation_reads r
                               WHERE r.conversation_id = v.id AND r.user_id = lan), '00000000-0000-0000-0000-000000000000'::uuid)) n
   WHERE v.id::text LIKE mine AND v.kind = 'direct' AND v.staff_id = lan AND n.unread > 0;
  IF bad IS DISTINCT FROM 'Lê Hoàng Nam=2, Phạm Thu Hà=1' THEN
    RAISE EXCEPTION 'seed: expected Lan''s unread to be Nam''s two and Thu Hà''s one, found %', bad;
  END IF;

  -- Its MSGS' "Seen by": every announcement seen by some of its class but not all.
  SELECT string_agg(m.id::text, ', ') INTO bad
    FROM app.messages m
    JOIN app.conversations v ON v.id = m.conversation_id AND v.kind = 'class' AND v.class_id <> '01935000-0000-7000-8000-000000000621'
    CROSS JOIN LATERAL (
      SELECT count(*) FILTER (WHERE r.last_read_message_id >= m.id) AS seen, count(*) AS students
        FROM app.class_members cm
        LEFT JOIN app.conversation_reads r ON r.conversation_id = v.id AND r.user_id = cm.user_id
       WHERE cm.class_id = v.class_id) s
   WHERE v.id::text LIKE mine AND (s.seen = 0 OR s.seen >= s.students);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: announcement(s) seen by none or all of their class: %', bad;
  END IF;

  -- The context card: Nam's thread with Lan starts within a day of his flagged attempt on
  -- her assignment (ContextWindow).
  IF NOT EXISTS (
       SELECT 1 FROM app.conversations v
         JOIN app.attempts a ON a.student_id = v.student_id AND a.flagged AND a.focus_loss_count > 0
         JOIN app.assignments asg ON asg.id = a.assignment_id AND asg.created_by = v.staff_id
        WHERE v.id::text LIKE mine AND v.kind = 'direct' AND v.staff_id = lan
          AND coalesce(a.submitted_at, a.started_at)
              >= (SELECT min(m.created_at) FROM app.messages m WHERE m.conversation_id = v.id) - interval '24 hours') THEN
    RAISE EXCEPTION 'seed: no thread of Lan''s whose context card shows a flagged attempt';
  END IF;

  -- The live specs' pair: Khang alone in Minh's class, with an announcement there and a
  -- direct thread with Minh, nothing unread on either side, and no peer of the Admin's
  -- (visibility.MessagingPeerIDs), so the Admin's token finds no thread with him.
  SELECT count(*) INTO found FROM app.class_members WHERE class_id = '01935000-0000-7000-8000-000000000621';
  IF found <> 1 OR NOT EXISTS (SELECT 1 FROM app.class_members
                                WHERE class_id = '01935000-0000-7000-8000-000000000621' AND user_id = khang) THEN
    RAISE EXCEPTION 'seed: expected Khang to be the only member of Minh''s class, found % members', found;
  END IF;
  IF EXISTS (SELECT 1 FROM app.conversations v WHERE v.kind = 'direct' AND v.staff_id = admin AND v.student_id = khang)
     OR EXISTS (SELECT 1 FROM app.messaging_ties t WHERE t.staff_id = admin AND t.student_id = khang)
     OR EXISTS (SELECT 1 FROM app.users u WHERE u.id = khang AND u.created_by = admin) THEN
    RAISE EXCEPTION 'seed: Khang is a peer of the Admin''s, so the Admin''s token would find a thread with him';
  END IF;
  SELECT string_agg(v.kind, ', ' ORDER BY v.kind) INTO bad
    FROM app.conversations v
   WHERE v.id::text LIKE mine
     AND (v.class_id = '01935000-0000-7000-8000-000000000621' OR (v.staff_id = minh AND v.student_id = khang))
     AND EXISTS (SELECT 1 FROM app.messages m WHERE m.conversation_id = v.id)
     AND NOT EXISTS (
       SELECT 1 FROM unnest(CASE v.kind WHEN 'direct' THEN ARRAY[minh, khang] ELSE ARRAY[khang] END) AS reader(id)
        WHERE EXISTS (SELECT 1 FROM app.messages m
                       WHERE m.conversation_id = v.id AND m.sender_id <> reader.id
                         AND m.id > coalesce((SELECT r.last_read_message_id FROM app.conversation_reads r
                                               WHERE r.conversation_id = v.id AND r.user_id = reader.id),
                                             '00000000-0000-0000-0000-000000000000'::uuid)));
  IF bad IS DISTINCT FROM 'class, direct' THEN
    RAISE EXCEPTION 'seed: expected Minh''s channel and his thread with Khang, posted in and read, found %', bad;
  END IF;

  RAISE NOTICE 'seed: collaboration holds';
END $$;

-- 12's flexible assignment (F1, T-F1.9): flexible, published, reaching 01's student through
-- the class, with fullscreen off for headless Chromium; open now, which a database seeded more
-- than thirty days ago is not, since 12 inserts with DO NOTHING; holding the strict rules the
-- live spec counts on flexible not to apply (one minute, a submit on the second absence); and
-- the live fixtures of 04 and 10, whose specs test strict, still strict.
DO $$
DECLARE
  flexible constant uuid := '01935000-0000-7000-8000-000000001201';
  student constant uuid := '01935000-0000-7000-8000-0000000000a2';
  bad text;
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM app.assignments a
     WHERE a.id = flexible AND a.mode = 'flexible' AND a.published_at IS NOT NULL
       AND a.closed_at IS NULL AND NOT a.integrity_require_fullscreen AND a.max_attempts > 1
       AND EXISTS (SELECT 1 FROM app.assignment_classes ac
                     JOIN app.class_members m ON m.class_id = ac.class_id
                    WHERE ac.assignment_id = a.id AND m.user_id = student)) THEN
    RAISE EXCEPTION 'seed: no published flexible assignment %, fullscreen off, reaching hocvien@quizzivy.com', flexible;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM app.assignments a
     WHERE a.id = flexible AND a.opens_at <= now() AND a.closes_at > now()) THEN
    RAISE EXCEPTION 'seed: flexible assignment % is not open now (seeded more than thirty days ago? reset the database and seed again)', flexible;
  END IF;

  IF NOT EXISTS (
    SELECT 1 FROM app.assignments a
     WHERE a.id = flexible AND a.duration_minutes = 1 AND a.integrity_max_focus_loss = 1
       AND a.integrity_on_limit_exceeded = 'auto_submit') THEN
    RAISE EXCEPTION 'seed: flexible assignment % no longer stores the strict rules its live spec relies on: a one-minute limit and a submit on the second absence', flexible;
  END IF;

  SELECT string_agg(a.id::text, ', ') INTO bad
    FROM app.assignments a
   WHERE a.mode <> 'strict'
     AND (a.id::text LIKE '01935000-0000-7000-8000-00000000ee%'
          OR a.id::text LIKE '01935000-0000-7000-8000-0000000010%');
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: live strict fixture(s) not strict: %', bad;
  END IF;

  RAISE NOTICE 'seed: flexible assignment holds';
END $$;

-- 13's timetable (R8, T-R8.16): the current term, the four classes' weekly series as CAL_EV
-- draws them and as the create command writes them, stored rows only where a write would
-- leave one, marks only on sessions that have started, ATT_RATE in IELTS 6.5 Evening as the
-- register reads it, the Student deck's one per-date change, and sessions in the current week
-- for Gia Bảo, the Student deck's student. A database seeded more than ten weeks ago has no
-- current term, since 13 inserts with DO NOTHING; reset the database and seed again.
DO $$
DECLARE
  term constant uuid := '01935000-0000-7000-8000-000000001301';
  lan constant uuid := '01935000-0000-7000-8000-000000000601';
  bao constant uuid := '01935000-0000-7000-8000-000000800104';
  today constant date := (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date;
  t app.terms;
  bad text;
  found int;
BEGIN
  SELECT * INTO t FROM app.terms WHERE id = term;
  IF t.id IS NULL OR t.name <> 'Học kỳ 3' THEN
    RAISE EXCEPTION 'seed: Term 3 (%) is missing', term;
  END IF;
  IF NOT (today BETWEEN t.starts_on AND t.ends_on) THEN
    RAISE EXCEPTION 'seed: Term 3 (% to %) does not hold today, %: seeded more than ten weeks ago? reset the database and seed again',
      t.starts_on, t.ends_on, today;
  END IF;

  -- CAL_EV's sessions, one series a weekday, each Lan's class's, in the class's room, from the
  -- term's first week to its last day, as "Repeat every week" from that week writes it.
  SELECT string_agg(coalesce(s.id::text, 'missing ' || v.n), ', ') INTO bad
    FROM (VALUES
      (11, 1, 1, '18:00', 90), (12, 1, 3, '18:00', 90), (13, 1, 5, '18:00', 90),
      (14, 2, 2, '17:30', 90), (15, 2, 4, '17:30', 90),
      (16, 3, 6, '09:00', 120), (17, 3, 7, '09:00', 120),
      (18, 4, 6, '14:00', 90)
    ) AS v(n, class_n, weekday, start_time, minutes)
    LEFT JOIN app.class_session_series s ON s.id = ('01935000-0000-7000-8000-0000000013' || v.n)::uuid
    LEFT JOIN app.classes c ON c.id = s.class_id
   WHERE s.id IS NULL
      OR s.class_id <> ('01935000-0000-7000-8000-0000008003' || lpad(v.class_n::text, 2, '0'))::uuid
      OR c.teacher_id <> lan OR c.archived_at IS NOT NULL
      OR s.weekday <> v.weekday OR s.start_time <> v.start_time::time OR s.duration_minutes <> v.minutes
      OR s.room IS DISTINCT FROM c.room OR s.time_zone <> 'Asia/Ho_Chi_Minh'
      OR s.starts_on <> t.starts_on + (v.weekday - 1) OR s.ends_on IS DISTINCT FROM t.ends_on;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: series not as CAL_EV draws them: %', bad;
  END IF;

  SELECT string_agg(c.name, ', ' ORDER BY c.name) INTO bad
    FROM app.classes c
   WHERE EXISTS (SELECT 1 FROM app.class_session_series s
                  WHERE s.class_id = c.id AND s.id::text LIKE '01935000-0000-7000-8000-00000000131_');
  IF bad IS DISTINCT FROM 'IELTS 6.5 Evening, IELTS Foundation A, Kids Starters B, TOEIC 600 Weekend' THEN
    RAISE EXCEPTION 'seed: expected series on the deck''s four classes, found %', bad;
  END IF;

  -- A stored occurrence is on a date its series meets, as the session id {seriesId}.{yyyymmdd}
  -- names it, and is one a write would keep: it has attendance, or it differs from the series.
  SELECT string_agg(r.id::text, ', ') INTO bad
    FROM app.class_sessions r
    JOIN app.class_session_series s ON s.id = r.series_id
   WHERE s.id::text LIKE '01935000-0000-7000-8000-00000000131_'
     AND (extract(isodow FROM r.series_date) <> s.weekday OR r.series_date < s.starts_on
          OR r.series_date > s.ends_on
          OR NOT (EXISTS (SELECT 1 FROM app.attendance_marks a WHERE a.session_id = r.id)
                  OR r.cancelled_at IS NOT NULL OR r.note IS NOT NULL
                  OR (r.room IS NOT NULL AND r.room IS DISTINCT FROM s.room)
                  OR r.duration_minutes <> s.duration_minutes
                  OR r.starts_at <> (r.series_date + s.start_time) AT TIME ZONE s.time_zone));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: stored occurrence(s) on no date of their series, or with nothing to keep: %', bad;
  END IF;

  -- Marks only on a session that has started and is not cancelled, for a member of its class,
  -- by its teacher (T-R8.6's rules).
  SELECT string_agg(a.session_id::text || '/' || a.student_id::text, ', ') INTO bad
    FROM app.attendance_marks a
    JOIN app.class_sessions r ON r.id = a.session_id
    JOIN app.classes c ON c.id = r.class_id
   WHERE r.series_id::text LIKE '01935000-0000-7000-8000-00000000131_'
     AND (r.starts_at > now() OR r.cancelled_at IS NOT NULL OR a.marked_by <> c.teacher_id
          OR a.marked_at < r.starts_at
          OR NOT EXISTS (SELECT 1 FROM app.class_members m WHERE m.class_id = r.class_id AND m.user_id = a.student_id));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: mark(s) T-R8.6 would refuse: %', bad;
  END IF;

  -- ATT_RATE: the eight's rate in IELTS 6.5 Evening over the eight weeks 13 took, as the
  -- register reads it (present and late over everything marked, non-cancelled sessions that
  -- start in the term's days in its zone, whole percent rounded half up), in the deck's order.
  -- A register taken since, on the page or by a spec, moves the page's figure, not this check.
  SELECT string_agg(coalesce(rate::text, '-'), ', ' ORDER BY v.place) INTO bad
    FROM (VALUES (1, 1), (2, 2), (3, 4), (4, 5), (5, 7), (6, 9), (7, 8), (8, 10)) AS v(place, n)
    LEFT JOIN LATERAL (
      SELECT ((200 * count(*) FILTER (WHERE a.status IN ('present', 'late')) + count(*)) / (2 * count(*)))::int AS rate
        FROM app.attendance_marks a
        JOIN app.class_sessions r ON r.id = a.session_id
       WHERE r.class_id = '01935000-0000-7000-8000-000000800301' AND r.cancelled_at IS NULL
         AND a.student_id = ('01935000-0000-7000-8000-0000008001' || lpad(to_hex(v.n), 2, '0'))::uuid
         AND r.starts_at >= t.starts_on::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh'
         AND r.starts_at < (t.ends_on + 1)::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh'
         AND r.series_date < t.starts_on + 56
      HAVING count(*) > 0
    ) AS x ON true;
  IF bad IS DISTINCT FROM '100, 92, 85, 96, 71, 88, 100, 79' THEN
    RAISE EXCEPTION 'seed: IELTS 6.5 Evening''s rates for the deck''s eight are %, not ATT_RATE''s 100, 92, 85, 96, 71, 88, 100, 79', bad;
  END IF;

  -- Eight weeks taken in every class, every session of them.
  SELECT string_agg(c.name || ' ' || coalesce(n.taken, 0), ', ' ORDER BY c.name) INTO bad
    FROM app.classes c
    LEFT JOIN (SELECT r.class_id, count(DISTINCT r.id)::int AS taken
                 FROM app.class_sessions r JOIN app.attendance_marks a ON a.session_id = r.id
                WHERE r.series_id::text LIKE '01935000-0000-7000-8000-00000000131_'
                  AND r.series_date < t.starts_on + 56
                GROUP BY r.class_id) AS n ON n.class_id = c.id
   WHERE c.id::text LIKE '01935000-0000-7000-8000-00000080030_';
  IF bad IS DISTINCT FROM 'IELTS 6.5 Evening 24, IELTS Foundation A 16, Kids Starters B 8, TOEIC 600 Weekend 16' THEN
    RAISE EXCEPTION 'seed: expected eight weeks of registers (24, 16, 8, 16), found %', bad;
  END IF;

  -- "Room 3 this week": one change of Foundation A's Thursday in the ninth week, another
  -- room than the series' and a note, at the series' time, not cancelled and not taken.
  SELECT count(*) INTO found
    FROM app.class_sessions r
    JOIN app.class_session_series s ON s.id = r.series_id
   WHERE r.id = '01935000-0000-7000-8000-000000001321'
     AND s.id = '01935000-0000-7000-8000-000000001315' AND r.series_date = t.starts_on + 59
     AND r.note = 'Room 3 this week' AND r.room = 'Room 3' AND s.room IS DISTINCT FROM 'Room 3'
     AND r.starts_at = (r.series_date + s.start_time) AT TIME ZONE s.time_zone
     AND r.cancelled_at IS NULL
     AND NOT EXISTS (SELECT 1 FROM app.attendance_marks a WHERE a.session_id = r.id);
  IF found <> 1 THEN
    RAISE EXCEPTION 'seed: the per-date change "Room 3 this week" (…1321) is missing or not as the deck draws it';
  END IF;

  -- Gia Bảo meets IELTS 6.5 Evening and Foundation A this week (Mon to Sun in the centre's zone).
  SELECT count(*) INTO found
    FROM app.class_session_series s
    JOIN app.class_members m ON m.class_id = s.class_id AND m.user_id = bao
    CROSS JOIN LATERAL (SELECT date_trunc('week', today)::date + (s.weekday - 1) AS on_date) AS d
   WHERE s.id::text LIKE '01935000-0000-7000-8000-00000000131_'
     AND d.on_date BETWEEN s.starts_on AND coalesce(s.ends_on, d.on_date);
  IF found <> 5 THEN
    RAISE EXCEPTION 'seed: expected Gia Bảo to have five sessions this week, found %', found;
  END IF;

  RAISE NOTICE 'seed: timetable holds';
END $$;

-- 14's colleague thread and student in no class (F2, T-F2.9), and the F2 live spec's three
-- people: Lan and Minh's one thread, stored low-first, written only by the pair as posting
-- writes it, holding Minh's PDF as the upload records it, and nothing unread on either side,
-- so the spec's first post makes the other's count exactly one; Hồ Ngọc Diệp, a student in
-- no class, tied to no one and with no thread, whom only F2's rule lets staff write to; and
-- Bùi Ngọc Mai, in Lan's IELTS 6.5 Evening and never taught by the Admin, whose thread with
-- the Admin reads "Teacher at the centre". Every id 14 fixes starts
-- 01935000-0000-7000-8000-00000140.
DO $$
DECLARE
  lan constant uuid := '01935000-0000-7000-8000-000000000601';
  minh constant uuid := '01935000-0000-7000-8000-000000000602';
  admin constant uuid := '01935000-0000-7000-8000-0000000000a1';
  diep constant uuid := '01935000-0000-7000-8000-000001400101';
  mai constant uuid := '01935000-0000-7000-8000-000000800109';
  thread constant uuid := '01935000-0000-7000-8000-000001400201';
  file constant uuid := '01935000-0000-7000-8000-000001400301';
  bad text;
  found integer;
BEGIN
  -- The pair: two enabled teachers who sign in with a password and open Messages.
  SELECT count(*) INTO found
    FROM app.users u JOIN app.roles r ON r.id = u.role_id
   WHERE u.id IN (lan, minh) AND r.builtin_key = 'teacher' AND u.disabled_at IS NULL
     AND u.password_hash IS NOT NULL AND NOT u.must_change_password;
  IF found <> 2 THEN
    RAISE EXCEPTION 'seed: expected Lan and Minh to be enabled teachers with a password, found %', found;
  END IF;

  -- Their one thread, low id first, as the first post's ON CONFLICT finds it.
  SELECT count(*) INTO found
    FROM app.conversations v
   WHERE v.kind = 'colleague' AND least(lan, minh) IN (v.colleague_low_id, v.colleague_high_id)
     AND greatest(lan, minh) IN (v.colleague_low_id, v.colleague_high_id);
  IF found <> 1 OR NOT EXISTS (
       SELECT 1 FROM app.conversations v
        WHERE v.id = thread AND v.kind = 'colleague' AND v.colleague_low_id = lan AND v.colleague_high_id = minh) THEN
    RAISE EXCEPTION 'seed: expected one colleague thread % of Lan (low) and Minh (high), found %', thread, found;
  END IF;

  -- Shaped as posting makes it: both write, only they do, last_message_at is the newest
  -- post, ids order the posts as their times do.
  IF (SELECT count(DISTINCT m.sender_id) FROM app.messages m WHERE m.conversation_id = thread) <> 2
     OR EXISTS (SELECT 1 FROM app.messages m WHERE m.conversation_id = thread AND m.sender_id <> ALL (ARRAY[lan, minh]))
     OR (SELECT v.last_message_at FROM app.conversations v WHERE v.id = thread)
        IS DISTINCT FROM (SELECT max(m.created_at) FROM app.messages m WHERE m.conversation_id = thread)
     OR EXISTS (SELECT 1 FROM app.messages a JOIN app.messages b ON b.conversation_id = a.conversation_id
                 WHERE a.conversation_id = thread AND a.id < b.id AND a.created_at >= b.created_at) THEN
    RAISE EXCEPTION 'seed: colleague thread % not shaped as posting makes it', thread;
  END IF;

  -- The PDF: a message of Minh's holds it, he uploaded it before he sent it, and the row is
  -- the upload's: its key, type, and a size and checksum the stored bytes would match.
  IF NOT EXISTS (
       SELECT 1 FROM app.message_attachments a
         JOIN app.messages m ON m.attachment_id = a.id AND m.conversation_id = thread AND m.sender_id = a.uploaded_by
        WHERE a.id = file AND a.uploaded_by = minh AND a.mime_type = 'application/pdf'
          AND a.storage_key = 'messages/' || a.id || '.pdf' AND a.original_filename LIKE '%.pdf'
          AND a.bytes = 672 AND encode(a.checksum_sha256, 'hex') = '8a7efad3855cb3f59ba0a3aa5b38b5021beced5e1bed59364996bf4ed07bbbc9'
          AND a.created_at <= m.created_at) THEN
    RAISE EXCEPTION 'seed: no PDF % of Minh''s in his thread with Lan, as the upload records it', file;
  END IF;

  -- Nothing unread on either side, and each pointer names a message of the thread.
  SELECT string_agg(reader.id::text, ', ') INTO bad
    FROM unnest(ARRAY[lan, minh]) AS reader(id)
   WHERE NOT EXISTS (SELECT 1 FROM app.conversation_reads r JOIN app.messages p ON p.id = r.last_read_message_id AND p.conversation_id = thread
                      WHERE r.conversation_id = thread AND r.user_id = reader.id)
      OR EXISTS (SELECT 1 FROM app.messages m
                  WHERE m.conversation_id = thread AND m.sender_id <> reader.id
                    AND m.id > coalesce((SELECT r.last_read_message_id FROM app.conversation_reads r
                                          WHERE r.conversation_id = thread AND r.user_id = reader.id),
                                        '00000000-0000-0000-0000-000000000000'::uuid));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: unread in the colleague thread for %', bad;
  END IF;

  -- Diệp: an enabled student who signs in with a password, in no class (archived or not),
  -- created by no one, tied to no one, in no thread.
  IF NOT EXISTS (
       SELECT 1 FROM app.users u JOIN app.roles r ON r.id = u.role_id
        WHERE u.id = diep AND u.email = 'diep.ho@quizzivy.com' AND r.builtin_key = 'student'
          AND u.disabled_at IS NULL AND u.password_hash IS NOT NULL AND NOT u.must_change_password
          AND u.created_by IS NULL) THEN
    RAISE EXCEPTION 'seed: diep.ho@quizzivy.com is not an enabled student with a password, created by no one';
  END IF;
  IF EXISTS (SELECT 1 FROM app.class_members WHERE user_id = diep)
     OR EXISTS (SELECT 1 FROM app.messaging_ties WHERE student_id = diep)
     OR EXISTS (SELECT 1 FROM app.conversations WHERE student_id = diep)
     OR EXISTS (SELECT 1 FROM app.messages WHERE sender_id = diep) THEN
    RAISE EXCEPTION 'seed: Diệp is in a class, tied to someone or in a thread';
  END IF;

  -- Mai: in Lan's IELTS 6.5 Evening and tied to her, never taught by the Admin (no tie, no
  -- class of the Admin's, no thread), so a post of the Admin's to her is the Admin's first
  -- and her side reads "Teacher at the centre".
  IF NOT EXISTS (
       SELECT 1 FROM app.users u JOIN app.roles r ON r.id = u.role_id
         JOIN app.class_members m ON m.user_id = u.id
         JOIN app.classes c ON c.id = m.class_id AND c.teacher_id = lan AND c.archived_at IS NULL
        WHERE u.id = mai AND u.email = 'ngocmai.bui@quizzivy.com' AND r.builtin_key = 'student'
          AND u.disabled_at IS NULL AND u.password_hash IS NOT NULL AND NOT u.must_change_password
          AND EXISTS (SELECT 1 FROM app.messaging_ties t WHERE t.staff_id = lan AND t.student_id = u.id)) THEN
    RAISE EXCEPTION 'seed: ngocmai.bui@quizzivy.com is not an enabled student of Lan''s class with a password';
  END IF;
  IF EXISTS (SELECT 1 FROM app.messaging_ties WHERE staff_id = admin AND student_id = mai)
     OR EXISTS (SELECT 1 FROM app.class_members m JOIN app.classes c ON c.id = m.class_id
                 WHERE m.user_id = mai AND c.teacher_id = admin)
     OR EXISTS (SELECT 1 FROM app.conversations WHERE kind = 'direct' AND staff_id = admin AND student_id = mai) THEN
    RAISE EXCEPTION 'seed: the Admin has taught Mai or has a thread with her';
  END IF;

  RAISE NOTICE 'seed: colleague thread holds';
END $$;

-- 15's results for Insights (R9, T-R9.13): IELTS 6.5 Evening's Gradebook in Term 3 is GB_COLS'
-- six columns with their weights (tests 60%, homework 40%), with every kind of cell, the deck's
-- eight at their values in 15's four columns, a voided attempt that would change a cell if it
-- counted and a graded cell beside an attempt waiting; both of Reports' periods hold results in
-- every class; the watch list gives each of its four students their own reason and no other;
-- Gia Bảo's Grades show scores, one being graded, one withheld and four skills. The periods
-- are Reports' "8 weeks" in the week 15 was seeded, the term's second Monday to today and the
-- eight weeks before, so the check holds while the term does: Reports itself moves a week on
-- each Monday (from the first, Lê Hoàng Nam's average has dropped too), and a fresh seed puts
-- the deck's list back. After the term the check fails; reset the database and seed again.
-- Every id 15 fixes starts 01935000-0000-7000-8000-00000150.
DO $$
DECLARE
  term constant uuid := '01935000-0000-7000-8000-000000001301';
  lan constant uuid := '01935000-0000-7000-8000-000000000601';
  evening constant uuid := '01935000-0000-7000-8000-000000800301';
  bao constant uuid := '01935000-0000-7000-8000-000000800104';
  mine constant text := '01935000-0000-7000-8000-00000150%';
  zone constant text := 'Asia/Ho_Chi_Minh';
  today constant date := (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date;
  range_from date;
  t app.terms;
  bad text;
  found int;
BEGIN
  SELECT * INTO t FROM app.terms WHERE id = term;
  range_from := t.starts_on + 7;
  IF today > t.ends_on THEN
    RAISE EXCEPTION 'seed: Term 3 ended on %, so 15''s results are of a past term: reset the database and seed again', t.ends_on;
  END IF;

  -- GB_COLS: the seeded assignments given to the class that close in Term 3, in close order.
  SELECT string_agg(x.title || ' ' || x.gradebook_category || ' ' || x.gradebook_weight, ', ' ORDER BY x.closes_at, x.id) INTO bad
    FROM (SELECT a.id, s.title, a.gradebook_category, a.gradebook_weight, a.closes_at
            FROM app.assignments a
            JOIN app.assignment_classes ac ON ac.assignment_id = a.id AND ac.class_id = evening
            JOIN app.tests s ON s.id = a.test_id
           WHERE a.id::text LIKE '01935000-%' AND a.published_at IS NOT NULL
             AND (a.closes_at AT TIME ZONE zone)::date BETWEEN t.starts_on AND t.ends_on) AS x;
  IF bad IS DISTINCT FROM 'Unit 1 Quiz test 10, Unit 2 Listening test 10, Vocabulary Quiz: Travel homework 20, '
                          'Writing Task 1 Practice test 15, Mid-term Reading Mock test 25, Present Perfect vs Past Simple homework 20' THEN
    RAISE EXCEPTION 'seed: IELTS 6.5 Evening''s Term 3 columns are %, not GB_COLS''s six (tests 60%%, homework 40%%)', bad;
  END IF;

  SELECT string_agg(a.id::text, ', ') INTO bad
    FROM app.assignments a
   WHERE a.id::text LIKE mine
     AND NOT (a.closes_at AT TIME ZONE zone)::date BETWEEN t.starts_on AND t.ends_on;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: 15''s assignment(s) closing outside Term 3: %', bad;
  END IF;

  -- The cells, as the Gradebook reads them from the seeded attempts: the best graded attempt
  -- not voided, else pending while one waits for grading, else missing.
  CREATE TEMP TABLE cells15 ON COMMIT DROP AS
  SELECT m.user_id AS student_id, a.id AS assignment_id, a.id::text LIKE mine AS ours,
         (SELECT max(100 * at.score_earned / at.score_total) FROM app.attempts at
           WHERE at.assignment_id = a.id AND at.student_id = m.user_id AND at.id::text LIKE '01935000-%'
             AND at.graded_at IS NOT NULL AND at.status <> 'voided') AS percent,
         EXISTS (SELECT 1 FROM app.attempts at
                  WHERE at.assignment_id = a.id AND at.student_id = m.user_id AND at.id::text LIKE '01935000-%'
                    AND at.graded_at IS NULL AND at.status IN ('submitted', 'timed_out')) AS waiting,
         (SELECT max(100 * at.score_earned / at.score_total) FROM app.attempts at
           WHERE at.assignment_id = a.id AND at.student_id = m.user_id AND at.id::text LIKE '01935000-%'
             AND at.status = 'voided') AS voided
    FROM app.class_members m
    JOIN app.assignment_classes ac ON ac.class_id = m.class_id
    JOIN app.assignments a ON a.id = ac.assignment_id AND a.id::text LIKE '01935000-%' AND a.published_at IS NOT NULL
                          AND (a.closes_at AT TIME ZONE zone)::date BETWEEN t.starts_on AND t.ends_on
   WHERE m.class_id = evening;

  SELECT string_agg(k.kind, ', ') INTO bad
    FROM (VALUES ('80 and over'), ('under 60'), ('60 to 80'), ('pending'), ('missing'), ('graded beside a waiting attempt'),
                 ('voided above the counted score')) AS k(kind)
   WHERE NOT EXISTS (
     SELECT 1 FROM cells15 c
      WHERE CASE k.kind
              WHEN '80 and over' THEN c.percent >= 80
              WHEN 'under 60' THEN c.percent < 60
              WHEN '60 to 80' THEN c.percent >= 60 AND c.percent < 80
              WHEN 'pending' THEN c.percent IS NULL AND c.waiting
              WHEN 'missing' THEN c.percent IS NULL AND NOT c.waiting
              WHEN 'graded beside a waiting attempt' THEN c.percent IS NOT NULL AND c.waiting AND c.ours
              ELSE c.voided > c.percent AND c.ours END);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: IELTS 6.5 Evening''s Gradebook has no cell %', bad;
  END IF;

  -- GB's eight in 15's four columns (Unit 1 Quiz, Unit 2 Listening, the vocabulary quiz,
  -- Present Perfect), "P" pending, "-" missing.
  SELECT string_agg(r.cells, ' | ' ORDER BY r.place) INTO bad
    FROM (SELECT v.place, string_agg(coalesce(round(c.percent, 1)::text, CASE WHEN c.waiting THEN 'P' ELSE '-' END), ' '
                                     ORDER BY a.closes_at) AS cells
            FROM (VALUES (1, 1), (2, 2), (3, 3), (4, 4), (5, 5), (6, 7), (7, 9), (8, 8)) AS v(place, n)
            JOIN cells15 c ON c.student_id = ('01935000-0000-7000-8000-0000008001' || lpad(to_hex(v.n), 2, '0'))::uuid AND c.ours
            JOIN app.assignments a ON a.id = c.assignment_id
           GROUP BY v.place) AS r;
  IF bad IS DISTINCT FROM '92.0 85.0 80.0 80.0 | 78.0 64.0 60.0 60.0 | 81.0 77.0 60.0 80.0 | 66.0 58.0 60.0 60.0 | '
                          '88.0 90.0 80.0 80.0 | 70.0 66.0 40.0 - | 74.0 80.0 60.0 60.0 | 95.0 92.0 100.0 100.0' THEN
    RAISE EXCEPTION 'seed: GB''s eight in 15''s columns read %', bad;
  END IF;

  -- Both periods of Reports' "8 weeks" in the week of the seed hold counted results and closed
  -- assignments in every one of the four classes: from the term's second Monday, and the eight
  -- weeks before.
  SELECT string_agg(c.name || ' ' || p.period, ', ' ORDER BY c.name, p.period) INTO bad
    FROM app.classes c
    CROSS JOIN (VALUES ('previous', range_from - 56, range_from - 1), ('current', range_from, today)) AS p(period, from_day, to_day)
   WHERE c.id::text LIKE '01935000-0000-7000-8000-00000080030_'
     AND NOT (EXISTS (SELECT 1 FROM app.attempts at
                        JOIN app.assignment_classes ac ON ac.assignment_id = at.assignment_id AND ac.class_id = c.id
                        JOIN app.class_members m ON m.class_id = c.id AND m.user_id = at.student_id
                       WHERE at.id::text LIKE mine AND at.graded_at IS NOT NULL AND at.status <> 'voided'
                         AND (at.submitted_at AT TIME ZONE zone)::date BETWEEN p.from_day AND p.to_day)
              AND EXISTS (SELECT 1 FROM app.assignments a
                            JOIN app.assignment_classes ac ON ac.assignment_id = a.id AND ac.class_id = c.id
                           WHERE a.id::text LIKE mine AND a.closes_at <= now()
                             AND (a.closes_at AT TIME ZONE zone)::date BETWEEN p.from_day AND p.to_day));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: no results or closed assignment in % of "8 weeks" from %', bad, range_from;
  END IF;

  -- The watch list over those periods, by Reports' rules (T-R9.4): each of the four meets their
  -- own reason and no other.
  WITH pupils AS (
    SELECT DISTINCT u.id, u.full_name, u.last_sign_in_at
      FROM app.class_members m JOIN app.users u ON u.id = m.user_id JOIN app.classes c ON c.id = m.class_id
     WHERE c.teacher_id = lan AND c.archived_at IS NULL AND u.disabled_at IS NULL
       AND u.role_id IN (SELECT r.id FROM app.student_like_roles r)
  ), pairs AS (
    SELECT DISTINCT m.user_id AS student_id, a.id AS assignment_id
      FROM app.assignment_classes ac
      JOIN app.classes c ON c.id = ac.class_id AND c.teacher_id = lan AND c.archived_at IS NULL
      JOIN app.assignments a ON a.id = ac.assignment_id AND a.published_at IS NOT NULL
      JOIN app.class_members m ON m.class_id = ac.class_id
     WHERE m.user_id IN (SELECT id FROM pupils)
  ), counted AS (
    SELECT DISTINCT ON (at.student_id, at.assignment_id, (at.submitted_at AT TIME ZONE zone)::date >= range_from) at.student_id,
           ((at.submitted_at AT TIME ZONE zone)::date >= range_from) AS current,
           100 * at.score_earned / nullif(at.score_total, 0) AS percent
      FROM app.attempts at JOIN pairs p ON p.student_id = at.student_id AND p.assignment_id = at.assignment_id
     WHERE at.graded_at IS NOT NULL AND at.status <> 'voided'
       AND (at.submitted_at AT TIME ZONE zone)::date BETWEEN range_from - 56 AND today
     ORDER BY at.student_id, at.assignment_id, ((at.submitted_at AT TIME ZONE zone)::date >= range_from),
              at.score_earned / nullif(at.score_total, 0) DESC NULLS LAST
  ), reasons AS (
    SELECT x.full_name,
           (SELECT count(*) FILTER (WHERE NOT c.current) >= 2 AND count(*) FILTER (WHERE c.current) >= 2
                   AND avg(c.percent) FILTER (WHERE NOT c.current) - avg(c.percent) FILTER (WHERE c.current) >= 10
              FROM counted c WHERE c.student_id = x.id) AS dropped,
           (SELECT count(*) >= 2 FROM app.attempts at JOIN pairs p ON p.student_id = at.student_id AND p.assignment_id = at.assignment_id
             WHERE at.student_id = x.id AND at.flagged AND at.status <> 'voided'
               AND (at.submitted_at AT TIME ZONE zone)::date BETWEEN range_from AND today) AS flagged,
           (SELECT count(*) >= 2
              FROM pairs p
              JOIN app.assignments a ON a.id = p.assignment_id
              LEFT JOIN app.assignment_student_overrides o ON o.assignment_id = a.id AND o.student_id = p.student_id
             WHERE p.student_id = x.id
               AND greatest(least(a.closed_at, a.closes_at), o.closes_at) <= now()
               AND (greatest(least(a.closed_at, a.closes_at), o.closes_at) AT TIME ZONE zone)::date BETWEEN range_from AND today
               AND NOT EXISTS (SELECT 1 FROM app.attempts h
                                WHERE h.assignment_id = a.id AND h.student_id = x.id AND h.status IN ('submitted', 'timed_out', 'graded')
                                  AND h.submitted_at <= greatest(least(a.closed_at, a.closes_at), o.closes_at))) AS missed,
           x.last_sign_in_at IS NULL AS never
      FROM pupils x
     WHERE x.id IN ('01935000-0000-7000-8000-000000800107', '01935000-0000-7000-8000-000000800102',
                    '01935000-0000-7000-8000-00000080010a', '01935000-0000-7000-8000-000000800106')
  )
  SELECT string_agg(r.full_name || ':' || concat_ws('+', CASE WHEN r.dropped THEN 'dropped' END, CASE WHEN r.flagged THEN 'flagged' END,
                                                    CASE WHEN r.missed THEN 'missed' END, CASE WHEN r.never THEN 'never' END),
                    ', ' ORDER BY r.full_name) INTO bad
    FROM reasons r;
  IF bad IS DISTINCT FROM 'Đặng Quốc Huy:dropped, Hoàng Đức Minh:never, Lê Hoàng Nam:flagged, Ngô Thanh Tùng:missed' THEN
    RAISE EXCEPTION 'seed: the watch list''s four read % over % to %, not one reason each', bad, range_from, today;
  END IF;

  -- repKpis' "Active students −3": Gia Sơn, Vũ Quang Uyên and Đỗ Quang Dương were in the app
  -- nine days ago and not since.
  SELECT string_agg(u.email, ', ') INTO bad
    FROM app.users u
   WHERE u.email IN ('hocvien.kids.51@quizzivy.com', 'hocvien.foundation.25@quizzivy.com', 'hocvien.toeic600.41@quizzivy.com')
     AND (EXISTS (SELECT 1 FROM app.user_activity_days d WHERE d.user_id = u.id AND d.day > today - 9)
          OR NOT EXISTS (SELECT 1 FROM app.user_activity_days d WHERE d.user_id = u.id AND d.day = today - 9));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: % active this week or not last week', bad;
  END IF;

  -- Đức Minh: never signed in, no activity, and every assignment of his classes in the term
  -- waits for him until its last day.
  SELECT count(*) INTO found
    FROM app.assignments a
    JOIN app.assignment_classes ac ON ac.assignment_id = a.id
    JOIN app.class_members m ON m.class_id = ac.class_id AND m.user_id = '01935000-0000-7000-8000-000000800106'
   WHERE a.id::text LIKE '01935000-%' AND a.published_at IS NOT NULL
     AND (a.closes_at AT TIME ZONE zone)::date BETWEEN t.starts_on AND t.ends_on
     AND NOT EXISTS (SELECT 1 FROM app.attempts at WHERE at.assignment_id = a.id AND at.student_id = m.user_id)
     AND NOT EXISTS (SELECT 1 FROM app.assignment_student_overrides o
                      WHERE o.assignment_id = a.id AND o.student_id = m.user_id
                        AND (o.closes_at AT TIME ZONE zone)::date = t.ends_on);
  IF found <> 0 OR EXISTS (SELECT 1 FROM app.user_activity_days WHERE user_id = '01935000-0000-7000-8000-000000800106') THEN
    RAISE EXCEPTION 'seed: Hoàng Đức Minh has % assignment(s) without an extension to the term''s end, or activity', found;
  END IF;

  -- Gia Bảo's Grades, one item per assignment he handed in, as T-R9.5 picks them, a course's
  -- tests left out (R10): scores shown
  -- in both his classes, one being graded, one withheld, four skills over the shown ones.
  WITH handed AS (
    SELECT at.*, a.review_show_score AND (a.review_release = 'on_submit' OR now() >= least(a.closed_at, a.closes_at)) AS shows,
           (SELECT ac.class_id FROM app.assignment_classes ac JOIN app.class_members m ON m.class_id = ac.class_id AND m.user_id = bao
             WHERE ac.assignment_id = a.id LIMIT 1) AS class_id
      FROM app.attempts at JOIN app.assignments a ON a.id = at.assignment_id AND a.course_lesson_id IS NULL
     WHERE at.student_id = bao AND at.status IN ('submitted', 'timed_out', 'graded')
  ), items AS (
    SELECT h.assignment_id, h.class_id,
           bool_or(h.shows AND h.graded_at IS NOT NULL) AS scored,
           bool_or(NOT h.shows) AS withheld,
           bool_or(h.graded_at IS NULL) AS waiting
      FROM handed h GROUP BY h.assignment_id, h.class_id
  )
  SELECT concat_ws(', ',
           'scored ' || count(*) FILTER (WHERE scored),
           'classes ' || count(DISTINCT class_id) FILTER (WHERE scored),
           'waiting ' || count(*) FILTER (WHERE NOT scored AND NOT withheld AND waiting),
           'withheld ' || count(*) FILTER (WHERE NOT scored AND withheld),
           'skills ' || (SELECT count(DISTINCT q.skill)
                           FROM handed h
                           JOIN app.test_version_sections s ON s.test_version_id = h.test_version_id
                           JOIN app.test_version_questions q ON q.test_version_section_id = s.id
                          WHERE h.shows AND h.graded_at IS NOT NULL AND q.skill IS NOT NULL))
    INTO bad FROM items;
  IF bad IS DISTINCT FROM 'scored 7, classes 2, waiting 1, withheld 1, skills 4' THEN
    RAISE EXCEPTION 'seed: Gia Bảo''s Grades read %, not seven scores across his two classes, one being graded, one withheld and four skills', bad;
  END IF;

  -- 15's attempts as submit and grading leave them: the score is the sum of the answers, a
  -- voided one has its reason, a waiting one a hand-marked answer not marked yet.
  SELECT string_agg(a.id::text, ', ') INTO bad
    FROM app.attempts a
   WHERE a.id::text LIKE mine
     AND (a.score_earned IS DISTINCT FROM (SELECT coalesce(sum(x.final_score), 0) FROM app.attempt_answers x WHERE x.attempt_id = a.id)
          OR (a.status = 'graded') <> (a.graded_at IS NOT NULL AND a.status <> 'voided')
          OR (a.status = 'submitted' AND NOT EXISTS (SELECT 1 FROM app.attempt_answers x
                                                     WHERE x.attempt_id = a.id AND x.requires_manual AND x.manual_score IS NULL))
          OR a.submitted_at > now() OR a.started_at >= a.submitted_at OR a.submitted_at > a.deadline_at
          OR a.submitted_at < (SELECT s.opens_at FROM app.assignments s WHERE s.id = a.assignment_id)
          OR a.submitted_at > (SELECT s.closes_at FROM app.assignments s WHERE s.id = a.assignment_id));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: 15''s attempt(s) not as submit and grading leave them: %', bad;
  END IF;

  RAISE NOTICE 'seed: insights hold';
END $$;

-- 16's Learn (T-R10.21): the lists and courses are the decks', and what students did is what
-- the product lets them do. Who needs a look moves with the days, so it is not checked here.
DO $$
DECLARE
  mine constant text := '01935000-0000-7000-8000-00000160%';
  reading constant uuid := '01935000-0000-7000-8000-000001600201';
  bao constant uuid := '01935000-0000-7000-8000-000000800104';
  bad text;
BEGIN
  SELECT string_agg(l.name || ' ' || x.words, ', ' ORDER BY l.id) INTO bad
    FROM app.word_lists l CROSS JOIN LATERAL (SELECT count(*) AS words FROM app.words w WHERE w.list_id = l.id) x
   WHERE l.id::text LIKE mine;
  IF bad IS DISTINCT FROM 'Travel & transport 32, Academic Word List · Sublist 1 60, Environment 28, Phrasal verbs with get 20, Kids · Animals 24, Unit 1 word list 18, Phrasal verbs with take 10' THEN
    RAISE EXCEPTION 'seed: 16''s word lists are %, not VOCAB''s five, the course''s and Minh''s', bad;
  END IF;

  SELECT string_agg(c.title || ' ' || x.units || '/' || x.lessons, ', ' ORDER BY c.id) INTO bad
    FROM app.courses c
    CROSS JOIN LATERAL (SELECT count(DISTINCT u.id) AS units, count(l.id) AS lessons
                          FROM app.course_units u LEFT JOIN app.course_lessons l ON l.unit_id = u.id WHERE u.course_id = c.id) x
   WHERE c.id::text LIKE mine;
  IF bad IS DISTINCT FROM 'IELTS Reading Foundations 4/13, IELTS Listening Essentials 5/18, TOEIC Grammar Sprint 4/16, Kids Starters: Everyday English 8/32, Pronunciation Basics 2/4' THEN
    RAISE EXCEPTION 'seed: 16''s courses are %, not COURSES'' four and Minh''s', bad;
  END IF;

  IF (SELECT count(DISTINCT l.kind) FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id WHERE u.course_id = reading AND l.status = 'published') <> 5
     OR (SELECT count(DISTINCT starts_on) FROM app.course_classes WHERE course_id = reading) <> 2 THEN
    RAISE EXCEPTION 'seed: IELTS Reading Foundations has not a lesson of every kind, or not two classes with different starts';
  END IF;

  -- A lesson opens when the ones before it are done, and a student does a course of their class.
  WITH finished AS (
    SELECT lesson_id, student_id, completed_at FROM app.lesson_progress
    UNION ALL
    SELECT a.course_lesson_id, at.student_id, at.submitted_at FROM app.attempts at JOIN app.assignments a ON a.id = at.assignment_id
     WHERE a.course_lesson_id IS NOT NULL AND at.status IN ('submitted', 'timed_out', 'graded')
  ), outline AS (
    SELECT l.id, u.course_id, row_number() OVER (PARTITION BY u.course_id ORDER BY u.ordinal, l.ordinal) AS pos
      FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
     WHERE u.course_id::text LIKE mine AND l.status = 'published'
  ), steps AS (
    SELECT o.course_id, f.student_id, f.completed_at, o.pos,
           row_number() OVER w AS nth, lag(f.completed_at) OVER w AS before
      FROM finished f JOIN outline o ON o.id = f.lesson_id
    WINDOW w AS (PARTITION BY o.course_id, f.student_id ORDER BY o.pos)
  )
  SELECT string_agg(s.course_id || '/' || s.student_id || ' at ' || s.pos, ', ') INTO bad FROM steps s
   WHERE s.pos <> s.nth OR s.completed_at <= s.before
      OR NOT EXISTS (SELECT 1 FROM app.course_classes cc JOIN app.class_members m ON m.class_id = cc.class_id
                      WHERE cc.course_id = s.course_id AND m.user_id = s.student_id);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: lesson(s) done out of order or outside the student''s courses: %', bad;
  END IF;

  SELECT string_agg(l.id::text, ', ') INTO bad
    FROM app.course_lessons l JOIN app.course_units u ON u.id = l.unit_id
   WHERE u.course_id = reading AND l.kind = 'test' AND l.status = 'published'
     AND (SELECT count(*) FROM app.assignments a JOIN app.assignment_classes ac ON ac.assignment_id = a.id
           WHERE a.course_lesson_id = l.id AND a.published_at IS NOT NULL) <> 2;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: test lesson(s) not given to both classes: %', bad;
  END IF;

  SELECT string_agg(r.student_id::text, ', ') INTO bad
    FROM app.word_reviews r JOIN app.words w ON w.id = r.word_id
   WHERE w.list_id::text LIKE mine
     AND (r.first_reviewed_at > r.last_reviewed_at OR r.last_reviewed_at > now()
          OR NOT EXISTS (SELECT 1 FROM app.practice_days d WHERE d.student_id = r.student_id
                          AND d.day = (r.last_reviewed_at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date));
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: word review(s) in the future, out of order or on no day of practice: %', bad;
  END IF;

  SELECT string_agg(l.name || ' ' || x.known, ', ' ORDER BY l.id) INTO bad
    FROM app.word_lists l
    CROSS JOIN LATERAL (SELECT count(*) AS known FROM app.word_reviews r JOIN app.words w ON w.id = r.word_id
                         WHERE w.list_id = l.id AND r.student_id = bao AND r.interval_days >= 7 AND r.last_grade > 1) x
   WHERE l.id IN ('01935000-0000-7000-8000-000001600102', '01935000-0000-7000-8000-000001600103');
  IF bad IS DISTINCT FROM 'Academic Word List · Sublist 1 22, Environment 15' THEN
    RAISE EXCEPTION 'seed: Gia Bảo knows %, not DECKS'' 22 and 15', bad;
  END IF;

  RAISE NOTICE 'seed: Learn holds';
END $$;

-- Consultation requests (17): more than two pages of the list, and every value its filters and
-- cells draw.
DO $$
DECLARE
  found integer;
  bad text;
BEGIN
  SELECT count(*) INTO found FROM app.leads WHERE id::text LIKE '01935000-0000-7000-8000-00000170%';
  IF found <= 20 THEN
    RAISE EXCEPTION 'seed: expected more than two pages of consultation requests, found %', found;
  END IF;

  SELECT string_agg(x.kind || ' ' || x.value, ', ') INTO bad
    FROM (VALUES ('status', 'new'), ('status', 'contacted'), ('status', 'closed'),
                 ('course_for', 'self'), ('course_for', 'child'), ('course_for', 'company'),
                 ('call_time', 'any'), ('call_time', 'morning'), ('call_time', 'afternoon'), ('call_time', 'evening'),
                 ('interest', 'ielts'), ('interest', 'toeic'), ('interest', 'communication'), ('interest', 'kids'), ('interest', 'business')
         ) AS x(kind, value)
   WHERE NOT EXISTS (
     SELECT 1 FROM app.leads l
      WHERE CASE x.kind WHEN 'status' THEN l.status = x.value
                        WHEN 'course_for' THEN l.course_for = x.value
                        WHEN 'call_time' THEN l.call_time = x.value
                        ELSE x.value = ANY (l.interests) END);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: no consultation request with %', bad;
  END IF;

  SELECT string_agg(l.id::text, ', ') INTO bad FROM app.leads l
   WHERE l.id::text LIKE '01935000-0000-7000-8000-00000170%' AND (l.status = 'new') <> (l.handled_by IS NULL AND l.handled_at IS NULL);
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'seed: consultation request(s) handled while new, or not new and handled by no one: %', bad;
  END IF;

  RAISE NOTICE 'seed: consultation requests hold';
END $$;
