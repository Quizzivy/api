//go:build integration

package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"quizzivy/internal/modules/vocabulary/application"
	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/modules/vocabulary/repositories"
	"quizzivy/internal/platform/db"
)

func atOnce(runs ...func() error) []error {
	errs := make([]error, len(runs))
	var wait sync.WaitGroup
	for i, run := range runs {
		wait.Go(func() { errs[i] = run() })
	}
	wait.Wait()
	return errs
}

func TestTwoTeachersWritingAtOnceWaitForEachOther(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, db.TestDSN(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	app := application.New(repositories.NewPostgres(db.NewContext(pool)))
	var owner string
	if err := pool.QueryRow(ctx, `INSERT INTO app.users (email, full_name, role_id) VALUES ($1, 'Cô An', (SELECT id FROM app.roles WHERE builtin_key = 'teacher')) RETURNING id::text`,
		uuid.NewString()+"@example.com").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, sql := range []string{
			`DELETE FROM app.words WHERE list_id IN (SELECT id FROM app.word_lists WHERE owner_id = $1)`,
			`DELETE FROM app.word_lists WHERE owner_id = $1`,
		} {
			if _, err := pool.Exec(context.Background(), sql, owner); err != nil {
				t.Logf("cleanup: %v", err)
			}
		}
	})
	list := func(name string) string {
		t.Helper()
		made, err := app.Commands.CreateList.Handle(ctx, command.CreateList{By: by(owner), Fields: domain.ListFields{Name: &name}})
		if err != nil {
			t.Fatal(err)
		}
		return made.ID
	}
	add := func(list, term string) (domain.Word, error) {
		return app.Commands.AddWord.Handle(ctx, command.AddWord{By: by(owner), ListID: list, Fields: domain.WordFields{Term: &term}})
	}
	first, second := list("Một"), list("Hai")

	for round := range 10 {
		term := fmt.Sprint("word ", round)
		same := func() error { _, err := add(first, term); return err }
		errs := atOnce(same, same)
		if (errs[0] == nil) == (errs[1] == nil) || !errors.Is(errors.Join(errs...), domain.ErrWordExists) {
			t.Fatalf("the same word twice at once: %v", errs)
		}
	}

	move := func(word domain.Word, from, to string) func() error {
		return func() error {
			result, err := app.Commands.BulkWords.Handle(ctx, command.BulkWords{By: by(owner), ListID: from,
				Bulk: domain.Bulk{Action: domain.BulkMove, TargetListID: to, WordIDs: []string{word.ID}}})
			if err == nil && result.Done != 1 {
				return fmt.Errorf("moved %+v", result)
			}
			return err
		}
	}
	for round := range 10 {
		there, err := add(first, fmt.Sprint("there ", round))
		if err != nil {
			t.Fatal(err)
		}
		back, err := add(second, fmt.Sprint("back ", round))
		if err != nil {
			t.Fatal(err)
		}
		if errs := atOnce(move(there, first, second), move(back, second, first)); errors.Join(errs...) != nil {
			t.Fatalf("two opposite moves at once: %v", errs)
		}
	}

	errs := atOnce(
		func() error {
			_, err := app.Commands.DeleteList.Handle(ctx, command.DeleteList{By: by(owner), ID: first})
			return err
		},
		func() error { _, err := add(first, "late"); return err })
	if errs[0] != nil || errs[1] != nil && !errors.Is(errs[1], domain.ErrListNotFound) {
		t.Errorf("a word added while its list is deleted: %v", errs)
	}
}
