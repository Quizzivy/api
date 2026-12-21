//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

type lessons map[string]string

func (l lessons) ListOf(_ context.Context, studentID, lessonID string) (string, error) {
	if list := l[studentID+lessonID]; list != "" {
		return list, nil
	}
	return "", domain.ErrLessonNotFound
}

func (w *world) home(student string) string {
	w.t.Helper()
	home, err := w.app.Queries.Home.Handle(context.Background(), query.Home{StudentID: student})
	if err != nil {
		w.t.Fatal(err)
	}
	out := fmt.Sprintf("%d+%d streak %d", home.Review, home.New, home.Streak)
	if home.NextDue != nil {
		out += fmt.Sprintf(" next %s: %d", home.NextDue.Day.Format(time.DateOnly), home.NextDue.Count)
	}
	for _, list := range home.Lists {
		out += fmt.Sprintf("; %s/%s %d of %d, due %d", list.Class.Name, list.Name, list.Known, list.Words, list.Due())
	}
	return out
}

func (w *world) session(student, list, lesson string) string {
	w.t.Helper()
	session, err := w.app.Queries.Session.Handle(context.Background(), query.Session{StudentID: student, ListID: list, LessonID: lesson})
	if err != nil {
		return err.Error()
	}
	var out []string
	for _, card := range session.Cards {
		out = append(out, card.Term+map[bool]string{true: "*", false: ""}[card.IsNew])
	}
	return fmt.Sprintf("%s +%d", strings.Join(out, " "), session.Remaining)
}

func (w *world) review(student, word string, grade domain.Grade, lesson string) string {
	w.t.Helper()
	got, err := w.app.Commands.Review.Handle(context.Background(), command.Review{
		StudentID: student, WordID: word, ReviewID: uuid.NewString(), LessonID: lesson, Grade: grade,
	})
	if errors.Is(err, domain.ErrWordNotFound) {
		return domain.ErrWordNotFound.Error()
	}
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%d days, known %t", got.IntervalDays, got.Known)
}

