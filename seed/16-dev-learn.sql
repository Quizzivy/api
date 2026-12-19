-- Development seed, part sixteen: Learn (R10, T-R10.21), shaped like the Teacher deck's COURSES,
-- UNITS, VOCAB and WORDS and the Student deck's COURSES, UNITS, DECKS and CARDS.
--
-- Relies on 06 (Trần Thị Lan, …000000000601, and Lê Văn Minh, giaovien2), 08 (her four classes,
-- …0000008003NN, their members, …0000008001NN named and …0000008002NN fillers, and three of her
-- recordings), 09 (Ngô Thu Trang) and 15 (who has signed in, and who has been away). It adds no
-- account, class or member, so no messaging tie.
--
-- Word lists, all Lan's but the last:
--   Travel & transport               32 words  TOEIC 600 Weekend and Kids Starters B
--   Academic Word List · Sublist 1   60 words  IELTS 6.5 Evening
--   Environment                      28 words  IELTS Foundation A
--   Phrasal verbs with get           20 words  no class (the Student deck gives it to one)
--   Kids · Animals                   24 words  Kids Starters B
--   Unit 1 word list                 18 words  no class: the flashcards lesson of the first course
--   Phrasal verbs with take          10 words  Minh's, shared with Lan (Can edit)
-- WORDS' first twelve travel words are known by the share of students it gives each; the last
-- two were added yesterday, so nobody has met them. Nguyễn Gia Bảo knows 15 of Environment's 28
-- with CARDS' six among the eight due, and 22 of the Academic list's 60 with four due.
--
-- Courses:
--   IELTS Reading Foundations        UNITS' four units: skimming, with a lesson of every kind it
--                                    draws; True / False / Not Given after it, with the draft
--                                    Practice set B; Matching headings after that, with the
--                                    listening lesson; Summary completion on a date, ten days on.
--                                    IELTS 6.5 Evening takes it at its own pace since four weeks
--                                    ago, IELTS Foundation A a unit a week since ten days ago
--   IELTS Listening Essentials       5 units, 18 lessons, IELTS Foundation A
--   TOEIC Grammar Sprint             4 units, 16 lessons, TOEIC 600 Weekend
--   Kids Starters: Everyday English  8 units, 32 lessons, a draft with no class
--   Pronunciation Basics             Minh's, shared with Lan (Can use): 2 units, 4 lessons
-- For Gia Bảo the first course is one unit done, one open, one after Unit 2 and one on a date,
-- as UNITS draws it, and he is in Unit 4 of the listening course.
--
-- Lessons are done in their order, since one opens the next. LESSONS' figures for IELTS 6.5
-- Evening are 24, 22, 20, 21, where nobody could take the test before the words; here they fall:
-- 23, 22, 21, 20, then 19, 17, 15, then 6, 4, 2, and Hoàng Đức Minh, who has never signed in,
-- has done none. A test lesson is done by a marked paper of its assignment.
--
-- Who needs a look in the first course, on the day of the seed:
--   IELTS 6.5 Evening    Đức Minh has not started; Ngô Thanh Tùng has stood at the video
--                        of Unit 2 for six days
--   IELTS Foundation A   hocvien.foundation.17 has not started; .25, away since nine days ago,
--                        stands at the second lesson; .24 is one unit behind the class's week
-- Everybody else did their last lesson one or two days before. Standing still counts from three
-- days, so from the next day on more of them read as stopped; a fresh seed puts this back.
--
-- The videos and the new recording are rows without an object behind them, like 08's files.
-- Dates are relative to the first seed. Rows that exist are left as they are: everything that
-- hangs on a student's days is written once, with the classes' hold on the courses and lists.
-- Fixed ids …00000160 + a kind + a number (pg_temp.sid); pg_temp.did derives the rest from a
-- label. Kinds: 1 word lists, 2 courses, 3 units (course * 16 + unit), 4 the first course's
-- lessons (unit * 16 + lesson), 5 tests, 6 versions, 7 media, 8 assignments (by test), 9 grants.
-- The whole file is one transaction.

BEGIN;

DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM app.classes WHERE id = '01935000-0000-7000-8000-000000800301')
     OR NOT EXISTS (SELECT 1 FROM app.assignments WHERE id = '01935000-0000-7000-8000-000001500801') THEN
    RAISE EXCEPTION 'seed 16: Lan''s classes (08) or the Insights results (15) are missing; apply every seed in order';
  END IF;
END $$;

