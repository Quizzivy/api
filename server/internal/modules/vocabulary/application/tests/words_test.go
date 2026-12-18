//go:build integration

package application_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"quizzivy/internal/modules/vocabulary/application/command"
	"quizzivy/internal/modules/vocabulary/domain"
)

func TestAWordIsAddedChangedAndDeleted(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Sân bay", "customs")
	sound := w.id(`INSERT INTO app.media_assets (kind, storage_key, mime_type, bytes, duration_ms, original_filename, checksum_sha256, uploaded_by, owner_id)
		 VALUES ('audio', $1, 'audio/mpeg', 10, 1000, 'a.mp3', sha256('a'), $2, $2) RETURNING id::text`, uuid.NewString(), w.a)
	w.audio[sound] = w.a
	word, err := w.app.Commands.AddWord.Handle(ctx, command.AddWord{By: by(w.a), ListID: list.ID, Fields: domain.WordFields{
		Term: text("platform"), PartOfSpeech: text("noun"), Meaning: text("sân ga"), Example: text("Platform 9"), AudioAssetID: &sound,
	}})
	if err != nil || w.terms(w.a, list.ID) != "customs platform" {
		t.Fatalf("the word is %+v, %v", word, err)
	}
	update := func(who string, id string, fields domain.WordFields) (domain.Word, error) {
		return w.app.Commands.UpdateWord.Handle(ctx, command.UpdateWord{By: by(who), ID: id, Fields: fields})
	}
	changed, err := update(w.a, word.ID, domain.WordFields{Term: text("Platform"), Meaning: text(""), AudioAssetID: text("")})
	if want := (domain.Word{ID: word.ID, WordText: domain.WordText{Term: "Platform", PartOfSpeech: domain.Noun, Example: "Platform 9"}}); err != nil || changed != want {
		t.Fatalf("the changed word is %+v, %v", changed, err)
	}
	if same, err := update(w.a, word.ID, domain.WordFields{Term: text("Platform")}); err != nil || same != changed {
		t.Fatalf("the same again is %+v, %v", same, err)
	}

	nested := func(name string, want error, run func() error) {
		t.Helper()
		w.exec(`SAVEPOINT s`)
		if err := run(); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
		w.exec(`ROLLBACK TO SAVEPOINT s`)
	}
	add := func(who, listID string, fields domain.WordFields) error {
		_, err := w.app.Commands.AddWord.Handle(ctx, command.AddWord{By: by(who), ListID: listID, Fields: fields})
		return err
	}
	nested("a word the list has in other letters", domain.ErrWordExists, func() error { return add(w.a, list.ID, domain.WordFields{Term: text("CUSTOMS")}) })
	nested("a change into a word the list has", domain.ErrWordExists, func() error {
		_, err := update(w.a, word.ID, domain.WordFields{Term: text("Customs")})
		return err
	})
	nested("a recording of nobody", domain.ErrRecordingNotFound, func() error {
		return add(w.a, list.ID, domain.WordFields{Term: text("x"), AudioAssetID: text(uuid.NewString())})
	})
	nested("a recording removed from storage", domain.ErrRecordingNotFound, func() error {
		w.exec(`UPDATE app.media_assets SET deleted_at = now(), unreferenced_at = now(), purged_at = now() WHERE id = $1`, sound)
		return add(w.a, list.ID, domain.WordFields{Term: text("x"), AudioAssetID: &sound})
	})
	nested("another teacher's list", domain.ErrListNotFound, func() error { return add(w.b, list.ID, domain.WordFields{Term: text("x")}) })
	nested("another teacher's word", domain.ErrWordNotFound, func() error {
		_, err := update(w.b, word.ID, domain.WordFields{Term: text("x")})
		return err
	})
	nested("another teacher's deletion", domain.ErrWordNotFound, func() error {
		_, err := w.app.Commands.DeleteWord.Handle(ctx, command.DeleteWord{By: by(w.b), ID: word.ID})
		return err
	})
	nested("a full list", domain.ErrListFull, func() error {
		w.exec(`INSERT INTO app.words (list_id, ordinal, term) SELECT $1, 100 + n, 'w' || n FROM generate_series(1, 1998) n`, list.ID)
		return add(w.a, list.ID, domain.WordFields{Term: text("x")})
	})

	lan := w.user("student", "Lan")
	w.graded(lan, word.ID, 3, 7)
	if _, err := w.app.Commands.DeleteWord.Handle(ctx, command.DeleteWord{By: by(w.a), ID: word.ID}); err != nil {
		t.Fatal(err)
	}
	if left := w.id(`SELECT count(*)::text FROM app.word_reviews WHERE student_id = $1`, lan); left != "0" || w.terms(w.a, list.ID) != "customs" {
		t.Errorf("after the deletion: %s reviews and the words %s", left, w.terms(w.a, list.ID))
	}
	want := []string{
		`word.created {"term": "platform", "listId": "` + list.ID + `"}`,
		`word.updated {"term": {"new": "Platform", "old": "platform"}, "listId": "` + list.ID + `", "meaning": {"new": null, "old": "sân ga"}, "audioAssetId": {"new": null, "old": "` + sound + `"}}`,
		`word.deleted {"term": "Platform", "listId": "` + list.ID + `"}`,
	}
	if got := w.audits(w.a)[2:]; !slices.Equal(got, want) {
		t.Errorf("the log holds\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestABulkActionOverSomeWords(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	from, to := w.list(w.a, "Từ", "one", "two", "three", "four"), w.list(w.a, "Đến", "zero", "Two")
	theirs := w.list(w.b, "Của Bình", "five")
	lan, his := w.user("student", "Lan"), w.user("student", "Học viên của Bình")
	w.give(from.ID, w.class(w.a, "Lớp A", lan))
	w.give(from.ID, w.class(w.b, "Lớp của Bình", his))
	one, two, three, four := w.wordID(from.ID, "one"), w.wordID(from.ID, "two"), w.wordID(from.ID, "three"), w.wordID(from.ID, "four")
	for _, student := range []string{lan, his} {
		w.graded(student, one, 3, 7)
		w.graded(student, four, 3, 7)
	}
	run := func(who string, listID string, bulk domain.Bulk) (domain.BulkResult, error) {
		return w.app.Commands.BulkWords.Handle(ctx, command.BulkWords{By: by(who), ListID: listID, Bulk: bulk})
	}
	reviews := func(word string) string {
		t.Helper()
		rows, err := w.tx.Query(ctx, `SELECT u.full_name FROM app.word_reviews r JOIN app.users u ON u.id = r.student_id WHERE r.word_id = $1 ORDER BY 1`, word)
		if err != nil {
			t.Fatal(err)
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(names, ", ")
	}

	moved, err := run(w.a, from.ID, domain.Bulk{Action: domain.BulkMove, TargetListID: to.ID, WordIDs: []string{three, two, one, w.wordID(theirs.ID, "five")}})
	if err != nil || moved.Done != 2 || !slices.Equal(moved.Failed, []domain.BulkFailure{{WordID: two, Fault: domain.AlreadyInTarget}, {WordID: w.wordID(theirs.ID, "five"), Fault: domain.NotInList}}) {
		t.Fatalf("the move did %+v, %v", moved, err)
	}
	if w.terms(w.a, from.ID) != "two four" || w.terms(w.a, to.ID) != "zero Two one three" || reviews(one) != "Học viên của Bình, Lan" {
		t.Errorf("after the move: %s / %s, reviews of %s", w.terms(w.a, from.ID), w.terms(w.a, to.ID), reviews(one))
	}

	reset, err := run(w.a, from.ID, domain.Bulk{Action: domain.BulkResetProgress, WordIDs: []string{four, one}})
	if err != nil || reset.Done != 1 || len(reset.Failed) != 1 || reviews(four) != "Học viên của Bình" || reviews(one) != "Học viên của Bình, Lan" {
		t.Errorf("the reset did %+v, %v and left %q and %q", reset, err, reviews(four), reviews(one))
	}

	for name, c := range map[string]struct {
		who, list, target string
		want              error
	}{
		"into another teacher's list": {w.a, from.ID, theirs.ID, domain.ErrListNotFound},
		"out of it":                   {w.a, theirs.ID, from.ID, domain.ErrListNotFound},
		"into a missing list":         {w.a, from.ID, uuid.NewString(), domain.ErrListNotFound},
	} {
		if _, err := run(c.who, c.list, domain.Bulk{Action: domain.BulkMove, TargetListID: c.target, WordIDs: []string{two}}); !errors.Is(err, c.want) {
			t.Errorf("a move %s: %v", name, err)
		}
	}
	var invalid *domain.ValidationError
	if _, err := w.app.Commands.BulkWords.Handle(ctx, command.BulkWords{By: admin(w.b), ListID: from.ID,
		Bulk: domain.Bulk{Action: domain.BulkMove, TargetListID: theirs.ID, WordIDs: []string{two}}}); !errors.As(err, &invalid) {
		t.Errorf("scope.all moving between owners: %v", err)
	}

	removed, err := run(w.a, from.ID, domain.Bulk{Action: domain.BulkDelete, WordIDs: []string{two, four, uuid.NewString()}})
	if err != nil || removed.Done != 2 || len(removed.Failed) != 1 || w.terms(w.a, from.ID) != "" || reviews(four) != "" {
		t.Errorf("the deletion did %+v, %v", removed, err)
	}
	var actions []string
	for _, row := range w.audits(w.a)[8:] {
		action, _, _ := strings.Cut(row, " ")
		actions = append(actions, action)
	}
	if got := strings.Join(actions, " "); got != "word.moved word.moved word.progress_reset word.deleted word.deleted" {
		t.Errorf("the log holds %s", got)
	}
}

func TestAnImportAnswersItsPreviewAndThenDoesIt(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	list := w.list(w.a, "Sân bay", "customs")
	sheet := []domain.SheetRow{
		{Line: 2, Cells: []string{"Customs", "danh từ"}}, {Line: 3, Cells: []string{"=CMD()", "noun", "nghĩa", "ví dụ"}},
		{Line: 4, Cells: []string{"", "noun"}}, {Line: 5, Cells: []string{"delay", "động từ"}}, {Line: 6, Cells: []string{"DELAY"}},
	}
	run := func(cmd command.ImportWords) domain.Imported {
		t.Helper()
		done, err := w.app.Commands.ImportWords.Handle(ctx, cmd)
		if err != nil {
			t.Fatal(err)
		}
		return done
	}
	before := len(w.audits(w.a))
	for _, preview := range []bool{true, false} {
		done := run(command.ImportWords{By: by(w.a), ListID: list.ID, Sheet: sheet, Preview: preview})
		if len(done.Words) != 2 || done.Skipped != 2 || done.Rejected != 1 || done.ListID != list.ID {
			t.Fatalf("preview=%v answers %+v", preview, done)
		}
		if want := map[bool]string{true: "customs", false: "customs =CMD() delay"}[preview]; w.terms(w.a, list.ID) != want {
			t.Errorf("after preview=%v the list holds %s", preview, w.terms(w.a, list.ID))
		}
	}
	again := run(command.ImportWords{By: by(w.a), ListID: list.ID, Sheet: sheet})
	if len(again.Words) != 0 || again.Skipped != 4 {
		t.Errorf("the same file again answers %+v", again)
	}
	fields := domain.ListFields{Name: text("Danh sách mới"), Level: text("b1")}
	if done := run(command.ImportWords{By: by(w.a), New: fields, Sheet: sheet, Preview: true}); done.ListID != "" || len(done.Words) != 3 {
		t.Errorf("the preview of a new list answers %+v", done)
	}
	if done := run(command.ImportWords{By: by(w.a), New: fields, Sheet: sheet[2:3]}); done.ListID != "" || done.Rejected != 1 {
		t.Errorf("a file with no word answers %+v", done)
	}
	made := run(command.ImportWords{By: by(w.a), New: fields, Sheet: sheet})
	if w.terms(w.a, made.ListID) != "Customs =CMD() delay" {
		t.Errorf("the new list holds %s", w.terms(w.a, made.ListID))
	}
	want := []string{
		`word_list.imported {"name": "Sân bay", "added": 2, "skipped": 2, "rejected": 1}`,
		`word_list.imported {"name": "Danh sách mới", "added": 3, "skipped": 1, "rejected": 1}`,
	}
	if got := w.audits(w.a)[before:]; !slices.Equal(got, want) {
		t.Errorf("the log holds %q", got)
	}

	if _, err := w.app.Commands.ImportWords.Handle(ctx, command.ImportWords{By: by(w.b), ListID: list.ID, Sheet: sheet, Preview: true}); !errors.Is(err, domain.ErrListNotFound) {
		t.Errorf("another teacher's preview: %v", err)
	}
	w.exec(`INSERT INTO app.words (list_id, ordinal, term) SELECT $1, 100 + n, 'w' || n FROM generate_series(1, 1996) n`, list.ID)
	for _, preview := range []bool{true, false} {
		rows := []domain.SheetRow{{Line: 1, Cells: []string{"x"}}, {Line: 2, Cells: []string{"y"}}}
		if _, err := w.app.Commands.ImportWords.Handle(ctx, command.ImportWords{By: by(w.a), ListID: list.ID, Sheet: rows, Preview: preview}); !errors.Is(err, domain.ErrListFull) {
			t.Errorf("past 2,000 words, preview=%v: %v", preview, err)
		}
	}
}

func TestTwoTermsAreOneWordToTheServerAndTheDatabaseAlike(t *testing.T) {
	w := newWorld(t)
	var letters []string
	for r := rune('A'); r < 0x2000; r++ {
		if domain.TermKey(string(r)) != string(r) {
			letters = append(letters, string(r))
		}
	}
	rows, err := w.tx.Query(context.Background(), `SELECT l, lower(l) FROM unnest($1::text[]) l`, letters)
	if err != nil {
		t.Fatal(err)
	}
	var letter, lowered string
	var differ []string
	if _, err := pgx.ForEachRow(rows, []any{&letter, &lowered}, func() error {
		if lowered != domain.TermKey(letter) {
			differ = append(differ, letter)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(differ) > 0 {
		t.Errorf("the database lowers %d letters otherwise: %v", len(differ), differ)
	}
}
