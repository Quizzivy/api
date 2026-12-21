//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"quizzivy/gen/openapi"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
)

func (w *world) practised(student, day string) {
	w.exec(`INSERT INTO app.practice_days (student_id, day, reviews) VALUES ($1, $2::date, 1)`, student, day)
}

func TestHowAListIsGoingWithTheCallersOwnStudents(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Sân bay", "new", "mastered", "hard", "learning")
	var students []string
	for i := range 3 {
		students = append(students, w.user("student", fmt.Sprint("Học viên ", i)))
	}
	other := w.user("student", "Học viên của Bình")
	class := w.class(w.a, "Lớp A", students...)
	w.give(list.ID, class)
	small := w.class(w.a, "Lớp nhỏ", students[0])
	w.give(list.ID, small)
	theirs := w.class(w.b, "Lớp của Bình", other)
	w.give(list.ID, theirs)
	idle := w.class(w.a, "Lớp không học")
	for i, student := range append(students, other) {
		w.graded(student, w.wordID(list.ID, "mastered"), 3, 7)
		w.graded(student, w.wordID(list.ID, "hard"), 1+i%2, 7)
	}
	w.graded(other, w.wordID(list.ID, "new"), 4, 30)
	w.graded(students[0], w.wordID(list.ID, "learning"), 3, 6)

	told := func(who string, figures bool, band domain.Band) string {
		t.Helper()
		page := w.words(by(who), domain.WordFilter{ListID: list.ID, Figures: figures, Band: band})
		out := []string{fmt.Sprint(page.Page.Total)}
		for _, row := range page.Items {
			figure := "none"
			if row.Tally != nil {
				figure = fmt.Sprintf("%s/%d", row.Tally.Band(), row.Tally.KnownPercent())
			}
			out = append(out, row.Term+"="+figure)
		}
		return strings.Join(out, " ")
	}
	if got := told(w.a, true, ""); got != "4 new=not_started/0 mastered=mastered/100 hard=hard/33 learning=learning/0" {
		t.Errorf("the words are %s", got)
	}
	if got := told(w.a, false, ""); got != "4 new=none mastered=none hard=none learning=none" {
		t.Errorf("without the figures the words are %s", got)
	}
	if got := told(w.a, true, domain.BandHard); got != "1 hard=hard/33" {
		t.Errorf("the hard words are %s", got)
	}

	stats := func(who, classID string) (string, error) {
		s, err := w.app.Queries.Stats.Handle(ctx, query.Stats{Scope: by(who).Scope, ListID: list.ID, ClassID: classID})
		hardest := "none"
		if s.Hardest != nil {
			hardest = fmt.Sprintf("%s/%d", s.Hardest.Term, s.Hardest.ForgottenBy)
		}
		return fmt.Sprintf("%d/%d %s %d %d %d %d %s", s.Practising, s.Assigned, percent(s.KnownPercent),
			s.Bands[domain.BandNotStarted], s.Bands[domain.BandLearning], s.Bands[domain.BandHard], s.Bands[domain.BandMastered], hardest), err
	}
	for classID, want := range map[string]string{"": "3/3 33% 1 1 1 1 hard/2", small: "1/1 25% 1 2 0 1 hard/1"} {
		if got, err := stats(w.a, classID); err != nil || got != want {
			t.Errorf("the figures of %q are %s, %v, want %s", classID, got, err, want)
		}
	}
	for _, classID := range []string{theirs, idle} {
		if _, err := stats(w.a, classID); !errors.Is(err, domain.ErrClassNotFound) {
			t.Errorf("the figures of another class answer %v", err)
		}
	}
	for q, want := range map[string]int{"HAR": 1, "xyz": 0} {
		if got := w.words(by(w.a), domain.WordFilter{ListID: list.ID, Query: q}).Page.Total; got != want {
			t.Errorf("searching %q finds %d words", q, got)
		}
	}
}

