# Seed data

Never in a migration (spec §13.7). `make seed` applies every `.sql` here in
name order, against a database that has already been migrated. Each file is
idempotent (fixed ids, `ON CONFLICT DO NOTHING`) and is numbered at merge, one
number per file in merge order; a file's header names the seeds it relies on.

What is here:

- `01-dev.sql` — the Admin, one student and one class with that student in it.
  Enough to sign in and click through the app.
- `02-dev-assignments.sql` — one published test, one open assignment, one
  submitted-and-flagged attempt, so the dashboard has something to count.
- `03-dev-students.sql` — a few more students, including a Google-only one.
- `04-dev-e2e.sql` — the take-test fixtures the live E2E suite uses, and for E2E 9 (R10,
  T-R10.11) a word list and a course with a lesson of each kind, with what a student must not
  read beside them: a draft lesson, a locked unit, a draft course, and another class's course
  and list.
- `05-dev-sections.sql` — a published paper with three parts.
- `06-dev-access.sql` — two Teachers, each with a class and a draft test, and
  an Assistant (R2).
- `07-dev-classroom.sql` — thirty students in no class, for the classroom join
  test (R2).
- `08-dev-teacher-workspace.sql` — the Teacher deck's fixtures for `giaovien@quizzivy.com`
  (R4, T-R4.51): seven tests, eight media files, four classes with members, assignments in
  every status, attempts, imports. It follows 06 and 07 and relies on 06's teacher. See below.
- `09-dev-admin-console.sql` — the Admin deck's fixtures (R5, T-R5.33): three Admins, nine
  Teachers (Lý Thanh Vân disabled, teaching the archived *Summer Camp 2026*), students in every
  status, *IELTS Writing Clinic* and *Business English B1*, the custom role *Tổ trưởng*, audit
  entries in every category and one by the system, fourteen days of activity, and this month's
  AI credits with Phan Minh Đức's request waiting. It relies on 01, 03, 06 and 08.
- `10-dev-question-types.sql` — a published paper with a question of every type (R6,
  T-R6.14): two parts, a reading-passage group holding a True / False / Not given and a
  matching question, a "Choose two", a short answer with a word limit, an essay with the four
  IELTS criteria, and an image in one prompt and in its explanation. Three assignments to the
  class: one E2E 11 runs, one E2E 9 reads the session of, and one that hides the score, the
  answers and the explanations for E2E 9's result case. It relies on 01.
- `11-dev-collaboration.sql` — sharing between teachers and Messages (R7, T-R7.24), shaped like
  the Teacher deck's `SHARE_IN`, `SHARE_0`, `CONVS` and `MSGS` and the Student deck's `SCONVS`.
  Lê Văn Minh (`giaovien2`) shares a test (Can edit) and his question set *Collocations* (Can
  use) with Trần Thị Lan, and Ngô Thu Trang a test (Can edit); Lan shares *Mid-term Reading
  Mock* with Minh (Can edit), *Vocabulary Quiz: Travel* with Trang and Đinh Quốc Bảo (Can use)
  and her set *Travel vocabulary* with Minh (Can use). Minh's *Farm animals · Unit check* is
  shared with no one and holds a question his draft *Farm animals quiz* holds too, so a
  co-editor's edit of it forks. Lan's Messages: Lê Hoàng Nam's two unread messages after his
  flagged Reading Mock attempt (the context card), Phạm Thu Hà's one, Đỗ Phương Thảo's thread,
  her two messages to Nguyễn Gia Bảo, and an announcement in three of her classes, each seen by
  some of the class. Đào Minh Khang, a student Minh created and no peer of the Admin's, is the
  only member of Minh's class, with an announcement there and a direct thread with Minh, all
  read. It relies on 06, 08 and 09.
- `12-dev-flexible.sql` — one flexible assignment (F1, T-F1.9) of 02's test to 01's class, open
  for thirty days with fifty attempts and fullscreen off, for the live E2E of the flexible mode.
  Its time limit (one minute) and leaving rule (submit on the second absence) are stored and
  not applied, so a strict reading of it fails the spec. It relies on 01 and 02.