CREATE FUNCTION pg_temp.sid(kind int, n int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT ('01935000-0000-7000-8000-00000160' || lpad(to_hex(kind), 2, '0') || lpad(to_hex(n), 2, '0'))::uuid
$$;

CREATE FUNCTION pg_temp.did(label text) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT ('01935000-0000-7000-8000-' || substr(md5('16-dev-learn:' || label), 1, 12))::uuid
$$;

CREATE FUNCTION pg_temp.lan() RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$ SELECT '01935000-0000-7000-8000-000000000601'::uuid $$;

CREATE FUNCTION pg_temp.minh() RETURNS uuid
LANGUAGE sql STABLE AS $$ SELECT id FROM app.users WHERE email = 'giaovien2@quizzivy.com' $$;

CREATE FUNCTION pg_temp.trang() RETURNS uuid
LANGUAGE sql STABLE AS $$ SELECT id FROM app.users WHERE email = 'trang.ngo@quizzivy.com' $$;

-- 08's ids: classes and media by number.
CREATE FUNCTION pg_temp.s08(kind int, n int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT ('01935000-0000-7000-8000-00000080' || lpad(to_hex(kind), 2, '0') || lpad(to_hex(n), 2, '0'))::uuid
$$;

-- A student's code, as in 15: 08's named student n is n (1 to 10), its filler n is 16 + n.
CREATE FUNCTION pg_temp.stu(code int) RETURNS uuid
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE WHEN code <= 16 THEN pg_temp.s08(1, code) ELSE pg_temp.s08(2, code - 16) END
$$;

-- The centre's day, and hm on the day `back` days before it.
CREATE FUNCTION pg_temp.today() RETURNS date
LANGUAGE sql STABLE AS $$ SELECT (now() AT TIME ZONE 'Asia/Ho_Chi_Minh')::date $$;

CREATE FUNCTION pg_temp.ago(back int, hm text) RETURNS timestamptz
LANGUAGE sql STABLE AS $$ SELECT ((pg_temp.today() - back) + hm::time) AT TIME ZONE 'Asia/Ho_Chi_Minh' $$;

-- A lesson's text: a block a line, a heading where the line starts with "# ".
CREATE FUNCTION pg_temp.doc(body text) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
  SELECT jsonb_build_object('format', 'semantic_v1', 'blocks', jsonb_agg(
           CASE WHEN line LIKE '# %' THEN jsonb_build_object('type', 'heading', 'level', 2) ELSE jsonb_build_object('type', 'paragraph') END
           || jsonb_build_object('content', jsonb_build_array(jsonb_build_object('type', 'text', 'text', ltrim(line, '# '), 'marks', '[]'::jsonb)))
           ORDER BY i))
    FROM string_to_table(body, E'\n') WITH ORDINALITY AS l(line, i)
$$;

-- -------------------------------------------------------------- word lists
INSERT INTO app.word_lists (id, owner_id, name, level, description, created_by, created_at, updated_at)
SELECT pg_temp.sid(1, v.n), v.owner, v.name, v.level, v.description, v.owner, pg_temp.ago(v.made, '09:00'), pg_temp.ago(v.edited, '09:00')
  FROM (VALUES
    (1, pg_temp.lan(),  'Travel & transport',             'a2',     'Từ vựng đi lại, sân bay và nhà ga.',                28, 2),
    (2, pg_temp.lan(),  'Academic Word List · Sublist 1', 'b2',     '60 từ học thuật thường gặp nhất.',                  28, 7),
    (3, pg_temp.lan(),  'Environment',                    'b1',     'Chủ đề môi trường cho phần đọc và nói.',            18, 3),
    (4, pg_temp.lan(),  'Phrasal verbs with get',         'b1',     NULL,                                                5,  1),
    (5, pg_temp.lan(),  'Kids · Animals',                 'pre_a1', 'Con vật quen thuộc cho lớp thiếu nhi.',             29, 14),
    (6, pg_temp.lan(),  'Unit 1 word list',               'b1',     'Từ cần biết cho Unit 1 của IELTS Reading Foundations.', 29, 20),
    (7, pg_temp.minh(), 'Phrasal verbs with take',        'b1',     'Dùng cho phần nói Part 1.',                         12, 4)
  ) AS v(n, owner, name, level, description, made, edited)
ON CONFLICT (id) DO NOTHING;

-- list, ordinal, term, part of speech (n, v, adj, adv, pv), meaning, example.
CREATE TEMP TABLE vocab (l int, o int, term text, pos text, meaning text, example text) ON COMMIT DROP;
INSERT INTO vocab VALUES
  (1, 0, 'departure', 'n', 'sự khởi hành', 'Check the departure board for your gate.'),
  (1, 1, 'itinerary', 'n', 'lịch trình', 'She emailed us the full itinerary.'),
  (1, 2, 'commute', 'v', 'đi lại hằng ngày', 'I commute to work by bus.'),
  (1, 3, 'fare', 'n', 'giá vé', 'The bus fare went up this year.'),
  (1, 4, 'delay', 'n', 'sự chậm trễ', 'There is a 20-minute delay on platform 4.'),
  (1, 5, 'board', 'v', 'lên (tàu, xe, máy bay)', 'Passengers may now board the plane.'),
  (1, 6, 'luggage', 'n', 'hành lý', 'Keep your luggage with you at all times.'),
  (1, 7, 'round trip', 'n', 'vé khứ hồi', 'A round trip is cheaper than two singles.'),
  (1, 8, 'check in', 'pv', 'làm thủ tục', 'Please check in two hours before your flight.'),
  (1, 9, 'destination', 'n', 'điểm đến', 'Our final destination is Da Nang.'),
  (1, 10, 'platform', 'n', 'sân ga', 'The train leaves from platform 2.'),
  (1, 11, 'one-way', 'adj', 'một chiều', 'I only need a one-way ticket.'),
  (1, 12, 'arrival', 'n', 'sự đến nơi', 'Our arrival was an hour late.'),
  (1, 13, 'passenger', 'n', 'hành khách', 'Every passenger needs a ticket.'),
  (1, 14, 'boarding pass', 'n', 'thẻ lên máy bay', 'Show your boarding pass at the gate.'),
  (1, 15, 'passport', 'n', 'hộ chiếu', 'My passport expires in June.'),
  (1, 16, 'customs', 'n', 'hải quan', 'We waited an hour at customs.'),
  (1, 17, 'transfer', 'v', 'chuyển (tàu, xe)', 'You have to transfer at the next station.'),
  (1, 18, 'traffic jam', 'n', 'kẹt xe', 'We sat in a traffic jam for forty minutes.'),
  (1, 19, 'pedestrian', 'n', 'người đi bộ', 'This street is for pedestrians only.'),
  (1, 20, 'ferry', 'n', 'phà', 'The ferry crosses the river every half hour.'),
  (1, 21, 'harbour', 'n', 'bến cảng', 'The boats come into the harbour at dawn.'),
  (1, 22, 'direct', 'adj', 'thẳng, không quá cảnh', 'Is there a direct flight to Singapore?'),
  (1, 23, 'crowded', 'adj', 'đông đúc', 'The bus is always crowded at eight.'),
  (1, 24, 'set off', 'pv', 'khởi hành', 'We set off before sunrise.'),
  (1, 25, 'get off', 'pv', 'xuống (xe, tàu)', 'Get off at the third stop.'),
  (1, 26, 'seat belt', 'n', 'dây an toàn', 'Fasten your seat belt, please.'),
  (1, 27, 'timetable', 'n', 'giờ tàu, xe', 'The timetable changes in winter.'),
  (1, 28, 'souvenir', 'n', 'quà lưu niệm', 'He bought a souvenir for his sister.'),
  (1, 29, 'abroad', 'adv', 'ở nước ngoài', 'She has never travelled abroad.'),
  (1, 30, 'jet lag', 'n', 'mệt do lệch múi giờ', 'It took me three days to get over the jet lag.'),
  (1, 31, 'lay-by', 'n', 'chỗ đỗ xe ven đường', 'He stopped in a lay-by to check the map.'),
  (3, 0, 'sustainable', 'adj', 'bền vững', 'Cities need more sustainable ways to travel.'),
  (3, 1, 'emission', 'n', 'khí thải', 'Car emissions are the main cause of smog here.'),
  (3, 2, 'habitat', 'n', 'môi trường sống', 'The new dam destroyed the birds'' habitat.'),
  (3, 3, 'drought', 'n', 'hạn hán', 'The drought lasted for most of the summer.'),
  (3, 4, 'renewable', 'adj', 'tái tạo được', 'Wind is a renewable source of energy.'),
  (3, 5, 'deforestation', 'n', 'nạn phá rừng', 'Deforestation is changing the local climate.'),
  (3, 6, 'pollution', 'n', 'ô nhiễm', 'Air pollution is worse in winter.'),
  (3, 7, 'recycle', 'v', 'tái chế', 'We recycle glass and paper at school.'),
  (3, 8, 'waste', 'n', 'rác thải', 'The factory must treat its waste.'),
  (3, 9, 'climate', 'n', 'khí hậu', 'The climate in Da Lat is cool all year.'),
  (3, 10, 'endangered', 'adj', 'có nguy cơ tuyệt chủng', 'The saola is an endangered animal.'),
  (3, 11, 'species', 'n', 'loài', 'This forest is home to two hundred species of bird.'),
  (3, 12, 'flood', 'n', 'lũ lụt', 'The flood damaged hundreds of homes.'),
  (3, 13, 'fossil fuel', 'n', 'nhiên liệu hóa thạch', 'Coal is a fossil fuel.'),
  (3, 14, 'solar panel', 'n', 'tấm pin mặt trời', 'They put solar panels on the school roof.'),
  (3, 15, 'conserve', 'v', 'bảo tồn, tiết kiệm', 'Turn off the tap to conserve water.'),
  (3, 16, 'harmful', 'adj', 'có hại', 'Some sprays are harmful to bees.'),
  (3, 17, 'rainforest', 'n', 'rừng mưa', 'The rainforest takes in a lot of carbon.'),
  (3, 18, 'carbon footprint', 'n', 'lượng khí thải cá nhân', 'Flying less cuts your carbon footprint.'),
  (3, 19, 'global warming', 'n', 'sự nóng lên toàn cầu', 'Global warming is melting the ice.'),
  (3, 20, 'run out of', 'pv', 'dùng hết, cạn kiệt', 'Some towns may run out of clean water.'),
  (3, 21, 'cut down', 'pv', 'chặt hạ; giảm bớt', 'They cut down the old trees.'),
  (3, 22, 'litter', 'n', 'rác vứt bừa bãi', 'Volunteers picked up litter on the beach.'),
  (3, 23, 'soil', 'n', 'đất trồng', 'Rice needs rich soil.'),
  (3, 24, 'wildlife', 'n', 'động vật hoang dã', 'The road is dangerous for wildlife.'),
  (3, 25, 'reduce', 'v', 'giảm', 'We should reduce the plastic we use.'),
  (3, 26, 'environmentally', 'adv', 'về mặt môi trường', 'This is an environmentally friendly hotel.'),
  (3, 27, 'landfill', 'n', 'bãi chôn rác', 'Most of it ends up in a landfill.'),
  (4, 0, 'get up', 'pv', 'thức dậy', 'I get up at six on school days.'),
  (4, 1, 'get on', 'pv', 'lên xe; hòa hợp', 'She gets on well with her brother.'),
  (4, 2, 'get off', 'pv', 'xuống xe', 'We get off at the next stop.'),
  (4, 3, 'get over', 'pv', 'vượt qua, khỏi bệnh', 'He got over his cold in a week.'),
  (4, 4, 'get by', 'pv', 'xoay xở sống được', 'They get by on one salary.'),
  (4, 5, 'get through', 'pv', 'vượt qua; gọi được', 'I could not get through to the office.'),
  (4, 6, 'get away', 'pv', 'đi nghỉ; trốn thoát', 'We need to get away for a few days.'),
  (4, 7, 'get back', 'pv', 'trở về', 'What time did you get back last night?'),
  (4, 8, 'get in', 'pv', 'vào; đến nơi', 'Her train gets in at nine.'),
  (4, 9, 'get out of', 'pv', 'tránh việc phải làm', 'He always gets out of washing up.'),
  (4, 10, 'get together', 'pv', 'tụ họp', 'We get together every New Year.'),
  (4, 11, 'get along with', 'pv', 'hòa thuận với', 'Do you get along with your neighbours?'),
  (4, 12, 'get rid of', 'pv', 'bỏ đi', 'It is time to get rid of that old sofa.'),
  (4, 13, 'get round to', 'pv', 'cuối cùng cũng làm', 'I never got round to fixing the bike.'),
  (4, 14, 'get ahead', 'pv', 'tiến bộ, thành công', 'You have to work hard to get ahead.'),
  (4, 15, 'get behind', 'pv', 'chậm tiến độ', 'Do not get behind with your homework.'),
  (4, 16, 'get down to', 'pv', 'bắt tay vào làm', 'Let us get down to work.'),
  (4, 17, 'get across', 'pv', 'truyền đạt', 'She found it hard to get her idea across.'),
  (4, 18, 'get around', 'pv', 'đi lại', 'A bicycle is the best way to get around.'),
  (4, 19, 'get into', 'pv', 'bắt đầu thích; vào được', 'He got into photography last year.'),
  (5, 0, 'cat', 'n', 'con mèo', 'The cat is on the bed.'),
  (5, 1, 'dog', 'n', 'con chó', 'My dog is brown.'),
  (5, 2, 'bird', 'n', 'con chim', 'A bird can sing.'),
  (5, 3, 'fish', 'n', 'con cá', 'The fish is in the water.'),
  (5, 4, 'duck', 'n', 'con vịt', 'I can see a yellow duck.'),
  (5, 5, 'cow', 'n', 'con bò', 'The cow is big.'),
  (5, 6, 'horse', 'n', 'con ngựa', 'The horse can run.'),
  (5, 7, 'pig', 'n', 'con heo', 'The pig is pink.'),
  (5, 8, 'chicken', 'n', 'con gà', 'The chicken has two legs.'),
  (5, 9, 'sheep', 'n', 'con cừu', 'The sheep is white.'),
  (5, 10, 'goat', 'n', 'con dê', 'A goat eats grass.'),
  (5, 11, 'mouse', 'n', 'con chuột', 'The mouse is small.'),
  (5, 12, 'frog', 'n', 'con ếch', 'A frog can jump.'),
  (5, 13, 'spider', 'n', 'con nhện', 'A spider has eight legs.'),
  (5, 14, 'snake', 'n', 'con rắn', 'The snake is long.'),
  (5, 15, 'lizard', 'n', 'con thằn lằn', 'The lizard is on the wall.'),
  (5, 16, 'monkey', 'n', 'con khỉ', 'The monkey likes bananas.'),
  (5, 17, 'elephant', 'n', 'con voi', 'The elephant has big ears.'),
  (5, 18, 'tiger', 'n', 'con hổ', 'The tiger is orange and black.'),
  (5, 19, 'lion', 'n', 'con sư tử', 'The lion is sleeping.'),
  (5, 20, 'giraffe', 'n', 'hươu cao cổ', 'The giraffe is very tall.'),
  (5, 21, 'zebra', 'n', 'ngựa vằn', 'The zebra is black and white.'),
  (5, 22, 'hippo', 'n', 'hà mã', 'The hippo is in the river.'),
  (5, 23, 'crocodile', 'n', 'cá sấu', 'The crocodile has a big mouth.'),
  (6, 0, 'skim', 'v', 'đọc lướt', 'Skim the text before you read the questions.'),
  (6, 1, 'scan', 'v', 'đọc dò tìm', 'Scan the page for a date.'),
  (6, 2, 'gist', 'n', 'ý chính', 'Read once to get the gist.'),
  (6, 3, 'passage', 'n', 'đoạn văn', 'The passage has four paragraphs.'),
  (6, 4, 'paragraph', 'n', 'đoạn', 'Each paragraph has one main idea.'),
  (6, 5, 'heading', 'n', 'tiêu đề', 'Choose a heading for each paragraph.'),
  (6, 6, 'topic sentence', 'n', 'câu chủ đề', 'The topic sentence often comes first.'),
  (6, 7, 'detail', 'n', 'chi tiết', 'Do not stop at every detail.'),
  (6, 8, 'keyword', 'n', 'từ khóa', 'Underline the keywords in the question.'),
  (6, 9, 'figure', 'n', 'con số', 'The figures are in the second paragraph.'),
  (6, 10, 'glance', 'v', 'liếc nhìn', 'Glance at the title and the pictures.'),
  (6, 11, 'locate', 'v', 'xác định vị trí', 'Locate the name in the text.'),
  (6, 12, 'overall', 'adj', 'tổng thể', 'What is the overall message?'),
  (6, 13, 'purpose', 'n', 'mục đích', 'What is the writer''s purpose?'),
  (6, 14, 'ignore', 'v', 'bỏ qua', 'Ignore the words you do not know at first.'),
  (6, 15, 'predict', 'v', 'dự đoán', 'Predict what the text is about.'),
  (6, 16, 'summary', 'n', 'bản tóm tắt', 'Write a one-line summary.'),
  (6, 17, 'quickly', 'adv', 'nhanh', 'Read the first lines quickly.'),
  (7, 0, 'take off', 'pv', 'cất cánh; cởi ra', 'The plane took off on time.'),
  (7, 1, 'take up', 'pv', 'bắt đầu (một sở thích)', 'She took up swimming last year.'),
  (7, 2, 'take after', 'pv', 'giống (người thân)', 'He takes after his father.'),
  (7, 3, 'take back', 'pv', 'trả lại; rút lại', 'I take back what I said.'),
  (7, 4, 'take over', 'pv', 'tiếp quản', 'Her son took over the shop.'),
  (7, 5, 'take on', 'pv', 'nhận thêm (việc)', 'Do not take on too much.'),
  (7, 6, 'take out', 'pv', 'lấy ra; mời đi chơi', 'Take out your books, please.'),
  (7, 7, 'take in', 'pv', 'hiểu, tiếp thu', 'There was too much to take in.'),
  (7, 8, 'take apart', 'pv', 'tháo rời', 'He took the clock apart.'),
  (7, 9, 'take down', 'pv', 'ghi lại; gỡ xuống', 'Take down the address.');

-- The Academic list, "term|part of speech|meaning", with an example on the first twelve only.
INSERT INTO vocab
SELECT 2, (w.i - 1)::int, split_part(w.entry, '|', 1), split_part(w.entry, '|', 2), split_part(w.entry, '|', 3), nullif(split_part(w.entry, '|', 4), '')
  FROM unnest(ARRAY[
    'analyse|v|phân tích|The study analyses ten years of data.', 'approach|n|cách tiếp cận|We need a new approach to the problem.',
    'area|n|khu vực, lĩnh vực|This is a growing area of research.', 'assess|v|đánh giá|The test assesses reading and writing.',
    'assume|v|cho rằng, giả định|Do not assume that the writer agrees.', 'authority|n|chính quyền; thẩm quyền|The local authority closed the road.',
    'available|adj|có sẵn|The results are available online.', 'benefit|n|lợi ích|The benefits are clear.',
    'concept|n|khái niệm|The concept is easy to explain.', 'consist|v|bao gồm|The course consists of four units.',
    'constitute|v|cấu thành|Women constitute half of the team.', 'context|n|ngữ cảnh|Guess the meaning from the context.',
    'contract|n|hợp đồng', 'create|v|tạo ra', 'data|n|dữ liệu', 'define|v|định nghĩa', 'derive|v|bắt nguồn từ', 'distribute|v|phân phối',
    'economy|n|nền kinh tế', 'environment|n|môi trường', 'establish|v|thiết lập', 'estimate|v|ước tính', 'evident|adj|hiển nhiên', 'export|v|xuất khẩu',
    'factor|n|yếu tố', 'finance|n|tài chính', 'formula|n|công thức', 'function|n|chức năng', 'identify|v|nhận ra, xác định', 'income|n|thu nhập',
    'indicate|v|chỉ ra', 'individual|n|cá nhân', 'interpret|v|diễn giải', 'involve|v|liên quan, bao gồm', 'issue|n|vấn đề', 'labour|n|lao động',
    'legal|adj|hợp pháp', 'legislate|v|lập pháp', 'major|adj|chủ yếu, lớn', 'method|n|phương pháp', 'occur|v|xảy ra', 'percent|n|phần trăm',
    'period|n|giai đoạn', 'policy|n|chính sách', 'principle|n|nguyên tắc', 'proceed|v|tiến hành', 'process|n|quá trình', 'require|v|yêu cầu',
    'research|n|nghiên cứu', 'respond|v|phản hồi', 'role|n|vai trò', 'section|n|phần', 'sector|n|khu vực, ngành', 'significant|adj|đáng kể',
    'similar|adj|tương tự', 'source|n|nguồn', 'specific|adj|cụ thể', 'structure|n|cấu trúc', 'theory|n|lý thuyết', 'vary|v|thay đổi, khác nhau'
  ]) WITH ORDINALITY AS w(entry, i);

INSERT INTO app.words (id, list_id, ordinal, term, part_of_speech, meaning, example, created_at, updated_at)
SELECT pg_temp.did('word:' || v.l || ':' || v.o), pg_temp.sid(1, v.l), v.o, v.term,
       CASE v.pos WHEN 'n' THEN 'noun' WHEN 'v' THEN 'verb' WHEN 'adj' THEN 'adjective' WHEN 'adv' THEN 'adverb' ELSE 'phrasal_verb' END,
       v.meaning, v.example, x.at, x.at
  FROM vocab v
  CROSS JOIN LATERAL (SELECT CASE WHEN v.l = 1 AND v.o >= 30 THEN pg_temp.ago(1, '09:00') ELSE l.created_at END AS at
                        FROM app.word_lists l WHERE l.id = pg_temp.sid(1, v.l)) x
 WHERE NOT EXISTS (SELECT 1 FROM app.words w WHERE w.list_id = pg_temp.sid(1, v.l) AND (w.ordinal = v.o OR lower(w.term) = lower(v.term)))
ON CONFLICT (id) DO NOTHING;

-- ------------------------------------------------------------------- media
INSERT INTO app.media_assets
  (id, kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, created_at, owner_id, display_name)
SELECT pg_temp.sid(7, v.n), v.kind::app.media_kind, v.key, v.mime, v.bytes, v.seconds * 1000, v.name, sha256(convert_to(v.key, 'UTF8')),
       pg_temp.lan(), pg_temp.ago(29, '08:00'), pg_temp.lan(), v.name
  FROM (
    SELECT x.*, x.kind || '/' || pg_temp.sid(7, x.n) || CASE x.kind WHEN 'video' THEN '.mp4' ELSE '.mp3' END AS key,
           CASE x.kind WHEN 'video' THEN 'video/mp4' ELSE 'audio/mpeg' END AS mime
      FROM (VALUES
        (1, 'video', 41943040, 364, 'Scanning for numbers and names.mp4'),
        (2, 'video', 60817408, 541, 'Worked example · urban parks.mp4'),
        (3, 'audio', 4718592,  296, 'Teacher walkthrough · headings.mp3'),
        (4, 'video', 36700160, 312, 'How a map question works.mp4')
      ) AS x(n, kind, bytes, seconds, name)
  ) v
ON CONFLICT (id) DO NOTHING;

-- ------------------------------------------------------------------- tests
-- The four tests of the first course, published once, the draft as published. Every question
-- is a single choice worth a point, so a paper is marked as it is handed in.
CREATE TEMP TABLE new_tests (n int PRIMARY KEY) ON COMMIT DROP;

WITH written AS (
  INSERT INTO app.tests (id, title, description, status, current_version, last_published_version, created_by, owner_id, created_at, updated_at)
  SELECT pg_temp.sid(5, v.n), v.title, v.description, 'published', 1, 1, pg_temp.lan(), pg_temp.lan(), pg_temp.ago(29, '09:00'), pg_temp.ago(29, '15:00')
    FROM (VALUES
      (1, 'Check: skim a short article',             'Mười câu đọc lướt, cuối Unit 1 của IELTS Reading Foundations.'),
      (2, 'True / False / Not Given · Practice set A', 'Mười bốn câu True / False / Not Given về công viên đô thị.'),
      (3, 'Headings practice',                        'Mười hai câu chọn tiêu đề và ý chính.'),
      (4, 'Summary practice',                         'Mười câu hoàn thành tóm tắt, giới hạn số từ.')
    ) AS v(n, title, description)
  ON CONFLICT (id) DO NOTHING
  RETURNING id
)
INSERT INTO new_tests SELECT t.n FROM generate_series(1, 4) AS t(n) JOIN written w ON w.id = pg_temp.sid(5, t.n);

CREATE TEMP TABLE sections (t int PRIMARY KEY, title text, instructions text) ON COMMIT DROP;
INSERT INTO sections VALUES
  (1, 'A bus that waits for you',
   'Skim the article, then answer. In 2021 a small town in the north tried something new: a bus with no timetable. People ask for it by phone, and a computer plans one route for everyone who is waiting. In the first year the number of passengers doubled, and most of them were over sixty. The service costs the town more than the old buses did, but the mayor says it has brought people back to the shops in the centre. Two other towns plan to copy it next spring.'),
  (2, 'Urban parks',
   'Read the text. Choose True if the text says so, False if it says the opposite, Not given if it does not say. The city opened three parks between 2015 and 2020. The largest, Riverside, was built on an old factory site and took four years to finish. Entry is free every day, but the car park is not. A survey in 2022 found that people who lived near Riverside walked more than they had before. The survey did not ask children. The council has promised a fourth park, although it has not chosen a place for it.'),
  (3, 'The main idea of a paragraph', 'Choose the heading or the main idea that fits each paragraph or sentence best.'),
  (4, 'How tea reached Europe',
   'Complete the summary with words from the text. Dutch traders carried the first tea to Europe in 1610. It was expensive, so only rich families could buy it, and they kept it in locked boxes. Prices fell in the eighteenth century when taxes were cut, and tea became the daily drink of factory workers. Adding milk protected thin cups from the heat.');

CREATE TEMP TABLE spec (t int, q int, prompt text, opts text[], correct int) ON COMMIT DROP;
INSERT INTO spec VALUES
  (1, 1, 'What is the article mainly about?', '{A new kind of bus service,The price of petrol,A mayor''s election,A phone company}', 1),
  (1, 2, 'How do people ask for the bus?', '{At a shop,By phone,By letter,At the bus stop}', 2),
  (1, 3, 'What plans the route?', '{The driver,The mayor,A computer,The passengers}', 3),
  (1, 4, 'What happened to the number of passengers in the first year?', '{It fell,It stayed the same,It doubled,Nobody counted it}', 3),
  (1, 5, 'Who were most of the passengers?', '{School children,Tourists,Factory workers,People over sixty}', 4),
  (1, 6, 'How does the cost compare with the old buses?', '{It is higher,It is lower,It is the same,The article does not say}', 1),
  (1, 7, 'What good result does the mayor name?', '{Cleaner air,More people in the shops,Fewer accidents,New jobs}', 2),
  (1, 8, 'What will happen next spring?', '{The service will end,Two other towns will copy it,The price will rise,The town will buy trains}', 2),
  (1, 9, 'Which word best describes the writer''s tone?', '{Angry,Neutral,Frightened,Joking}', 2),
  (1, 10, 'Where would you most likely read this text?', '{In a local newspaper,In a cookbook,In a novel,On a ticket}', 1),
  (2, 1, 'The city opened three parks between 2015 and 2020.', '{True,False,Not given}', 1),
  (2, 2, 'Riverside is the smallest of the three parks.', '{True,False,Not given}', 2),
  (2, 3, 'Riverside was built where a factory used to be.', '{True,False,Not given}', 1),
  (2, 4, 'The factory made furniture.', '{True,False,Not given}', 3),
  (2, 5, 'Riverside took four years to finish.', '{True,False,Not given}', 1),
  (2, 6, 'Visitors pay to enter at weekends.', '{True,False,Not given}', 2),
  (2, 7, 'Parking a car at Riverside is free.', '{True,False,Not given}', 2),
  (2, 8, 'The car park has space for two hundred cars.', '{True,False,Not given}', 3),
  (2, 9, 'The survey took place in 2022.', '{True,False,Not given}', 1),
  (2, 10, 'People near Riverside walked less after it opened.', '{True,False,Not given}', 2),
  (2, 11, 'Children answered the survey.', '{True,False,Not given}', 2),
  (2, 12, 'The survey was paid for by the council.', '{True,False,Not given}', 3),
  (2, 13, 'The council has promised another park.', '{True,False,Not given}', 1),
  (2, 14, 'The place for the fourth park has been chosen.', '{True,False,Not given}', 2),
  (3, 1, 'Bees visit one flower in three that we eat the fruit of. Without them, many farms would have nothing to sell.', '{Why farms need bees,How honey is made,The life of a bee,Flowers in the city}', 1),
  (3, 2, 'The first trams were pulled by horses. Steam came next, and electricity ended both within twenty years.', '{The price of a tram ticket,How trams changed,Why horses are strong,Accidents in old cities}', 2),
  (3, 3, 'Some offices now close their doors at five and turn off the lights. Nobody is allowed to stay late.', '{A new kind of lamp,Why people lose jobs,Offices that stop late work,How to find an office}', 3),
  (3, 4, 'Drinking water before a meal helps some people eat less, but the effect is small and does not last.', '{Water cures illness,The best time for lunch,A small help for people who want to eat less,Why water is expensive}', 3),
  (3, 5, 'Which sentence is most likely to be a topic sentence?', '{For example it rained on Monday.,Cities are hotter than the land around them.,This was in 1998.,He agreed with her.}', 2),
  (3, 6, 'Maps were once drawn to show power. A king put his own country in the middle and made it large.', '{Maps as a sign of power,How to read a map,The oldest map,A king''s journey}', 1),
  (3, 7, 'The island has no cars. Goods travel by bicycle, and children walk to the only school.', '{A famous school,Life without cars,How to ride a bicycle,Holidays on an island}', 2),
  (3, 8, 'A heading should give the main idea, not …', '{the topic,a small detail,the message,the point}', 2),
  (3, 9, 'Reading aloud to children teaches them words they never hear in daily talk.', '{Buying books,Why reading aloud matters,Learning to speak slowly,Children''s games}', 2),
  (3, 10, 'Glass can be melted again and again without losing quality, while plastic gets weaker each time.', '{Why glass recycles better,How plastic was invented,The colour of glass,Dangerous windows}', 1),
  (3, 11, 'Where is the main idea of a paragraph most often found?', '{In the first sentence,In a number,In a name,In the longest word}', 1),
  (3, 12, 'Two headings look right. What should you do?', '{Choose the longer one,Choose the first one,Check which covers the whole paragraph,Leave it empty}', 3),
  (4, 1, 'The first tea was brought to Europe by ___ traders.', '{Dutch,English,French,Chinese}', 1),
  (4, 2, 'It arrived in ___.', '{1510,1610,1710,1810}', 2),
  (4, 3, 'At first only ___ families could buy it.', '{large,rich,foreign,farming}', 2),
  (4, 4, 'They kept it in ___ boxes.', '{paper,wooden,locked,open}', 3),
  (4, 5, 'Prices fell when ___ were cut.', '{taxes,trees,wages,ships}', 1),
  (4, 6, 'This happened in the ___ century.', '{sixteenth,seventeenth,eighteenth,nineteenth}', 3),
  (4, 7, 'Tea became the daily drink of factory ___.', '{owners,workers,doctors,guards}', 2),
  (4, 8, 'Milk protected thin ___ from the heat.', '{cups,hands,tables,leaves}', 1),
  (4, 9, '"No more than two words". Which answer is allowed?', '{the rich old families,rich families,very rich town families,families that were rich}', 2),
  (4, 10, 'Which word fits the grammar of "a ___ drink"?', '{day,daily,days,dailies}', 2);

INSERT INTO app.questions (id, type, prompt, points, tags, created_by, owner_id, created_at, updated_at, level, skill)
SELECT pg_temp.did('q:' || s.t || ':' || s.q), 'single_choice', s.prompt, 1, ARRAY['reading-foundations', 'reading'],
       pg_temp.lan(), pg_temp.lan(), pg_temp.ago(29, '09:00'), pg_temp.ago(29, '09:00'), 'b1', 'reading'
  FROM spec s JOIN new_tests n ON n.n = s.t;

INSERT INTO app.question_options (id, question_id, ordinal, text, is_correct)
SELECT pg_temp.did('o:' || s.t || ':' || s.q || ':' || o.i), pg_temp.did('q:' || s.t || ':' || s.q), o.i::int - 1, o.text, o.i = s.correct
  FROM spec s JOIN new_tests n ON n.n = s.t CROSS JOIN LATERAL unnest(s.opts) WITH ORDINALITY AS o(text, i);

INSERT INTO app.test_sections (id, test_id, ordinal, title, instructions)
SELECT pg_temp.did('s:' || x.t), pg_temp.sid(5, x.t), 0, x.title, x.instructions FROM sections x JOIN new_tests n ON n.n = x.t;

INSERT INTO app.test_section_questions (id, test_section_id, ordinal, question_id)
SELECT pg_temp.did('m:' || s.t || ':' || s.q), pg_temp.did('s:' || s.t), s.q - 1, pg_temp.did('q:' || s.t || ':' || s.q)
  FROM spec s JOIN new_tests n ON n.n = s.t;

INSERT INTO app.test_versions (id, test_id, version, total_points, published_at, published_by, delivery_version, change_note)
SELECT pg_temp.sid(6, s.t), pg_temp.sid(5, s.t), 1, count(*), pg_temp.ago(29, '15:00'), pg_temp.lan(), 'group_v1', 'Bản đầu tiên.'
  FROM spec s JOIN new_tests n ON n.n = s.t GROUP BY s.t;

INSERT INTO app.test_version_sections (id, test_version_id, ordinal, title, instructions)
SELECT pg_temp.did('vs:' || x.t), pg_temp.sid(6, x.t), 0, x.title, x.instructions FROM sections x JOIN new_tests n ON n.n = x.t;

INSERT INTO app.test_version_questions (id, test_version_section_id, ordinal, source_question_id, type, prompt, points, level, skill)
SELECT pg_temp.did('vq:' || s.t || ':' || s.q), pg_temp.did('vs:' || s.t), s.q - 1, pg_temp.did('q:' || s.t || ':' || s.q),
       'single_choice', s.prompt, 1, 'b1', 'reading'
  FROM spec s JOIN new_tests n ON n.n = s.t;

INSERT INTO app.test_version_options (id, test_version_question_id, ordinal, text, is_correct)
SELECT pg_temp.did('vo:' || s.t || ':' || s.q || ':' || o.i), pg_temp.did('vq:' || s.t || ':' || s.q), o.i::int - 1, o.text, o.i = s.correct
  FROM spec s JOIN new_tests n ON n.n = s.t CROSS JOIN LATERAL unnest(s.opts) WITH ORDINALITY AS o(text, i);

-- ----------------------------------------------------------------- courses
CREATE TEMP TABLE new_courses (n int PRIMARY KEY) ON COMMIT DROP;

WITH written AS (
  INSERT INTO app.courses (id, owner_id, title, level, description, status, created_by, created_at, updated_at)
  SELECT pg_temp.sid(2, v.n), v.owner, v.title, v.level, v.description, v.status, v.owner, pg_temp.ago(29, '10:00'), pg_temp.ago(v.edited, '10:00')
    FROM (VALUES
      (1, pg_temp.lan(),  'IELTS Reading Foundations',       'b1',     'Bốn chương kỹ năng đọc: đọc lướt, True / False / Not Given, tiêu đề và tóm tắt.', 'published', 2),
      (2, pg_temp.lan(),  'IELTS Listening Essentials',      'b1',     'Năm chương nghe: số, tên, chỉ đường, bài nói.',                                 'published', 6),
      (3, pg_temp.lan(),  'TOEIC Grammar Sprint',            'a2',     'Ngữ pháp TOEIC Part 5 trong bốn tuần.',                                         'published', 9),
      (4, pg_temp.lan(),  'Kids Starters: Everyday English', 'pre_a1', NULL,                                                                           'draft',     1),
      (5, pg_temp.minh(), 'Pronunciation Basics',            'a2',     'Âm khó với người Việt, mỗi bài vài phút.',                                      'published', 5)
    ) AS v(n, owner, title, level, description, status, edited)
  ON CONFLICT (id) DO NOTHING
  RETURNING id
)
INSERT INTO new_courses SELECT c.n FROM generate_series(1, 5) AS c(n) JOIN written w ON w.id = pg_temp.sid(2, c.n);

-- Units: course, unit, title, rule. The date of the only dated one is ten days on.
CREATE TEMP TABLE unit (c int, u int, title text, rule text, PRIMARY KEY (c, u)) ON COMMIT DROP;
INSERT INTO unit VALUES
  (1, 1, 'Skimming and scanning', 'open'), (1, 2, 'True / False / Not Given', 'after_previous'),
  (1, 3, 'Matching headings', 'after_previous'), (1, 4, 'Summary completion', 'on_date'),
  (2, 1, 'Numbers and spelling', 'open'), (2, 2, 'Names and places', 'after_previous'), (2, 3, 'Form completion', 'after_previous'),
  (2, 4, 'Directions and maps', 'after_previous'), (2, 5, 'A short talk', 'after_previous'),
  (3, 1, 'Verb tenses', 'open'), (3, 2, 'Word forms', 'after_previous'), (3, 3, 'Prepositions and conjunctions', 'after_previous'),
  (3, 4, 'Mixed practice', 'after_previous'),
  (4, 1, 'Hello!', 'open'), (4, 2, 'My family', 'after_previous'), (4, 3, 'At school', 'after_previous'), (4, 4, 'Animals', 'after_previous'),
  (4, 5, 'Food and drink', 'after_previous'), (4, 6, 'My house', 'after_previous'), (4, 7, 'Clothes', 'after_previous'), (4, 8, 'Let''s play', 'after_previous'),
  (5, 1, 'Final consonants', 'open'), (5, 2, 'Word stress', 'after_previous');

INSERT INTO app.course_units (id, course_id, ordinal, title, release_rule, release_on, created_at, updated_at)
SELECT pg_temp.sid(3, x.c * 16 + x.u), pg_temp.sid(2, x.c), x.u - 1, x.title, x.rule, CASE WHEN x.rule = 'on_date' THEN pg_temp.today() + 10 END,
       pg_temp.ago(29, '10:00'), pg_temp.ago(29, '10:00')
  FROM unit x JOIN new_courses n ON n.n = x.c;

-- Lessons: course, unit, place, kind, title, minutes, text, the media (this seed's n, or 08's
-- 100 + n), the word list and the test. A null text on a reading keeps it a draft.
CREATE TEMP TABLE lesson (c int, u int, o int, kind text, title text, minutes int, body text, media int, list int, test int,
                          draft boolean NOT NULL DEFAULT false, PRIMARY KEY (c, u, o)) ON COMMIT DROP;
INSERT INTO lesson VALUES
  (1, 1, 1, 'reading', 'What skimming is for', 8,
   E'Skimming is reading fast to learn what a text is about. You do not read every word, and you do not stop at a word you do not know.\n# When to skim\nSkim before you look at the questions. One minute is enough for a passage of three hundred words.\n# How to skim\nRead the title and look at any picture. Then read the first sentence of each paragraph, because the main idea is often there.\nAt the end, say in one line what the text is about. If you can do that, you have skimmed it well.', NULL, NULL, NULL, false),
  (1, 1, 2, 'video', 'Scanning for numbers and names', 6, 'Numbers, dates and names are easy to see on a page. Watch how the teacher finds three answers in one minute.', 1, NULL, NULL, false),
  (1, 1, 3, 'flashcards', 'Unit 1 word list', NULL, NULL, NULL, 6, NULL, false),
  (1, 1, 4, 'test', 'Check: skim a short article', NULL, NULL, NULL, NULL, 1, false),
  (1, 2, 1, 'reading', 'How TFNG questions work', 10,
   E'A True / False / Not Given question gives you a statement. You decide whether the text agrees with it.\n# The three answers\nTrue means the text says the same thing in other words. False means the text says the opposite. Not given means the text does not tell you.\n# The common mistake\nMany students choose False when the answer is Not given. Ask yourself: can I point to the words that make it false? If you cannot, choose Not given.\nDo not use what you already know about the topic. Only the text counts.', NULL, NULL, NULL, false),
  (1, 2, 2, 'video', 'Worked example: urban parks', 9, 'The text from the video is the one in Practice set A. Try each statement before the teacher answers it.', 2, NULL, NULL, false),
  (1, 2, 3, 'test', 'Practice set A', NULL, NULL, NULL, NULL, 2, false),
  (1, 2, 4, 'test', 'Practice set B', NULL, NULL, NULL, NULL, NULL, true),
  (1, 3, 1, 'reading', 'Finding the main idea of a paragraph', 7,
   E'Every paragraph has one main idea, and everything else in it is there to support that idea.\n# Where to look\nStart with the first sentence, then check the last one. Examples, numbers and names are details.\n# Choosing a heading\nA good heading covers the whole paragraph. If it fits only one sentence, it is a trap.', NULL, NULL, NULL, false),
  (1, 3, 2, 'listening', 'Teacher walkthrough', 5, 'Listen with the paragraphs of the last lesson in front of you.', 3, NULL, NULL, false),
  (1, 3, 3, 'test', 'Headings practice', NULL, NULL, NULL, NULL, 3, false),
  (1, 4, 1, 'reading', 'Word limits and grammar fit', 6,
   E'A summary question tells you how many words you may write. "No more than two words" means one or two, never three.\n# Grammar first\nLook at the words around the gap. Do you need a noun, a verb or an adjective? Then look for it in the text.\nCopy the word exactly. A spelling mistake loses the point.', NULL, NULL, NULL, false),
  (1, 4, 2, 'test', 'Summary practice', NULL, NULL, NULL, NULL, 4, false);

-- The other courses, by title: readings, with a listening lesson on one of 08's recordings or
-- the video of a map question where the title names one.
INSERT INTO lesson (c, u, o, kind, title, minutes, body, media, list, test, draft)
SELECT x.c, x.u, w.o::int, k.kind, k.title, CASE WHEN k.kind <> 'flashcards' THEN 4 + (x.c * 5 + x.u * 3 + w.o::int) % 8 END,
       CASE WHEN k.kind <> 'flashcards' AND x.c <> 4 OR x.c = 4 AND k.kind = 'reading' AND x.u <= 2 THEN
         'In this lesson: ' || lower(left(k.title, 1)) || substr(k.title, 2) || '. Read the examples, say each one aloud, then write two of your own in your notebook.' END,
       CASE k.kind WHEN 'video' THEN 4 WHEN 'listening' THEN CASE WHEN x.c = 5 THEN 107 WHEN x.c = 4 THEN 108 WHEN x.u = 4 THEN 103 ELSE 101 END END,
       CASE WHEN k.kind = 'flashcards' THEN 5 END, NULL, x.c = 4
  FROM (VALUES
    (2, 1, ARRAY['Phone numbers and prices', '>Listen: ten numbers', 'Letters that sound alike', '>Listen: spell the name']),
    (2, 2, ARRAY['Names of streets', '>Listen: where do they live?', 'Saying dates']),
    (2, 3, ARRAY['Reading the form first', '>Listen: joining a library', 'Common spelling traps']),
    (2, 4, ARRAY['Words for directions', '@How a map question works', '>Listen: airport announcements']),
    (2, 5, ARRAY['Signposts in a talk', '>Listen: part one', '>Listen: part two', 'Checking your answers', 'What to do next']),
    (3, 1, ARRAY['Present simple or continuous', 'Past simple', 'Present perfect', 'Time words']),
    (3, 2, ARRAY['Nouns from verbs', 'Adjectives and adverbs', 'Endings to know', 'Word forms in Part 5']),
    (3, 3, ARRAY['Prepositions of time', 'Prepositions of place', 'Because or because of', 'Although or despite']),
    (3, 4, ARRAY['Ten questions on tenses', 'Ten questions on word forms', 'Ten questions on prepositions', 'Reading Part 5 faster']),
    (4, 1, ARRAY['Hello and goodbye', '>Listen: what is your name?', 'Numbers one to ten', 'Colours']),
    (4, 2, ARRAY['Mum, dad and me', '>Listen: my family', 'Big and small', 'How old are you?']),
    (4, 3, ARRAY['In my bag', '>Listen: classroom words', 'Sit down, stand up', 'This is my teacher']),
    (4, 4, ARRAY['Animals we know', '>Listen: animal sounds', '#Kids · Animals', 'On the farm']),
    (4, 5, ARRAY['I like apples', '>Listen: at lunch', 'Hungry and thirsty', 'A picnic']),
    (4, 6, ARRAY['Rooms in my house', '>Listen: where is the cat?', 'In, on, under', 'My bedroom']),
    (4, 7, ARRAY['T-shirt and shoes', '>Listen: what are you wearing?', 'Hot and cold', 'Dress the bear']),
    (4, 8, ARRAY['Jump, run, swim', '>Listen: can you swim?', 'My favourite game', 'Goodbye song']),
    (5, 1, ARRAY['Ending a word with -t and -d', '>Listen: ship or sheep?']),
    (5, 2, ARRAY['Which part is louder?', 'Stress in long words'])
  ) AS x(c, u, titles)
  CROSS JOIN LATERAL unnest(x.titles) WITH ORDINALITY AS w(title, o)
  CROSS JOIN LATERAL (SELECT CASE left(w.title, 1) WHEN '>' THEN 'listening' WHEN '@' THEN 'video' WHEN '#' THEN 'flashcards' ELSE 'reading' END AS kind,
                             ltrim(w.title, '>@#') AS title) k;

ALTER TABLE lesson ADD COLUMN id uuid, ADD COLUMN pos int;
UPDATE lesson l
   SET id = CASE WHEN l.c = 1 THEN pg_temp.sid(4, l.u * 16 + l.o) ELSE pg_temp.did('lesson:' || l.c || ':' || l.u || ':' || l.o) END,
       pos = (SELECT count(*) FROM lesson b WHERE b.c = l.c AND NOT b.draft AND (b.u, b.o) <= (l.u, l.o));

INSERT INTO app.course_lessons
  (id, unit_id, ordinal, kind, title, status, published_at, minutes, body, media_asset_id, media_asset_kind, word_list_id, test_id, created_at, updated_at)
SELECT l.id, pg_temp.sid(3, l.c * 16 + l.u), l.o - 1, l.kind, l.title, CASE WHEN l.draft THEN 'draft' ELSE 'published' END,
       CASE WHEN NOT l.draft THEN pg_temp.ago(29, '16:00') END, l.minutes, CASE WHEN l.body IS NOT NULL THEN pg_temp.doc(l.body) END,
       CASE WHEN l.media > 100 THEN pg_temp.s08(4, l.media - 100) WHEN l.media IS NOT NULL THEN pg_temp.sid(7, l.media) END,
       CASE WHEN l.media IS NOT NULL THEN CASE l.kind WHEN 'video' THEN 'video' ELSE 'audio' END::app.media_kind END,
       CASE WHEN l.list IS NOT NULL THEN pg_temp.sid(1, l.list) END, CASE WHEN l.test IS NOT NULL THEN pg_temp.sid(5, l.test) END,
       pg_temp.ago(29, '10:00'), pg_temp.ago(29, '16:00')
  FROM lesson l JOIN new_courses n ON n.n = l.c;

-- ----------------------------------------------------------------- classes
CREATE TEMP TABLE new_holds (c int, class_n int) ON COMMIT DROP;

WITH written AS (
  INSERT INTO app.course_classes (course_id, class_id, starts_on, pace, assigned_by, assigned_at)
  SELECT pg_temp.sid(2, v.c), pg_temp.s08(3, v.class_n), pg_temp.today() - v.starts, v.pace, pg_temp.lan(), pg_temp.ago(v.starts + 1, '17:00')
    FROM (VALUES (1, 1, 28, 'self_paced'), (1, 2, 10, 'unit_per_week'), (2, 2, 28, 'self_paced'), (3, 3, 28, 'self_paced')) AS v(c, class_n, starts, pace)
  ON CONFLICT (course_id, class_id) DO NOTHING
  RETURNING course_id, class_id
)
INSERT INTO new_holds
SELECT c.n, k.n FROM written w
  JOIN generate_series(1, 5) AS c(n) ON pg_temp.sid(2, c.n) = w.course_id
  JOIN generate_series(1, 4) AS k(n) ON pg_temp.s08(3, k.n) = w.class_id;

-- Each published test lesson's assignment, as giving the course to a class writes it.
INSERT INTO app.assignments (id, test_id, test_version_id, course_lesson_id, opens_at, closes_at, duration_minutes, max_attempts,
                             created_by, created_at, updated_at, published_at)
SELECT pg_temp.sid(8, l.test), pg_temp.sid(5, l.test), pg_temp.sid(6, l.test), l.id, pg_temp.ago(29, '17:00'), pg_temp.ago(29, '17:00') + interval '365 days',
       45, 1, pg_temp.lan(), pg_temp.ago(29, '17:00'), pg_temp.ago(29, '17:00'), pg_temp.ago(29, '17:00')
  FROM lesson l JOIN new_courses n ON n.n = l.c WHERE l.test IS NOT NULL
ON CONFLICT (id) DO NOTHING;

INSERT INTO app.assignment_classes (assignment_id, class_id)
SELECT pg_temp.sid(8, t), pg_temp.s08(3, k) FROM generate_series(1, 4) AS t CROSS JOIN generate_series(1, 2) AS k
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------- progress
-- went: how many lessons of a course each student has done, and how many days ago the last was.
-- Gia Bảo (4) and Phạm Thu Hà (3), in both classes of the first course, are in the list of the
-- one that started it first.
CREATE TEMP TABLE went (c int, class_n int, code int, done int, last int) ON COMMIT DROP;
INSERT INTO went VALUES
  (1, 1, 1, 10, 2), (1, 1, 2, 7, 1), (1, 1, 3, 7, 2), (1, 1, 4, 4, 1), (1, 1, 5, 9, 1), (1, 1, 6, 0, 0), (1, 1, 7, 3, 2), (1, 1, 8, 7, 1),
  (1, 1, 9, 8, 1), (1, 1, 10, 5, 6),
  (2, 2, 3, 9, 1), (2, 2, 4, 11, 2),
  (3, 3, 5, 16, 3), (3, 3, 8, 16, 5);
INSERT INTO went
SELECT x.c, x.class_n, 16 + x.first + i::int - 1, d, CASE WHEN x.first + i::int - 1 IN (25, 41) THEN 9 ELSE 1 + (i::int % 2) END
  FROM (VALUES
    (1, 1, 1,  ARRAY[10, 9, 8, 7, 7, 7, 7, 7, 7, 6, 6, 5, 2, 1]),
    (1, 2, 15, ARRAY[7, 6, 0, 5, 4, 7, 5, 6, 4, 2, 1, 5, 6, 4]),
    (2, 2, 15, ARRAY[13, 6, 0, 8, 7, 5, 10, 4, 9, 6, 3, 8, 7, 10]),
    (3, 3, 29, ARRAY[16, 16, 13, 16, 13, 0, 16, 13, 16, 13, 12, 16, 8, 13, 11, 13, 11, 13, 10, 10])
  ) AS x(c, class_n, first, dones)
  CROSS JOIN LATERAL unnest(x.dones) WITH ORDINALITY AS t(d, i);

-- When each lesson was done: spread from the day after the start to the last, in the evening,
-- twenty minutes apart on one day. IELTS Foundation A's second unit opened three days ago, so
-- what it did there is since then and the first unit is before.
CREATE TEMP TABLE finished ON COMMIT DROP AS
SELECT w.c, w.class_n, w.code, pg_temp.stu(w.code) AS student_id, l.id AS lesson_id, l.kind, l.test, l.list, d.back,
       pg_temp.ago(d.back, '18:00') + l.pos * interval '20 minutes' - CASE WHEN l.pos > 10 THEN interval '4 hours' ELSE interval '0' END AS at
  FROM went w
  JOIN new_holds h ON h.c = w.c AND h.class_n = w.class_n
  JOIN lesson l ON l.c = w.c AND NOT l.draft AND l.pos <= w.done
  CROSS JOIN LATERAL (SELECT CASE
      WHEN w.class_n = 2 AND w.c = 1 AND l.pos > 4 THEN greatest(w.done - l.pos, 0) + 1
      WHEN w.class_n = 2 AND w.c = 1 AND w.done > 4 THEN 10 - l.pos - l.pos / 4
      WHEN l.pos = w.done THEN w.last
      ELSE w.last + ((CASE WHEN w.class_n = 2 AND w.c = 1 THEN 9 ELSE 27 END - w.last) * (w.done - l.pos)) / w.done END AS back) d;

INSERT INTO app.lesson_progress (lesson_id, student_id, completed_at)
SELECT lesson_id, student_id, at FROM finished WHERE kind <> 'test'
ON CONFLICT DO NOTHING;

-- A paper for each test lesson done: six in ten right or better, in an order of its own.
INSERT INTO app.attempts
  (id, assignment_id, test_version_id, student_id, attempt_no, status, session_id, shuffle_seed, beacon_token_hash,
   started_at, deadline_at, submitted_at, graded_at, flagged, focus_loss_count, score_total, score_earned)
SELECT pg_temp.did('attempt:' || f.test || ':' || f.code), pg_temp.sid(8, f.test), pg_temp.sid(6, f.test), f.student_id, 1, 'graded',
       pg_temp.did('session:' || f.test || ':' || f.code), f.code, sha256('dev-seed-beacon'::bytea),
       f.at - interval '14 minutes', f.at + interval '31 minutes', f.at, f.at, false, 0, v.total_points, 0
  FROM finished f JOIN app.test_versions v ON v.id = pg_temp.sid(6, f.test)
 WHERE f.kind = 'test'
ON CONFLICT DO NOTHING;

INSERT INTO app.attempt_answers (attempt_id, question_id, payload, requires_manual, auto_score, updated_at)
SELECT a.id, q.id, jsonb_build_object('type', 'choice', 'optionIds', jsonb_build_array(o.id)), false, CASE WHEN o.is_correct THEN q.points ELSE 0 END, f.at
  FROM finished f
  JOIN app.attempts a ON a.id = pg_temp.did('attempt:' || f.test || ':' || f.code)
  JOIN app.test_version_questions q ON q.test_version_section_id = pg_temp.did('vs:' || f.test)
  CROSS JOIN LATERAL (
    SELECT o.id, o.is_correct FROM app.test_version_options o
     WHERE o.test_version_question_id = q.id
       AND o.is_correct = ((f.code * 7 + q.ordinal * 3) % 10 < 6 + f.code % 4)
     ORDER BY o.ordinal LIMIT 1) o
 WHERE f.kind = 'test'
ON CONFLICT DO NOTHING;

UPDATE app.attempts a
   SET score_earned = (SELECT sum(aa.final_score) FROM app.attempt_answers aa WHERE aa.attempt_id = a.id)
  FROM finished f
 WHERE f.kind = 'test' AND a.id = pg_temp.did('attempt:' || f.test || ':' || f.code);

-- ---------------------------------------------------------------- practice
CREATE TEMP TABLE given (l int, class_n int, back int) ON COMMIT DROP;

WITH written AS (
  INSERT INTO app.flashcard_assignments (id, word_list_id, class_id, new_words_per_day, daily_reminder, assigned_by, assigned_at)
  SELECT pg_temp.did('given:' || v.l || ':' || v.class_n), pg_temp.sid(1, v.l), pg_temp.s08(3, v.class_n), v.per_day, v.remind, pg_temp.lan(), pg_temp.ago(v.back, '08:00')
    FROM (VALUES (1, 3, 20, 10, true), (1, 4, 20, 10, false), (2, 1, 24, 10, true), (3, 2, 14, 10, true), (5, 4, 28, 10, false)) AS v(l, class_n, back, per_day, remind)
  ON CONFLICT (word_list_id, class_id) DO NOTHING
  RETURNING id
)
INSERT INTO given
SELECT v.l, v.class_n, v.back
  FROM (VALUES (1, 3, 20), (1, 4, 20), (2, 1, 24), (3, 2, 14), (5, 4, 28)) AS v(l, class_n, back)
  JOIN written w ON w.id = pg_temp.did('given:' || v.l || ':' || v.class_n);

-- How each student stands with each word, as the scheduler (vocabulary/domain) leaves it. Ten
-- new words a day from the day the list was given. state: known (Good twice, or a third time
-- where that is already due), due (Good once, four days ago), soon (Good once, yesterday or the
-- day before), again (forgotten yesterday).
CREATE TEMP TABLE stands ON COMMIT DROP AS
WITH held AS (
  SELECT DISTINCT ON (m.user_id, g.l) m.user_id AS student_id, g.l, g.back, s.code, s.code IN (16 + 25, 16 + 41, 16 + 51) AS away
    FROM given g
    JOIN app.class_members m ON m.class_id = pg_temp.s08(3, g.class_n)
    JOIN generate_series(1, 75) AS s(code) ON (s.code <= 10 OR s.code > 16) AND pg_temp.stu(s.code) = m.user_id
   WHERE s.code NOT IN (6, 16 + 17, 16 + 34)
), dealt AS (
  SELECT h.*, v.o, get_byte(sha256(convert_to(h.code || ':' || v.l || ':' || v.o, 'UTF8')), 0) * 100 / 256 AS luck,
         get_byte(sha256(convert_to(h.code || ':' || v.l || ':' || v.o, 'UTF8')), 1) AS other,
         CASE v.l WHEN 1 THEN coalesce((ARRAY[72, 48, 81, 66, 90, 58, 77, 39, 62, 85, 70, 54])[v.o + 1], 80)
                  WHEN 2 THEN 41 WHEN 3 THEN 63 ELSE 90 END AS share
    FROM held h JOIN vocab v ON v.l = h.l
   WHERE NOT (v.l = 1 AND v.o >= 30) AND (NOT h.away OR v.o < 10)
)
SELECT d.student_id, d.code, d.l, d.o, d.back - d.o / 10 AS met,
       CASE WHEN d.away THEN 'away'
            WHEN d.code = 4 AND d.l = 3 THEN CASE WHEN d.o < 8 THEN 'due' WHEN d.o < 23 THEN 'known' ELSE 'soon' END
            WHEN d.code = 4 AND d.l = 2 THEN CASE WHEN d.o < 22 THEN 'known' WHEN d.o < 26 THEN 'due' ELSE 'soon' END
            WHEN d.luck < d.share THEN 'known'
            WHEN d.l = 1 AND d.o = 7 OR d.other % 5 = 0 THEN 'again'
            WHEN d.other % 5 = 1 THEN 'due'
            ELSE 'soon' END AS state, d.other
  FROM dealt d;

INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_grade, last_review_id, first_reviewed_at, last_reviewed_at)
SELECT s.student_id, pg_temp.did('word:' || s.l || ':' || s.o), CASE WHEN s.state = 'again' THEN 2.30 WHEN s.state = 'away' THEN 2.65 ELSE 2.50 END,
       x.days, x.reps, CASE WHEN s.state = 'again' THEN 1 ELSE 0 END,
       x.at + CASE WHEN s.state = 'again' THEN interval '1 minute' ELSE x.days * interval '1 day' END,
       CASE s.state WHEN 'again' THEN 1 WHEN 'away' THEN 4 ELSE 3 END, pg_temp.did('review:' || s.code || ':' || s.l || ':' || s.o),
       least(pg_temp.ago(s.met, '20:30') + s.o * interval '10 seconds', x.at), x.at
  FROM stands s
  CROSS JOIN LATERAL (
    SELECT CASE s.state WHEN 'known' THEN CASE WHEN s.met - 3 < 8 THEN 8 ELSE 20 END WHEN 'again' THEN 0 WHEN 'away' THEN 7 ELSE 3 END AS days,
           CASE s.state WHEN 'known' THEN CASE WHEN s.met - 3 < 8 THEN 2 ELSE 3 END WHEN 'again' THEN 0 ELSE 1 END AS reps,
           pg_temp.ago(CASE s.state WHEN 'known' THEN CASE WHEN s.met - 3 < 8 THEN s.met - 3 ELSE greatest(s.met - 11, 1) END
                                    WHEN 'due' THEN 4 WHEN 'again' THEN 1 WHEN 'away' THEN s.met ELSE 1 + s.other % 2 END, '20:30')
             + s.o * interval '10 seconds' AS at) x
ON CONFLICT DO NOTHING;

-- The flashcards lesson asks for every word of its list on the day it was done.
INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_grade, last_review_id, first_reviewed_at, last_reviewed_at)
SELECT f.student_id, pg_temp.did('word:6:' || v.o), 2.50, 3, 1, 0, x.at + interval '3 days', 3, pg_temp.did('review:' || f.code || ':6:' || v.o), x.at, x.at
  FROM finished f JOIN vocab v ON v.l = f.list
  CROSS JOIN LATERAL (SELECT f.at - (17 - v.o) * interval '10 seconds' AS at) x
 WHERE f.kind = 'flashcards'
