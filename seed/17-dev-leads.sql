-- Development seed, part seventeen: consultation requests from the landing site (R11, T-R11.15),
-- so /admin/leads has rows to draw.
--
-- Relies on 01 and 09 (the Admins who handled some of them). It adds no account.
--
-- Twenty-three requests over the last eleven weeks, more than two pages of ten: nine new, eight
-- contacted, six closed; every interest, every answer to who the course is for and every time to
-- call; Vietnamese and English; one with all five interests, one with none; a name of 120
-- characters, the longest the form takes, and a note of 1,000, the longest the Admin may write;
-- and one number that asked twice. The numbers are made up. Nothing here is older than the
-- twelve months a request is kept.
--
-- Fixed ids …00000170000 + a number. Rows that exist are left as they are.

INSERT INTO app.leads
  (id, full_name, phone_digits, interests, course_for, call_time, locale, privacy_notice_version,
   consented_at, status, note, handled_by, handled_at, created_at)
SELECT ('01935000-0000-7000-8000-0000017000' || lpad(v.n::text, 2, '0'))::uuid,
       v.full_name, v.phone, v.interests::text[], v.course_for, v.call_time, v.locale, '2026-11',
       now() - v.ago::interval, v.status, v.note,
       CASE WHEN v.status <> 'new' THEN v.handled_by::uuid END,
       CASE WHEN v.status <> 'new' THEN now() - v.ago::interval + interval '5 hours' END,
       now() - v.ago::interval
  FROM (VALUES
    ( 1, 'Nguyễn Thị Hồng Nhung', '0900000101', '{ielts}',               'self',    'evening',   'vi', '25 minutes', 'new',       NULL, NULL),
    ( 2, 'Trần Quốc Việt',        '0900000102', '{kids}',                'child',   'any',       'vi', '3 hours',    'new',       NULL, NULL),
    ( 3, 'Olivia Bennett',        '0900000103', '{communication}',       'self',    'morning',   'en', '6 hours',    'new',       NULL, NULL),
    ( 4, 'Lê Phương Uyên',        '0900000104', '{ielts,toeic,communication,kids,business}', 'company', 'afternoon', 'vi', '1 day', 'new', NULL, NULL),
    ( 5, 'Phạm Gia Huy',          '0900000105', '{}',                    'child',   'evening',   'vi', '1 day 4 hours', 'new',    NULL, NULL),
    ( 6, rpad('Công Tằng Tôn Nữ Hoàng Phương Khánh Linh và gia đình ', 120, 'Nguyễn Trần Bảo Châu '), '0900000106', '{kids,communication}', 'child', 'any', 'vi', '2 days', 'new', NULL, NULL),
    ( 7, 'Võ Minh Tuấn',          '0900000107', '{toeic}',               'self',    'morning',   'vi', '3 days',     'new',       NULL, NULL),
    ( 8, 'Đặng Thu Thảo',         '0900000108', '{business}',            'company', 'afternoon', 'vi', '4 days',     'new',       NULL, NULL),
    ( 9, 'Trần Quốc Việt',        '0900000102', '{kids,communication}',  'child',   'evening',   'vi', '5 days',     'new',       NULL, NULL),
    (10, 'Hoàng Anh Thư',         '0900000110', '{ielts}',               'self',    'evening',   'vi', '6 days',     'contacted', 'Muốn học tối thứ Ba và thứ Năm. Hẹn kiểm tra đầu vào chiều thứ Bảy.', '01935000-0000-7000-8000-0000000000a1'),
    (11, 'Bùi Đức Long',          '0900000111', '{ielts,communication}', 'self',    'any',       'vi', '8 days',     'contacted', NULL, '01935000-0000-7000-8000-000000900001'),
    (12, 'Daniel Okafor',         '0900000112', '{business}',            'company', 'morning',   'en', '10 days',    'contacted', 'Asked for a quote for twelve people, on site.', '01935000-0000-7000-8000-000000900001'),
    (13, 'Ngô Thị Mai',           '0900000113', '{kids}',                'child',   'afternoon', 'vi', '12 days',    'contacted', rtrim(left(repeat('Phụ huynh hỏi lịch học cuối tuần, sĩ số lớp và học phí theo tháng. ', 20), 1000)), '01935000-0000-7000-8000-0000000000a1'),
    (14, 'Đỗ Hải Đăng',           '0900000114', '{toeic}',               'self',    'evening',   'vi', '15 days',    'contacted', NULL, '01935000-0000-7000-8000-000000900002'),
    (15, 'Lý Bảo Ngọc',           '0900000115', '{communication}',       'self',    'any',       'vi', '19 days',    'contacted', 'Gọi hai lần chưa nghe máy.', '01935000-0000-7000-8000-000000900001'),
    (16, 'Trương Khánh Vy',       '0900000116', '{ielts,toeic}',         'self',    'morning',   'vi', '23 days',    'contacted', NULL, '01935000-0000-7000-8000-0000000000a1'),
    (17, 'Phan Văn Hậu',          '0900000117', '{kids}',                'child',   'evening',   'vi', '28 days',    'contacted', NULL, '01935000-0000-7000-8000-000000900002'),
    (18, 'Hồ Ngọc Hân',           '0900000118', '{ielts}',               'self',    'afternoon', 'vi', '34 days',    'closed',    'Đã đăng ký IELTS Foundation A.', '01935000-0000-7000-8000-0000000000a1'),
    (19, 'Mai Xuân Trường',       '0900000119', '{toeic}',               'self',    'any',       'vi', '41 days',    'closed',    NULL, '01935000-0000-7000-8000-000000900001'),
    (20, 'Sophie Martin',         '0900000120', '{communication}',       'self',    'evening',   'en', '49 days',    'closed',    'Moved to another city.', '01935000-0000-7000-8000-000000900001'),
    (21, 'Vũ Thị Lan Anh',        '0900000121', '{kids}',                'child',   'morning',   'vi', '58 days',    'closed',    'Đã đăng ký Kids Starters B cho bé thứ hai.', '01935000-0000-7000-8000-0000000000a1'),
    (22, 'Tạ Quang Minh',         '0900000122', '{business}',            'company', 'afternoon', 'vi', '67 days',    'closed',    NULL, '01935000-0000-7000-8000-000000900002'),
    (23, 'Chu Hải Nam',           '0900000123', '{ielts}',               'self',    'evening',   'vi', '76 days',    'closed',    NULL, '01935000-0000-7000-8000-0000000000a1')
  ) AS v(n, full_name, phone, interests, course_for, call_time, locale, ago, status, note, handled_by)
ON CONFLICT DO NOTHING;