- `13-dev-schedule.sql` — the timetable (R8, T-R8.16), shaped like the Teacher deck's `CAL_EV`,
  `ATT_SES` and `ATT_RATE` and the Student deck's `AGENDA`. *Term 3*, the current term, starts on
  the Monday eight weeks before the week of the first seed and runs eighteen weeks. Lan's four
  classes from 08 meet weekly to its end: *IELTS 6.5 Evening* Mon · Wed · Fri 18:00, *IELTS
  Foundation A* Tue · Thu 17:30, *TOEIC 600 Weekend* Sat · Sun 09:00 (120 min) and *Kids Starters
  B* Sat 14:00, 90 min unless noted, in the class's room. The term's first eight weeks have
  their registers taken; the current week's are not. In *IELTS 6.5 Evening* the deck's eight
  students end those weeks on `ATT_RATE` exactly (100, 92, 85, 96, 71, 88, 100, 79 %), Nguyễn
  Gia Bảo's 85 % by four sessions he is left unmarked on. One per-date change: Foundation A's
  Thursday of the first seed's week is in Room 3, noted "Room 3 this week". It relies on 06 and
  08, and adds no account, class or member.
- `14-dev-colleagues.sql` — colleague threads (F2, T-F2.9), shaped like the F2 Messaging
  proposal's Colleagues thread: Lan and Minh's thread (Lan, the lower id, is
  `colleague_low_id`), Minh's *Thẻ gợi ý Speaking Part 2.pdf* with his first message, Lan's reply
  and his thank-you, nothing unread on either side. And Hồ Ngọc Diệp, a student in no class,
  created by no one, tied to no one and in no thread, whom only F2's staff rule lets a teacher
  write to. It relies on 06, and adds no teacher.