func (w *world) expect(what, got, want string) {
	w.t.Helper()
	if got != want {
		w.t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

func TestAStudentPractisesTheListsOfTheirClasses(t *testing.T) {
	w := newWorld(t)
	lan, other := w.user("student", "Lan"), w.user("student", "Minh")
	animals := w.list(w.a, "Animals", "ant", "bee", "cat", "dog", "eel", "fox", "gnu")
	foods := w.list(w.b, "Foods", "jam")
	hidden := w.list(w.a, "Hidden", "zoo")
	first, second := w.class(w.a, "Lớp 1", lan), w.class(w.b, "Lớp 2", lan)
	w.class(w.b, "Lớp 3", other)
	old := w.class(w.a, "Lớp cũ", lan)
	w.give(animals.ID, first)
	w.give(animals.ID, second)
	w.give(foods.ID, second)
	w.give(hidden.ID, old)
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, old)
	w.exec(`UPDATE app.flashcard_assignments SET new_words_per_day = 5 WHERE class_id = $1`, first)
	w.exec(`UPDATE app.flashcard_assignments SET new_words_per_day = 5 WHERE class_id = $1 AND word_list_id = $2`, second, foods.ID)

	w.expect("the larger allowance holds, once", w.home(lan), "0+8 streak 0; Lớp 1/Animals 0 of 7, due 7; Lớp 2/Animals 0 of 7, due 7; Lớp 2/Foods 0 of 1, due 1")
	w.exec(`UPDATE app.flashcard_assignments SET new_words_per_day = 5 WHERE class_id = $1`, second)
	w.expect("five a day", w.session(lan, "", ""), "ant* bee* cat* dog* eel* jam* +0")
	w.expect("another student", w.home(other), "0+0 streak 0")
	w.expect("an unreachable list", w.session(other, animals.ID, ""), domain.ErrListNotFound.Error())
	w.expect("an archived class's list", w.session(lan, hidden.ID, ""), domain.ErrListNotFound.Error())
	w.expect("an unreachable word", w.review(other, w.wordID(animals.ID, "ant"), domain.Good, ""), domain.ErrWordNotFound.Error())
	w.expect("a word that is not there", w.review(lan, uuid.NewString(), domain.Good, ""), domain.ErrWordNotFound.Error())

	w.expect("easy", w.review(lan, w.wordID(animals.ID, "ant"), domain.Easy, ""), "7 days, known true")
	w.expect("again", w.review(lan, w.wordID(animals.ID, "bee"), domain.Again, ""), "0 days, known false")
	w.expect("after two", w.home(lan), "1+4 streak 1; Lớp 1/Animals 1 of 7, due 4; Lớp 2/Animals 1 of 7, due 4; Lớp 2/Foods 0 of 1, due 1")
	w.expect("what is met comes first", w.session(lan, "", ""), "bee cat* dog* eel* jam* +0")
	w.expect("one list", w.session(lan, foods.ID, ""), "jam* +0")
	for _, term := range []string{"bee", "cat", "dog", "eel"} {
		w.expect(term, w.review(lan, w.wordID(animals.ID, term), domain.Good, ""), "3 days, known false")
	}
	w.expect("the last of today", w.review(lan, w.wordID(foods.ID, "jam"), domain.Hard, ""), "1 days, known false")
	w.expect("done for today", w.home(lan), "0+0 streak 1 next 2026-12-17: 3; Lớp 1/Animals 1 of 7, due 0; Lớp 2/Animals 1 of 7, due 0; Lớp 2/Foods 0 of 1, due 0")

	w.now = w.now.AddDate(0, 0, 3)
	w.expect("three days on, the streak is over", w.home(lan), "5+2 streak 0; Lớp 1/Animals 1 of 7, due 6; Lớp 2/Animals 1 of 7, due 6; Lớp 2/Foods 0 of 1, due 1")
	w.expect("the longest due first", w.session(lan, "", "")[:3], "jam")
	w.expect("the interval grows", w.review(lan, w.wordID(animals.ID, "cat"), domain.Good, ""), "8 days, known true")
}

func TestADayOfPracticeEndsAtTheStudentsMidnight(t *testing.T) {
	w := newWorld(t)
	lan := w.user("student", "Lan")
	list := w.list(w.a, "Animals", "ant", "bee", "cat", "dog", "eel", "fox", "gnu")
	class := w.class(w.a, "Lớp 1", lan)
	w.give(list.ID, class)
	w.exec(`UPDATE app.flashcard_assignments SET new_words_per_day = 5 WHERE class_id = $1`, class)

	w.now = time.Date(2026, 12, 16, 16, 59, 0, 0, time.UTC)
	for _, term := range []string{"ant", "bee", "cat", "dog", "eel"} {
		w.review(lan, w.wordID(list.ID, term), domain.Easy, "")
	}
	w.expect("a minute before midnight", w.home(lan), "0+0 streak 1 next 2026-12-17: 2; Lớp 1/Animals 5 of 7, due 0")
	w.now = w.now.Add(2 * time.Minute)
	w.expect("a minute after", w.home(lan), "0+2 streak 1; Lớp 1/Animals 5 of 7, due 2")
	w.review(lan, w.wordID(list.ID, "fox"), domain.Easy, "")
	w.expect("two days in a row", w.home(lan), "0+1 streak 2; Lớp 1/Animals 6 of 7, due 1")
	w.expect("the days kept", w.id(`SELECT string_agg(day || ':' || reviews, ' ' ORDER BY day) FROM app.practice_days WHERE student_id = $1`, lan), "2026-12-16:5 2026-12-17:1")
	w.exec(`UPDATE app.users SET time_zone = 'Europe/London' WHERE id = $1`, lan)
	w.expect("in London it is still the 16th", w.home(lan), "0+0 streak 1 next 2026-12-17: 1; Lớp 1/Animals 6 of 7, due 0")
}

func TestWhoIsRemindedToPractise(t *testing.T) {
	evening := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		now     time.Time
		arrange func(w *world, student, list, class string)
		want    string
	}{
		"at seven in the evening":  {evening, nil, "3 on 2026-12-16"},
		"a minute before seven":    {evening.Add(-time.Minute), nil, "0 on 0001-01-01"},
		"a minute before midnight": {evening.Add(5*time.Hour - time.Minute), nil, "3 on 2026-12-16"},
		"after midnight":           {evening.Add(5 * time.Hour), nil, "0 on 0001-01-01"},
		"in a zone where it is noon": {evening, func(w *world, student, _, _ string) {
			w.exec(`UPDATE app.users SET time_zone = 'Europe/London' WHERE id = $1`, student)
		}, "0 on 0001-01-01"},
		"after practising today":     {evening, func(w *world, student, _, _ string) { w.practised(student, "2026-12-16") }, "0 on 2026-12-16"},
		"after practising yesterday": {evening, func(w *world, student, _, _ string) { w.practised(student, "2026-12-15") }, "3 on 2026-12-16"},
		"with nothing due": {evening, func(w *world, student, list, _ string) {
			w.exec(`INSERT INTO app.word_reviews (student_id, word_id, ease, interval_days, repetitions, lapses, due_at, last_grade, last_review_id, first_reviewed_at, last_reviewed_at)
				 SELECT $1, id, 2.5, 7, 1, 0, '2026-12-20', 4, gen_random_uuid(), '2026-12-13', '2026-12-13' FROM app.words WHERE list_id = $2`, student, list)
		}, "0 on 2026-12-16"},
		"with the reminder off": {evening, func(w *world, _, _, class string) {
			w.exec(`UPDATE app.flashcard_assignments SET daily_reminder = false WHERE class_id = $1`, class)
		}, "0 on 2026-12-16"},
		"with it on in another of their classes": {evening, func(w *world, student, list, class string) {
			w.exec(`UPDATE app.flashcard_assignments SET daily_reminder = false WHERE class_id = $1`, class)
			w.give(list, w.class(w.b, "Lớp khác", student))
		}, "3 on 2026-12-16"},
		"with no class": {evening, func(w *world, student, _, _ string) {
			w.exec(`DELETE FROM app.class_members WHERE user_id = $1`, student)
		}, "0 on 2026-12-16"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			student := w.user("student", "Lan")
			list := w.list(w.a, "Animals", "ant", "bee", "cat")
			class := w.class(w.a, "Lớp 1", student)
			w.give(list.ID, class)
			if c.arrange != nil {
				c.arrange(w, student, list.ID, class)
			}
			got, err := w.app.Queries.Reminder.Handle(context.Background(), query.Reminder{StudentID: student, Now: c.now})
			if err != nil {
				t.Fatal(err)
			}
			w.expect("the reminder", fmt.Sprintf("%d on %s", got.Due, got.Day.Format(time.DateOnly)), c.want)
		})
	}
}