func TestTheClassesAndStudentsOfAListCountTheWeekInEachZone(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Sân bay", "one", "two")
	names := []string{"An", "Bảo", "Chi", "Dũng", "Em"}
	ids := map[string]string{}
	for _, name := range names {
		ids[name] = w.user("student", name)
	}
	class := w.class(w.a, "Lớp A", ids["An"], ids["Bảo"], ids["Chi"], ids["Dũng"], ids["Em"])
	w.give(list.ID, class)
	w.give(list.ID, w.class(w.b, "Lớp của Bình"))
	w.practised(ids["An"], "2026-12-14")
	w.practised(ids["Bảo"], "2026-12-13")
	w.practised(ids["Chi"], "2026-12-01")
	w.practised(ids["Em"], "2026-12-16")
	w.practised(ids["Em"], "2026-12-02")
	w.graded(ids["An"], w.wordID(list.ID, "one"), 3, 8)
	w.graded(ids["An"], w.wordID(list.ID, "two"), 1, 0)

	classes, err := w.app.Queries.Classes.Handle(ctx, query.Classes{Scope: by(w.a).Scope, ListID: list.ID})
	if err != nil || len(classes) != 1 || classes[0].Class.ID != class || classes[0].NewWordsPerDay != 10 || !classes[0].DailyReminder ||
		classes[0].Students != 5 || classes[0].PractisedThisWeek != 2 || percent(classes[0].KnownPercent) != "10%" {
		t.Fatalf("the classes are %+v, %v", classes, err)
	}

	read := func(filter domain.StudentFilter) string {
		t.Helper()
		filter.ListID, filter.ClassID = list.ID, class
		page, err := w.app.Queries.Students.Handle(ctx, query.Students{Scope: by(w.a).Scope, Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		out := []string{fmt.Sprint(page.Page.Total)}
		for _, s := range page.Items {
			day := "never"
			if s.LastPractisedOn != nil {
				day = s.LastPractisedOn.Format("01-02")
			}
			out = append(out, fmt.Sprintf("%s:%d/%d:%s", s.Student.Name, s.WordsKnown, s.WordsMet, day))
		}
		return strings.Join(out, " ")
	}
	yes, no := true, false
	for _, c := range []struct {
		filter domain.StudentFilter
		want   string
	}{
		{domain.StudentFilter{}, "5 Dũng:0/0:never Chi:0/0:12-01 Bảo:0/0:12-13 An:1/2:12-14 Em:0/0:12-16"},
		{domain.StudentFilter{Practised: &no}, "3 Dũng:0/0:never Chi:0/0:12-01 Bảo:0/0:12-13"},
		{domain.StudentFilter{Query: "dung"}, "1 Dũng:0/0:never"},
		{domain.StudentFilter{Query: "a", Practised: &no, Limit: 1}, "1 Bảo:0/0:12-13"},
		{domain.StudentFilter{Query: "%"}, "0"},
		{domain.StudentFilter{Practised: &yes, Page: 2, Limit: 1}, "2 Em:0/0:12-16"},
	} {
		if got := read(c.filter); got != c.want {
			t.Errorf("the students are %s, want %s", got, c.want)
		}
	}

	w.now = w.now.AddDate(0, 0, 4).Add(8 * 3600 * 1e9)
	w.exec(`UPDATE app.users SET time_zone = 'America/New_York' WHERE id = $1`, ids["Em"])
	if classes, err = w.app.Queries.Classes.Handle(ctx, query.Classes{Scope: by(w.a).Scope, ListID: list.ID}); err != nil || classes[0].PractisedThisWeek != 1 {
		t.Errorf("once Monday begins in Vietnam %d have practised this week, want the one in New York: %v", classes[0].PractisedThisWeek, err)
	}
	if _, err := w.app.Queries.Students.Handle(ctx, query.Students{Scope: by(w.b).Scope, Filter: domain.StudentFilter{ListID: list.ID, ClassID: class}}); !errors.Is(err, domain.ErrListNotFound) {
		t.Errorf("another teacher reads the students: %v", err)
	}
}

func TestAPageIsAsLongAsTheContractSays(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Sân bay")
	class := w.class(w.a, "Lớp A")
	w.give(list.ID, class)
	spec, err := openapi.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	lists, err := w.app.Queries.Lists.Handle(ctx, query.Lists{Filter: domain.ListFilter{UserID: w.a}})
	if err != nil {
		t.Fatal(err)
	}
	students, err := w.app.Queries.Students.Handle(ctx, query.Students{Scope: by(w.a).Scope, Filter: domain.StudentFilter{ListID: list.ID, ClassID: class}})
	if err != nil {
		t.Fatal(err)
	}
	for path, size := range map[string]int{
		"/teacher/word-lists":                                 lists.Page.Size,
		"/teacher/word-lists/{id}/words":                      w.words(by(w.a), domain.WordFilter{ListID: list.ID}).Page.Size,
		"/teacher/word-lists/{id}/classes/{classId}/students": students.Page.Size,
	} {
		limit := spec.Paths.Value(path).Get.Parameters.GetByInAndName("query", "limit")
		if limit == nil || limit.Schema.Value.Default != float64(size) {
			t.Errorf("%s pages by %d, and the contract says otherwise", path, size)
		}
	}
}
