//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/actor"
)

func settings(words int, reminder bool) domain.ClassSettings {
	return domain.ClassSettings{NewWordsPerDay: &words, DailyReminder: &reminder}
}

func shown(classes ...domain.ClassProgress) string {
	out := make([]string, len(classes))
	for i, class := range classes {
		out[i] = fmt.Sprintf("%s %d %t %d", class.Class.Name, class.NewWordsPerDay, class.DailyReminder, class.Students)
	}
	return strings.Join(out, "; ")
}

func TestAListIsGivenToClassesOneSettingEach(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	list := w.list(w.a, "Animals", "ant")
	first, second := w.class(w.a, "Lớp 1", w.user("student", "Lan")), w.class(w.a, "Lớp 2")
	theirs, old := w.class(w.b, "Lớp B"), w.class(w.a, "Lớp cũ")
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, old)
	add := func(who actor.Actor, set domain.ClassSettings, ids ...string) (string, error) {
		classes, err := w.app.Commands.AddClasses.Handle(ctx, command.AddClasses{By: who, ListID: list.ID, ClassIDs: ids, Settings: set})
		return shown(classes...), err
	}
	given := func() string {
		return w.id(`SELECT coalesce(string_agg(c.name || ' ' || f.new_words_per_day, '; ' ORDER BY c.name), '') FROM app.flashcard_assignments f JOIN app.classes c ON c.id = f.class_id WHERE f.word_list_id = $1`, list.ID)
	}
	for name, c := range map[string]struct {
		who  actor.Actor
		ids  []string
		want error
	}{
		"another teacher's class":         {by(w.a), []string{first, theirs}, domain.ErrClassNotFound},
		"another teacher's, for an admin": {admin(w.a), []string{first, theirs}, domain.ErrClassNotFound},
		"a class that is not there":       {by(w.a), []string{first, uuid.NewString()}, domain.ErrClassNotFound},
		"an archived class":               {by(w.a), []string{first, old}, domain.ErrClassArchived},
		"a list the caller cannot read":   {by(w.b), []string{theirs}, domain.ErrListNotFound},
	} {
		if _, err := add(c.who, settings(10, true), c.ids...); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	w.expect("nothing was given", given(), "")

	got, err := add(by(w.a), settings(5, false), first, first)
	if err != nil {
		t.Fatal(err)
	}
	w.expect("one class, named twice", got, "Lớp 1 5 false 1")
	got, err = add(by(w.a), settings(20, true), second, first)
	if err != nil {
		t.Fatal(err)
	}
	w.expect("the first keeps its own", got, "Lớp 1 5 false 1; Lớp 2 20 true 0")

	update := func(who actor.Actor, class string, set domain.ClassSettings) (string, error) {
		changed, err := w.app.Commands.UpdateClass.Handle(ctx, command.UpdateClass{By: who, ListID: list.ID, ClassID: class, Settings: set})
		return shown(changed), err
	}
	got, err = update(by(w.a), first, domain.ClassSettings{NewWordsPerDay: settings(15, true).NewWordsPerDay})
	if err != nil {
		t.Fatal(err)
	}
	w.expect("one setting of one class", got, "Lớp 1 15 false 1")
	if _, err := update(by(w.a), first, settings(15, false)); err != nil {
		t.Fatal(err)
	}
	w.expect("the other class", given(), "Lớp 1 15; Lớp 2 20")
	remove := func(who actor.Actor, class string) error {
		_, err := w.app.Commands.RemoveClass.Handle(ctx, command.RemoveClass{By: who, ListID: list.ID, ClassID: class})
		return err
	}
	for name, c := range map[string]struct {
		who   actor.Actor
		class string
		want  error
	}{
		"a class without the list":  {by(w.a), theirs, domain.ErrClassNotFound},
		"another teacher's list":    {by(w.b), first, domain.ErrListNotFound},
		"a class that is not there": {by(w.a), uuid.NewString(), domain.ErrClassNotFound},
	} {
		if _, err := update(c.who, c.class, settings(5, true)); !errors.Is(err, c.want) {
			t.Errorf("update, %s: %v, want %v", name, err, c.want)
		}
		if err := remove(c.who, c.class); !errors.Is(err, c.want) {
			t.Errorf("remove, %s: %v, want %v", name, err, c.want)
		}
	}
	w.graded(w.id(`SELECT user_id::text FROM app.class_members WHERE class_id = $1`, first), w.wordID(list.ID, "ant"), 4, 7)
	if err := remove(by(w.a), first); err != nil {
		t.Fatal(err)
	}
	w.expect("one is left", given(), "Lớp 2 20")
	w.expect("what the student knows stays", w.id(`SELECT count(*)::text FROM app.word_reviews r JOIN app.words w ON w.id = r.word_id WHERE w.list_id = $1`, list.ID), "1")

	audits := w.audits(w.a)
	w.expect("the audit log", strings.Join(audits[len(audits)-4:], "\n"), strings.Join([]string{
		fmt.Sprintf(`word_list.class_added {"classId": "%s", "dailyReminder": false, "newWordsPerDay": 5}`, first),
		fmt.Sprintf(`word_list.class_added {"classId": "%s", "dailyReminder": true, "newWordsPerDay": 20}`, second),
		fmt.Sprintf(`word_list.class_updated {"classId": "%s", "newWordsPerDay": {"new": 15, "old": 5}}`, first),
		fmt.Sprintf(`word_list.class_removed {"classId": "%s"}`, first),
	}, "\n"))
}

func TestAnArchivedClassStaysInTheListsClassesLast(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	list := w.list(w.a, "Animals", "ant")
	old, current := w.class(w.a, "Lớp 1", w.user("student", "Lan")), w.class(w.a, "Lớp 2")
	if _, err := w.app.Commands.AddClasses.Handle(ctx, command.AddClasses{By: by(w.a), ListID: list.ID, ClassIDs: []string{old, current}, Settings: settings(10, true)}); err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, old)
	classes, err := w.app.Queries.Classes.Handle(ctx, query.Classes{Scope: by(w.a).Scope, ListID: list.ID})
	if err != nil {
		t.Fatal(err)
	}
	w.expect("the classes", shown(classes...), "Lớp 2 10 true 0; Lớp 1 10 true 1")
	if len(classes) != 2 || classes[0].Archived || !classes[1].Archived {
		t.Errorf("archived are %+v", classes)
	}
	if _, err := w.app.Queries.Students.Handle(ctx, query.Students{Scope: by(w.a).Scope, Filter: domain.StudentFilter{ListID: list.ID, ClassID: old}}); err != nil {
		t.Errorf("the archived class's students: %v", err)
	}
}