func TestAStudentReachesTheRecordingsOfTheListsTheyPractise(t *testing.T) {
	w := newWorld(t)
	student, other := w.user("student", "Lan"), w.user("student", "Minh")
	list := w.list(w.a, "Animals", "ant")
	class := w.class(w.a, "Lớp 1", student)
	w.class(w.a, "Lớp 2", other)
	sound := w.id(`INSERT INTO app.media_assets (kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
		 VALUES ('audio', $1, 'audio/mpeg', 10, 1000, 'a.mp3', sha256('a'), $2, $2) RETURNING id::text`, uuid.NewString(), w.a)
	w.exec(`UPDATE app.words SET audio_asset_id = $2, audio_asset_kind = 'audio' WHERE list_id = $1`, list.ID, sound)
	reaches := func(who string) bool {
		t.Helper()
		ok, err := w.app.Queries.AssetReach.Handle(context.Background(), query.AssetReach{StudentID: who, AssetID: sound})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if reaches(student) {
		t.Error("a student reaches the recording of a list no class of theirs practises")
	}
	w.give(list.ID, class)
	if !reaches(student) || reaches(other) {
		t.Errorf("the class's student reaches it: %v, a student of another class: %v", reaches(student), reaches(other))
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, class)
	if reaches(student) {
		t.Error("a student of an archived class still reaches the recording")
	}
}

func TestAGradeSentAgainChangesNothing(t *testing.T) {
	w := newWorld(t)
	lan := w.user("student", "Lan")
	list := w.list(w.a, "Animals", "ant")
	w.give(list.ID, w.class(w.a, "Lớp 1", lan))
	send := command.Review{StudentID: lan, WordID: w.wordID(list.ID, "ant"), ReviewID: uuid.NewString(), Grade: domain.Easy}
	first, err := w.app.Commands.Review.Handle(context.Background(), send)
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(time.Hour)
	send.Grade = domain.Again
	again, err := w.app.Commands.Review.Handle(context.Background(), send)
	if err != nil || !again.DueAt.Equal(first.DueAt) || again.IntervalDays != 7 || !again.Known {
		t.Errorf("sent again: %+v %v, want %+v", again, err, first)
	}
	w.expect("one review counted", w.id(`SELECT reviews::text FROM app.practice_days WHERE student_id = $1`, lan), "1")
	send.ReviewID, send.Grade = uuid.NewString(), domain.Grade(9)
	if _, err := w.app.Commands.Review.Handle(context.Background(), send); !errors.Is(err, domain.ErrUnknownGrade) {
		t.Errorf("a grade that is none: %v", err)
	}
}

func TestALessonAsksForEveryWordOfItsList(t *testing.T) {
	w := newWorld(t)
	lan, other := w.user("student", "Lan"), w.user("student", "Minh")
	terms := make([]string, 53)
	for i := range terms {
		terms[i] = fmt.Sprintf("w%02d", i)
	}
	list := w.list(w.a, "Unit 1", terms...)
	stray := w.list(w.a, "Stray", "stray")
	w.give(stray.ID, w.class(w.a, "Lớp 1", lan))
	course := w.id(`INSERT INTO app.courses (owner_id, title, created_by) VALUES ($1, 'Khoá', $1) RETURNING id::text`, w.a)
	unit := w.id(`INSERT INTO app.course_units (course_id, ordinal, title, release_rule) VALUES ($1, 0, 'Bài', 'open') RETURNING id::text`, course)
	lesson := w.id(`INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, word_list_id) VALUES ($1, 0, 'flashcards', 'Từ', $2) RETURNING id::text`, unit, list.ID)

	w.expect("no lesson is known yet", w.session(lan, "", lesson), domain.ErrLessonNotFound.Error())
	w.app.WithLessons(lessons{lan + lesson: list.ID})
	w.expect("fifty at a time, and no allowance", w.session(lan, "", lesson)[len(strings.Join(terms[:50], "* "))+1:], " +3")
	w.expect("not the student's lesson", w.session(other, "", lesson), domain.ErrLessonNotFound.Error())
	var invalid *domain.ValidationError
	if _, err := w.app.Queries.Session.Handle(context.Background(), query.Session{StudentID: lan, ListID: list.ID, LessonID: lesson}); !errors.As(err, &invalid) {
		t.Errorf("a list and a lesson: %v", err)
	}
	w.expect("a word outside the lesson", w.review(lan, w.wordID(stray.ID, "stray"), domain.Good, lesson), domain.ErrWordNotFound.Error())
	w.expect("a word of it outside the lesson's mode", w.review(lan, w.wordID(list.ID, "w00"), domain.Good, ""), domain.ErrWordNotFound.Error())
	done := func() string {
		return w.id(`SELECT count(*)::text FROM app.lesson_progress WHERE lesson_id = $1 AND student_id = $2`, lesson, lan)
	}
	for _, term := range terms[:52] {
		w.review(lan, w.wordID(list.ID, term), domain.Again, lesson)
	}
	w.expect("one word short", done(), "0")
	w.review(lan, w.wordID(list.ID, "w52"), domain.Again, lesson)
	w.expect("every word graded", done(), "1")
	w.expect("graded once more", w.review(lan, w.wordID(list.ID, "w52"), domain.Good, lesson), "3 days, known false")
	w.expect("still once", done(), "1")
}

func TestTwoGradesAtOnceWaitForEachOther(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	app := application.New(repositories.NewPostgres(db.NewContext(pool)))
	one := func(sql string, args ...any) string {
		t.Helper()
		var id string
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	person := func(role string) string {
		return one(`INSERT INTO app.users (email, full_name, role_id) VALUES ($1, 'Ai đó', (SELECT id FROM app.roles WHERE builtin_key = $2)) RETURNING id::text`, uuid.NewString()+"@example.com", role)
	}
	teacher, student := person("teacher"), person("student")
	class := one(`INSERT INTO app.classes (name, teacher_id) VALUES ('Lớp', $1) RETURNING id::text`, teacher)
	one(`INSERT INTO app.class_members (class_id, user_id, joined_via) VALUES ($1, $2, 'admin') RETURNING class_id::text`, class, student)
	list := one(`INSERT INTO app.word_lists (owner_id, name, created_by) VALUES ($1, 'Từ', $1) RETURNING id::text`, teacher)
	one(`INSERT INTO app.flashcard_assignments (word_list_id, class_id, assigned_by) VALUES ($1, $2, $3) RETURNING id::text`, list, class, teacher)
	t.Cleanup(func() {
		for _, sql := range []string{`DELETE FROM app.classes WHERE id = $1`, `DELETE FROM app.word_lists WHERE id = $1`} {
			if _, err := pool.Exec(context.Background(), sql, map[bool]string{true: class, false: list}[strings.Contains(sql, "classes")]); err != nil {
				t.Logf("cleanup: %v", err)
			}
		}
	})

	for round := range 10 {
		word := one(`INSERT INTO app.words (list_id, ordinal, term) VALUES ($1, $2, $3) RETURNING id::text`, list, round, fmt.Sprint("word ", round))
		grade := func(reviewID string) func() error {
			return func() error {
				_, err := app.Commands.Review.Handle(ctx, command.Review{StudentID: student, WordID: word, ReviewID: reviewID, Grade: domain.Good})
				return err
			}
		}
		kept := func() string {
			return one(`SELECT repetitions || ' ' || interval_days || ' ' || (SELECT sum(reviews) FROM app.practice_days WHERE student_id = $1) FROM app.word_reviews WHERE student_id = $1 AND word_id = $2`, student, word)
		}
		same := uuid.NewString()
		if err := errors.Join(atOnce(grade(same), grade(same), grade(same))...); err != nil {
			t.Fatal(err)
		}
		if got, want := kept(), fmt.Sprint("1 3 ", 3*round+1); got != want {
			t.Fatalf("one grade sent three times at once: %s, want %s", got, want)
		}
		if err := errors.Join(atOnce(grade(uuid.NewString()), grade(uuid.NewString()))...); err != nil {
			t.Fatal(err)
		}
		if got, want := kept(), fmt.Sprint("3 20 ", 3*round+3); got != want {
			t.Fatalf("two more grades at once: %s, want %s", got, want)
		}
	}
}
