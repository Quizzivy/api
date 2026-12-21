//go:build integration

package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/application/query"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/shared/access"
)

func TestAListIsMadeChangedAndDeletedByItsOwnerAlone(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list, err := w.app.Commands.CreateList.Handle(ctx, command.CreateList{By: by(w.a), Fields: domain.ListFields{
		Name: text(" Sân ga "), Level: text("a2"), Description: text("Unit 5"),
	}})
	if err != nil || list.Name != "Sân ga" || list.Level != "a2" || list.Description != "Unit 5" || list.Access != domain.AccessOwner ||
		list.OwnerID != w.a || list.OwnerName != "Cô An" || list.WordCount != 0 {
		t.Fatalf("the new list is %+v, %v", list, err)
	}
	changed, err := w.app.Commands.UpdateList.Handle(ctx, command.UpdateList{By: by(w.a), ID: list.ID, Fields: domain.ListFields{Name: text("Nhà ga"), Level: text("")}})
	if err != nil || changed.Name != "Nhà ga" || changed.Level != "" || changed.Description != "Unit 5" {
		t.Fatalf("the changed list is %+v, %v", changed, err)
	}
	if _, err := w.app.Commands.UpdateList.Handle(ctx, command.UpdateList{By: by(w.a), ID: list.ID, Fields: domain.ListFields{Name: text("Nhà ga")}}); err != nil {
		t.Fatal(err)
	}
	for name, id := range map[string]string{"another teacher's": list.ID, "a missing": uuid.NewString()} {
		_, read := w.app.Queries.GetList.Handle(ctx, query.GetList{Scope: by(w.b).Scope, ID: id})
		_, write := w.app.Commands.UpdateList.Handle(ctx, command.UpdateList{By: by(w.b), ID: id, Fields: domain.ListFields{Name: text("x")}})
		_, remove := w.app.Commands.DeleteList.Handle(ctx, command.DeleteList{By: by(w.b), ID: id})
		_, words := w.app.Queries.Words.Handle(ctx, query.Words{Scope: by(w.b).Scope, Filter: domain.WordFilter{ListID: id}})
		_, stats := w.app.Queries.Stats.Handle(ctx, query.Stats{Scope: by(w.b).Scope, ListID: id})
		_, classes := w.app.Queries.Classes.Handle(ctx, query.Classes{Scope: by(w.b).Scope, ListID: id})
		for _, err := range []error{read, write, remove, words, stats, classes} {
			if !errors.Is(err, domain.ErrListNotFound) {
				t.Errorf("%s list answers %v", name, err)
			}
		}
	}
	if read, err := w.app.Queries.GetList.Handle(ctx, query.GetList{Scope: admin(w.b).Scope, ID: list.ID}); err != nil || read.Access != domain.AccessOwner {
		t.Errorf("scope.all reads %+v, %v", read, err)
	}
	if _, err := w.app.Commands.DeleteList.Handle(ctx, command.DeleteList{By: by(w.a), ID: list.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.app.Queries.GetList.Handle(ctx, query.GetList{Scope: by(w.a).Scope, ID: list.ID}); !errors.Is(err, domain.ErrListNotFound) {
		t.Errorf("the deleted list answers %v", err)
	}
	want := []string{
		`word_list.created {"name": "Sân ga"}`,
		`word_list.updated {"name": {"new": "Nhà ga", "old": "Sân ga"}, "level": {"new": null, "old": "a2"}}`,
		`word_list.deleted {"name": "Nhà ga"}`,
	}
	if got := w.audits(w.a); !slices.Equal(got, want) {
		t.Errorf("the log holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestTheListsPageShowsTheCallersOwnWithTheirClasses(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	lan, minh, gone := w.user("student", "Lan"), w.user("student", "Minh"), w.user("student", "Đã khoá")
	w.exec(`UPDATE app.users SET disabled_at = now() WHERE id = $1`, gone)
	first := w.list(w.a, "Sân bay", "customs", "delay")
	second := w.list(w.a, "100% khó")
	w.list(w.b, "Sân bay của Bình")
	w.exec(`ALTER TABLE app.word_lists DISABLE TRIGGER word_lists_set_updated_at`)
	w.exec(`UPDATE app.word_lists SET updated_at = now() - interval '1 day' WHERE id = $1`, first.ID)
	w.give(first.ID, w.class(w.a, "Lớp B", lan, minh, gone))
	w.give(first.ID, w.class(w.a, "Lớp A", lan))
	w.give(first.ID, w.class(w.b, "Lớp của Bình", w.user("student", "Học viên của Bình")))
	archived := w.class(w.a, "Lớp cũ", w.user("student", "Học viên cũ"))
	w.give(first.ID, archived)
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, archived)
	w.graded(lan, w.wordID(first.ID, "customs"), 3, 7)

	read := func(filter domain.ListFilter) query.ListPage {
		t.Helper()
		page, err := w.app.Queries.Lists.Handle(ctx, query.Lists{Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	page := read(domain.ListFilter{UserID: w.a, Figures: true})
	if len(page.Items) != 2 || page.Page.Total != 2 || page.Page.Size != 24 || page.Items[0].ID != second.ID || page.Items[1].ID != first.ID {
		t.Fatalf("the page is %+v", page)
	}
	card := page.Items[1]
	if card.WordCount != 2 || len(card.Classes) != 2 || card.Classes[0].Name != "Lớp A" || card.Classes[1].Name != "Lớp B" || percent(card.MasteredPercent) != "25%" {
		t.Errorf("the card is %+v at %s", card, percent(card.MasteredPercent))
	}
	if empty := page.Items[0]; len(empty.Classes) != 0 || empty.MasteredPercent != nil {
		t.Errorf("a list no class has shows %+v", empty)
	}
	if plain := read(domain.ListFilter{UserID: w.a}).Items[1]; plain.MasteredPercent != nil || len(plain.Classes) != 2 {
		t.Errorf("without the figures the card is %+v", plain)
	}
	for q, want := range map[string]int{"san BAY": 1, "100%": 1, "%": 1, "Bình": 0} {
		if got := read(domain.ListFilter{UserID: w.a, Query: q}).Page.Total; got != want {
			t.Errorf("searching %q finds %d, want %d", q, got, want)
		}
	}
	if past := read(domain.ListFilter{UserID: w.a, Page: 2, Limit: 1}); len(past.Items) != 1 || past.Items[0].ID != first.ID || past.Page.Total != 2 {
		t.Errorf("the second page of one is %+v", past)
	}
}

func TestAListTellsItsOwnerAloneHowManyTeachersHaveIt(t *testing.T) {
	w := newWorld(t)
	list := w.list(w.a, "Sân bay")
	for _, teacher := range []string{w.b, w.user("teacher", "Cô Chi")} {
		w.exec(`INSERT INTO app.content_shares (kind, word_list_id, granted_by, grantee_id, access) VALUES ('word_list', $1, $2, $3, 'use')`, list.ID, w.a, teacher)
	}
	read := func(scope access.Scope) int {
		t.Helper()
		got, err := w.app.Queries.GetList.Handle(context.Background(), query.GetList{Scope: scope, ID: list.ID})
		if err != nil {
			t.Fatal(err)
		}
		return got.SharedWith
	}
	if owner, grantee, admin := read(by(w.a).Scope), read(by(w.b).Scope), read(access.Scope{UserID: w.b, All: true}); owner != 2 || grantee != 0 || admin != 2 {
		t.Errorf("the owner reads %d, a grantee %d, an Admin %d, want 2, 0 and 2", owner, grantee, admin)
	}
	page, err := w.app.Queries.Lists.Handle(context.Background(), query.Lists{Filter: domain.ListFilter{UserID: w.a}})
	if err != nil || len(page.Items) != 1 || page.Items[0].SharedWith != 2 {
		t.Errorf("the card is %+v, %v", page.Items, err)
	}
}

func TestAListInUseIsNotDeleted(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Đang học")
	class, others := w.class(w.a, "Lớp A"), w.class(w.b, "Lớp của Bình")
	w.give(list.ID, class)
	w.give(list.ID, others)
	course := w.id(`INSERT INTO app.courses (owner_id, title, created_by) VALUES ($1, 'Khoá', $1) RETURNING id::text`, w.a)
	unit := w.id(`INSERT INTO app.course_units (course_id, ordinal, title, release_rule) VALUES ($1, 0, 'Chương 1', 'open') RETURNING id::text`, course)
	lesson := w.id(`INSERT INTO app.course_lessons (unit_id, ordinal, kind, title, word_list_id) VALUES ($1, 0, 'flashcards', 'Học từ', $2) RETURNING id::text`, unit, list.ID)

	remove := func(who string) error {
		_, err := w.app.Commands.DeleteList.Handle(ctx, command.DeleteList{By: by(who), ID: list.ID})
		return err
	}
	var inUse *domain.InUseError
	if err := remove(w.a); !errors.As(err, &inUse) || !slices.Equal(inUse.Classes, []domain.Use{{ID: class, Name: "Lớp A"}}) ||
		!slices.Equal(inUse.Lessons, []domain.Use{{ID: lesson, Name: "Học từ"}}) || inUse.Others != 1 {
		t.Fatalf("the refusal is %+v", inUse)
	}
	w.exec(`DELETE FROM app.flashcard_assignments WHERE class_id = $1`, others)
	w.exec(`UPDATE app.courses SET deleted_at = now() WHERE id = $1`, course)
	if err := remove(w.a); !errors.As(err, &inUse) || len(inUse.Lessons) != 0 || inUse.Others != 0 {
		t.Fatalf("with the course deleted the refusal is %+v", inUse)
	}
	w.exec(`UPDATE app.classes SET archived_at = now() WHERE id = $1`, class)
	if err := remove(w.a); err != nil {
		t.Fatalf("an archived class stops the deletion: %v", err)
	}
	if left := w.id(`SELECT count(*)::text FROM app.flashcard_assignments WHERE word_list_id = $1`, list.ID); left != "0" {
		t.Errorf("%s classes still have the deleted list", left)
	}
}