- `15-dev-insights.sql` — results for Insights (R9, T-R9.13), shaped like the Teacher deck's
  `GB_COLS`, `GB_STUDENTS`, `REP_*` and `WATCH` and the Student deck's Grades. *IELTS 6.5
  Evening*'s Gradebook in Term 3 has the deck's six columns with their weights (*Unit 1 Quiz*
  test 10, *Unit 2 Listening* test 10, *Vocabulary Quiz: Travel* homework 20, *Writing Task 1
  Practice* test 15, *Mid-term Reading Mock* test 25, *Present Perfect vs Past Simple* homework
  20: tests 60 %, homework 40 %): two new tests, 08's tests 3 and 4 given to the class again,
  and 08's Writing and Reading Mock assignments with their weights set. The deck's eight carry
  `GB_STUDENTS`' marks in the four new columns; Lê Hoàng Nam's first Unit 1 Quiz is voided above
  the retake that counts, Bùi Ngọc Mai's second Unit 2 Listening waits beside a graded first,
  Present Perfect's scores are withheld until it closes. The other three classes get two
  assignments and a test each, so Reports' "8 weeks" and the eight weeks before both hold
  results everywhere and every KPI has a change (three pupils were in the app last week and not
  this one: Active students −3). The watch list over 8 weeks is the four the
  deck names, one reason each: Đặng Quốc Huy's average dropped, Lê Hoàng Nam has three flagged
  attempts, Ngô Thanh Tùng missed two assignments, Hoàng Đức Minh has never signed in (his
  assignments are extended to the term's end). Nguyễn Gia Bảo's Grades show seven scores
  across his two classes, one being graded, one withheld and four skills. Dates are relative to
  the day it runs; ids start `01935000-0000-7000-8000-00000150`. It relies on 06, 08 and 13, and
  adds no account, class or member.
- `16-dev-learn.sql` — Learn (R10, T-R10.21), shaped like the Teacher deck's `COURSES`, `UNITS`,
  `VOCAB` and `WORDS` and the Student deck's `COURSES`, `DECKS` and `CARDS`. Lan's word lists are
  the deck's five, *Travel & transport* 32 words, *Academic Word List · Sublist 1* 60,
  *Environment* 28, *Phrasal verbs with get* 20 (no class) and *Kids · Animals* 24, and *Unit 1
  word list* 18, which a flashcards lesson uses. Her courses are the deck's four: *IELTS Reading
  Foundations* with its four units, a lesson of every kind and the draft *Practice set B*, taken
  by IELTS 6.5 Evening at its own pace for four weeks and by IELTS Foundation A a unit a week for
  ten days; *IELTS Listening Essentials*, *TOEIC Grammar Sprint*, and *Kids Starters: Everyday
  English*, a draft. Four new tests are the first course's. Nguyễn Gia Bảo has twelve words due
  (Environment 8, the Academic list 4), one unit done, one open, one after Unit 2 and one on a
  date, and is in Unit 4 of the listening course. Who needs a look in the first course, on the
  day of the seed: Hoàng Đức Minh and `hocvien.foundation.17` have not started, Ngô Thanh Tùng
  and `.25` have stopped, `.24` is one unit behind. From the next day more students read as
  stopped, since three days without a lesson is enough. Minh shares *Phrasal verbs with take*
  (Can edit) and *Pronunciation Basics* (Can use) with Lan; she shares the Academic list with him
  and Ngô Thu Trang (Can use) and the first course with him (Can edit). The videos and the
  recordings are rows without an object, as 08's. It relies on 06, 08, 09 and 15, and adds no
  account, class or member.
- `17-dev-leads.sql` — consultation requests from the landing site (R11, T-R11.15) for
  `/admin/leads`: twenty-three over eleven weeks, more than two pages of ten, in every status, with
  every interest, answer and time to call, in both languages; one with all five interests, one
  with none, the longest name and note the product takes, and one number that asked twice. The
  numbers are made up. It relies on 01 and 09, and adds no account.
- `99-assert.sql` — runs last and refuses the seed if the rows above break a
  rule `publish` would have enforced, or if a user, class or owned row lacks
  the column R2's access model reads. The seed writes frozen version rows
  directly, which is the one path that skips publish's validation. Since R6 it also
  checks the new types' frozen shape: True / False / Not given's three options, "Choose N",
  matching's items and choices, rubric criteria only on essays, and that the media references
  match the images and audio in the content. Since R7 it checks 11's grants, sets and threads
  as the API writes them, and the decks' unread counts and context card. Since F1 it checks
  12's assignment is flexible, reaches the student, is open now and still stores its strict
  rules, and that 04's and 10's are strict. A database seeded more than thirty days ago fails
  it: 12's row has closed, and DO NOTHING keeps it so; reset the database and seed again.
  Since R8 it checks 13's term holds today, its series are `CAL_EV`'s and as the create command
  writes them, a stored occurrence is on a date of its series and is one a write would keep,
  every mark is on a session that has started, the eight's rates over the seeded weeks, the
  per-date change, and Gia Bảo's five sessions this week. Ten weeks after the first seed the
  term is over and the check fails the same way.
  Since F2 it checks 14's thread as posting writes it, its PDF as the upload records it,
  nothing unread in it, Diệp in no class and tied to no one, and that the Admin has never
  taught Bùi Ngọc Mai of Lan's IELTS 6.5 Evening, so the Admin's first post to her reads
  "Teacher at the centre" on her side.
  Since R9 it checks 15's columns and weights, that each kind of cell is there and the eight's
  marks in its columns, results in both periods of every class, the three away this week, that
  each of the watch list's
  four meets only their own reason, Đức Minh's extensions, Gia Bảo's Grades and that every
  seeded score is the sum of its answers. It reads Reports' periods as they were in the week of
  the seed, so it holds until the term ends and then fails the same way. Reports itself moves a
  week every Monday: from the first after the seed Lê Hoàng Nam's average has dropped as well
  and more students missed two assignments; a fresh seed puts the deck's list back.
  Since R10 it checks that 16's lists and courses are the decks', that every lesson was done in
  its order by a student of a class that has the course, that each test lesson is given to both
  classes, that word reviews fall on days of practice, and the words Gia Bảo knows.
  Since R11 it checks that 17 fills more than two pages, that every value the list filters by is
  there, and that a request is handled by someone exactly when it is no longer new.

## Logins

Every account's password is `quizzivy-dev`.

| Email | Role | From |
|---|---|---|
| `thuong@quizzivy.com` | Admin | `01` |
| `hocvien@quizzivy.com` | Student | `01` |
| `giaovien@quizzivy.com` | Teacher: a class, a draft test with one bank question, a bank group | `06` |
| `giaovien2@quizzivy.com` | Teacher: its own class and draft test; shares with Lan both ways | `06`, `11` |
| `trogiang@quizzivy.com` | Assistant | `06` |
| `dung.hoang@example.com`, `trang.le@example.com` | Student | `03` |
| `han.pham@example.com` | Student, Google only: no password | `03` |
| `hocvien.lop01@quizzivy.com` … `hocvien.lop30@quizzivy.com` | Student | `07` |
| `minhanh.tran@quizzivy.com`, `nam.le@quizzivy.com`, `thuha.pham@quizzivy.com`, `giabao.nguyen@quizzivy.com`, `khanhlinh.vo@quizzivy.com`, `phuongthao.do@quizzivy.com`, `ngocmai.bui@quizzivy.com`, `thanhtung.ngo@quizzivy.com` | Student, the deck's roster | `08` |
| `quochuy.dang@quizzivy.com`, `ducminh.hoang@quizzivy.com` | Student with a temporary password (the deck's "Password reset" and "Not signed in") | `08` |
| `yen.nguyen@quizzivy.com`, `quan.do@quizzivy.com` | Admin | `09` |
| `giau.bui@quizzivy.com`, `bao.dinh@quizzivy.com`, `trang.ngo@quizzivy.com`, `linh.ha@quizzivy.com` | Teacher (Linh has never signed in) | `09` |
| `khai.truong@quizzivy.com` | Teacher with a temporary password | `09` |
| `duc.phan@quizzivy.com` | Teacher, Google only: no password | `09` |
| `van.ly@quizzivy.com` | Teacher, disabled | `09` |
| `bich.hoang@quizzivy.com` (disabled), `son.vu@quizzivy.com` (temporary password), `tam.truong@quizzivy.com` (never signed in), `an.lam@quizzivy.com`, `khoa.dinh@quizzivy.com`, `nhi.ta@quizzivy.com`, `phuc.luu@quizzivy.com`, `chi.mai@quizzivy.com` (Google only) | Student | `09` |
| `hocvien.ielts65.01@quizzivy.com` … `hocvien.kids.59@quizzivy.com` | Student, fillers that bring the four classes to the deck's sizes | `08` |
| `khang.dao@quizzivy.com` | Student: the only member of Minh's class, with a thread with him | `11` |
| `diep.ho@quizzivy.com` | Student in no class, tied to no one, in no thread | `14` |

## `08`: the teacher workspace

Everything belongs to Trần Thị Lan (`giaovien@quizzivy.com`), named in every `owner_id`,
`teacher_id` and `created_by`. Ids are fixed: `…00000080` + a kind + a number
(`pg_temp.sid`), or derived from a label (`pg_temp.did`); the header lists the kinds.

| Page | What it shows |
|---|---|
| Tests | Seven: *Mid-term Reading Mock* (published, three versions, a draft ahead of the third: a question added and one prompt corrected), *Unit 4 · Listening: Directions*, *Vocabulary Quiz: Travel* (two versions), *Present Perfect vs Past Simple*, *Writing Task 1 Practice*, and two drafts, *Speaking Part 2* and *TOEIC Part 5* (committed from an import) |
| Content kinds | *Unit 4 · Listening* holds a question each of: a prompt with a table and a link, a prompt with two gaps, a prompt still stored as Markdown, audio, and an image with its alt text. Its published version froze the same rows |
| Question bank | 37 questions with level, skill and tags; the deck's eight bank rows are in it, three of them (map, one-word completion, speaking) reworded to fit the test that uses them |
| Media | Eight files (five audio, three image) |
| Classes | *IELTS 6.5 Evening* 24, *IELTS Foundation A* 16, *TOEIC 600 Weekend* 22, *Kids Starters B* 12, with schedule and room, beside 06's class |
| Assignments | Open (3), scheduled (1), closed (1) and a draft |
| Grading | Fourteen attempts wait: six on the Reading Mock (one timed out) and eight on the closed Writing task |
| Integrity | One flagged attempt on the Reading Mock (Lê Hoàng Nam), with its fullscreen and tab events; two more on the Listening task |
| Imports | *Unit 5 Quick Check* pasted and in review (two open actions, one to confirm), *TOEIC Part 5* committed, *IELTS Reading Pack B* failed (`SOURCE_INVALID`), *Grade 9 Mock Test 4* processing |

A published version is written the way the publish command writes it (`group_v1`, the
draft's rows copied, the test moved to published), and the file is one transaction.

### Media objects

The seed has no object-store access, so media rows are metadata only: the library, the
tests and the question editor load and list them, but an image shows as broken and an audio
file does not play, because the signed URL points at a key with no object. Nothing
here commits a binary. To give the audio rows sound for a look at the player, copy the one
small fixture over their keys:

```
keys=$(psql "$MIGRATE_DSN" -Atc "select storage_key from app.media_assets where kind = 'audio' and id::text like '01935000-0000-7000-8000-00000080%'")
docker compose run --rm --no-deps -v "$PWD/server/tests/testdata:/fx:ro" --entrypoint /bin/sh minio-init -c \
  'mc alias set local http://minio:9000 "$S3_ACCESS_KEY_ID" "$S3_SECRET_ACCESS_KEY" >/dev/null &&
   for key in "$@"; do mc cp /fx/unit5-listening.mp3 "local/$S3_BUCKET/$key"; done' sh $keys
```

`MIGRATE_DSN` is the Makefile's. Images stay broken: the repository holds no image fixture.

### Imports

Rows only again: the import bucket holds no source file, artifact set or evidence. The
history, the detail and the review (its questions, findings and counts) read the database and
load; the review's *source* pane reads evidence from storage and answers with an error for
these four. The *processing* import's run is queued at the extraction stage and not due for
ten years, so no worker claims it and it takes none of the worker's slots; cancel it from the
page to clear it. A database seeded before 2026-10-12 holds the old row, a run "running" on a
ten-year lease that takes the worker's only slot; cancel that import or seed again.

## `14`: the colleague PDF

The attachment row is the upload's: its key `messages/01935000-0000-7000-8000-000001400301.pdf`,
`application/pdf`, and the size and SHA-256 of the one-page PDF whose bytes the seed holds
(`pg_temp.cue_cards`). The object store does not hold it, as for 08's media, so the thread lists
the file and its download answers `NoSuchKey`. To download it on a dev stack, copy the seed's
bytes over its key:

```
grep -o "decode('[^']*'" seed/14-dev-colleagues.sql | cut -d"'" -f2 | base64 -d |
  docker compose run --rm --no-deps -T --entrypoint /bin/sh minio-init -c \
  'mc alias set local http://minio:9000 "$S3_ACCESS_KEY_ID" "$S3_SECRET_ACCESS_KEY" >/dev/null &&
   mc pipe "local/$S3_BUCKET/messages/01935000-0000-7000-8000-000001400301.pdf"'
```

CI's live job seeds no object either, so a live spec that downloads a file uploads its own.

## The volume seed

`volume/volume.sql` (T-R9.10) is for the query review (T-R9.11), which measures p95 latency at
realistic volume rather than asserting plan shapes. It is a multi-teacher centre after about
three years, with rows in the tables R1 to R10 added:

- 1 Admin, 7 Teachers, 400 Students (`admin@volume.quizzivy.test`, `hv001.…@volume.quizzivy.test`
  …, password `quizzivy-dev`), eight of them new and never signed in, 35 disabled after their
  classes ended;
- 9 terms, three a year, the last holding today; 24 classes in six cohorts, the twelve whose
  terms have ended archived; about 600 memberships, each tied to the class's teacher;
- 600 bank questions with level and skill, 60 tests with 120 published versions;
- 900 assignments, 70 % Test and 30 % Homework, mixed weights, half the homework flexible;
- 24,000 attempts by members, one or two per student and assignment: 5 % waiting for grading,
  1 % voided, 3 % flagged, a few in progress; their answers (scores are the sum of them) and
  about 1,000,000 integrity events (the counted absences are `focus_loss_count`);
- 3,000 class sessions with their registers, a year of activity days, 50,000 notifications and
  20,000 messages in class, direct and colleague threads;
- 60 word lists of 50 words, given to their owner's classes, with 120,000 word reviews and
  100,000 days of practice (T-R10.19);
- 12 courses of 60 units and 300 lessons, eight of them the Admin's and shared with every
  teacher, followed by the classes, with 50,000 finished lessons and about 5,000 papers
  handed in for the test lessons, which are on top of the 900 assignments and 24,000
  attempts. The lessons' videos and recordings are rows without files.

Dates count from the day it runs, so every load has the same shape; ids are fixed or carry
their row's time, and every random choice is a hash, so a load on a given day writes the same
rows. It ends by asserting its counts within a band and the rules above, and analyses the
tables. It takes about a minute and a half.

`make seed` never loads it: that target globs `seed/*.sql`, and this file is in a subfolder. Load
it into a database that has just been migrated and holds nothing else (it refuses one with an
account or a term):

```
make seed-volume MIGRATE_DSN=postgres://quizzivy_migrate:migrate@localhost:5432/qz_vol?sslmode=disable
```

after creating the database as `scripts/provision-db.sh` does (`QUIZZIVY_DB_NAME=qz_vol`) and
migrating it. The target refuses a `MIGRATE_DSN` whose host is not `localhost`, `127.0.0.1`,
`::1` or a CI service (`postgres`, `db`), or any host when `QUIZZIVY_MANAGED=1`.

The notifications go back about eighteen months. The API deletes those older than 180 days
when it starts (the notifications retention), so measure against a copy, or seed again after.