ON CONFLICT DO NOTHING;

-- A day of practice for every day a word was met or last seen. Days between are not written:
-- a third Good has a second one the rows do not date.
INSERT INTO app.practice_days (student_id, day, reviews)
SELECT r.student_id, d.day, count(*)
  FROM app.word_reviews r
  JOIN app.words w ON w.id = r.word_id
  CROSS JOIN LATERAL (SELECT DISTINCT (t.at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date AS day
                        FROM (VALUES (r.first_reviewed_at), (r.last_reviewed_at)) AS t(at)) d
 WHERE w.list_id IN (SELECT pg_temp.sid(1, n) FROM generate_series(1, 7) AS n)
 GROUP BY r.student_id, d.day
ON CONFLICT (student_id, day) DO NOTHING;

-- Who did a lesson or a word was in the app that day.
INSERT INTO app.user_activity_days (user_id, day)
SELECT student_id, day FROM app.practice_days p WHERE EXISTS (SELECT 1 FROM given) AND p.student_id IN (SELECT student_id FROM stands)
UNION
SELECT student_id, (at AT TIME ZONE 'Asia/Ho_Chi_Minh')::date FROM finished
ON CONFLICT DO NOTHING;

-- ----------------------------------------------------------------- sharing
INSERT INTO app.content_shares (id, kind, word_list_id, course_id, grantee_id, access, granted_by, message, created_at, updated_at)
SELECT pg_temp.sid(9, v.n), v.kind, v.list_id, v.course_id, v.grantee, v.access, v.by, v.message, pg_temp.ago(v.back, '11:00'), pg_temp.ago(v.back, '11:00')
  FROM (VALUES
    (1, 'word_list', pg_temp.sid(1, 7), NULL::uuid,        pg_temp.lan(),   'edit', pg_temp.minh(), 'Chị thêm giúp em vài từ nữa nhé.', 4),
    (2, 'course',    NULL::uuid,        pg_temp.sid(2, 5), pg_temp.lan(),   'use',  pg_temp.minh(), NULL, 5),
    (3, 'word_list', pg_temp.sid(1, 2), NULL::uuid,        pg_temp.minh(),  'use',  pg_temp.lan(),  NULL, 7),
    (4, 'word_list', pg_temp.sid(1, 2), NULL::uuid,        pg_temp.trang(), 'use',  pg_temp.lan(),  NULL, 7),
    (5, 'course',    NULL::uuid,        pg_temp.sid(2, 1), pg_temp.minh(),  'edit', pg_temp.lan(),  'Em xem giúp chị chương 3.', 6)
  ) AS v(n, kind, list_id, course_id, grantee, access, by, message, back)
ON CONFLICT DO NOTHING;

COMMIT;
