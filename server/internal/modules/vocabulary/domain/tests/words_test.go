package domain_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"quizzivy/internal/modules/vocabulary/domain"
)

func text(s string) *string { return &s }

func TestAWordAndAListAreCleanedBeforeTheyAreKept(t *testing.T) {
	word, err := domain.WordFields{Term: text("  get\u00a0 on\u200b "), Meaning: text("le\u0302n xe"), Example: text(" ")}.Clean()
	if err != nil || *word.Term != "get on" || *word.Meaning != "lên xe" || *word.Example != "" || word.PartOfSpeech != nil {
		t.Errorf("the word is %+v, %v", word, err)
	}
	list, err := domain.ListFields{Name: text(" Unit 5 "), Level: text(""), Description: text(" hai\r\ndòng ")}.Clean()
	if err != nil || *list.Name != "Unit 5" || *list.Level != "" || *list.Description != "hai\ndòng" {
		t.Errorf("the list is %+v, %v", list, err)
	}
	for name, c := range map[string]struct {
		err    func() error
		fields string
	}{
		"a word of nothing": {func() error {
			_, err := domain.WordFields{Term: text("\u200b"), PartOfSpeech: text("pronoun")}.Clean()
			return err
		}, "term partOfSpeech"},
		"a word too long everywhere": {func() error {
			_, err := domain.WordFields{Term: text(strings.Repeat("ê", 121)), Meaning: text(strings.Repeat("ê", 301)), Example: text(strings.Repeat("ê", 501))}.Clean()
			return err
		}, "term meaning example"},
		"a list without a name": {func() error {
			_, err := domain.ListFields{Name: text(" "), Level: text("d1"), Description: text(strings.Repeat("ê", 501))}.Clean()
			return err
		}, "name level description"},
		"a word at its bounds": {func() error {
			_, err := domain.WordFields{Term: text(strings.Repeat("ê", 120)), Meaning: text(strings.Repeat("ê", 300)), Example: text(strings.Repeat("ê", 500)), PartOfSpeech: text("phrasal_verb")}.Clean()
			return err
		}, ""},
	} {
		var fields []string
		var invalid *domain.ValidationError
		if errors.As(c.err(), &invalid) {
			for _, field := range invalid.Fields {
				fields = append(fields, field.Field)
			}
		}
		if got := strings.Join(fields, " "); got != c.fields {
			t.Errorf("%s names %q, want %q", name, got, c.fields)
		}
	}
}

func TestOnlyTheOwnerDeletesAndAUserOfAListChangesNothing(t *testing.T) {
	for access, want := range map[domain.Access][2]error{
		domain.AccessOwner: {nil, nil},
		domain.AccessEdit:  {nil, domain.ErrOwnerOnly},
		domain.AccessUse:   {domain.ErrReadOnly, domain.ErrOwnerOnly},
	} {
		if edit, remove := access.CanEdit(), access.CanDelete(); !errors.Is(edit, want[0]) || !errors.Is(remove, want[1]) {
			t.Errorf("%s: edit %v, delete %v, want %v", access, edit, remove, want)
		}
	}
}

func TestABulkActionTakesATargetOnlyToMove(t *testing.T) {
	ids := make([]string, 201)
	for name, c := range map[string]struct {
		bulk domain.Bulk
		ok   bool
	}{
		"a move to another list":   {domain.Bulk{Action: domain.BulkMove, WordIDs: ids[:200], TargetListID: "b"}, true},
		"a move to nowhere":        {domain.Bulk{Action: domain.BulkMove, WordIDs: ids[:1]}, false},
		"a move to the same list":  {domain.Bulk{Action: domain.BulkMove, WordIDs: ids[:1], TargetListID: "a"}, false},
		"a deletion with a target": {domain.Bulk{Action: domain.BulkDelete, WordIDs: ids[:1], TargetListID: "b"}, false},
		"a reset":                  {domain.Bulk{Action: domain.BulkResetProgress, WordIDs: ids[:1]}, true},
		"a deletion of no word":    {domain.Bulk{Action: domain.BulkDelete}, false},
		"a deletion of 201 words":  {domain.Bulk{Action: domain.BulkDelete, WordIDs: ids}, false},
	} {
		if err := c.bulk.Check("a"); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAMoveLeavesWhatTheTargetRefuses(t *testing.T) {
	held := []domain.Moved{{ID: "1", Term: "platform"}, {ID: "2", Term: "Customs"}, {ID: "3", Term: "delay"}}
	named := []string{"3", "9", "2", "1"}
	moving, failed := domain.PlanMove(named, held, map[string]bool{"customs": true})
	if !reflect.DeepEqual(moving, []string{"3", "1"}) || !reflect.DeepEqual(failed, []domain.BulkFailure{{WordID: "9", Fault: domain.NotInList}, {WordID: "2", Fault: domain.AlreadyInTarget}}) {
		t.Errorf("moving %v, failed %v", moving, failed)
	}
	full := map[string]bool{}
	for i := range domain.MaxListWords - 1 {
		full[fmt.Sprint("word", i)] = true
	}
	moving, failed = domain.PlanMove(named[:1:1], held, full)
	if len(moving) != 1 || len(failed) != 0 {
		t.Errorf("into the last place: moving %v, failed %v", moving, failed)
	}
	moving, failed = domain.PlanMove([]string{"3", "1"}, held, full)
	if !reflect.DeepEqual(moving, []string{"3"}) || !reflect.DeepEqual(failed, []domain.BulkFailure{{WordID: "1", Fault: domain.TargetFull}}) {
		t.Errorf("past the last place: moving %v, failed %v", moving, failed)
	}
}

func TestTheFiguresOfAList(t *testing.T) {
	words := []domain.TalliedWord{
		{ID: "1", Term: "visa", WordTally: domain.WordTally{Students: 4}},
		{ID: "2", Term: "gate", WordTally: domain.WordTally{Students: 4, Graded: 4, Known: 3, Forgotten: 1}},
		{ID: "3", Term: "customs", WordTally: domain.WordTally{Students: 4, Graded: 4, Known: 1, Struggling: 2, Forgotten: 2}},
		{ID: "4", Term: "aisle", WordTally: domain.WordTally{Students: 4, Graded: 1, Forgotten: 2}},
	}
	stats := domain.StatsOf(words, 4, 4)
	if stats.KnownPercent == nil || *stats.KnownPercent != 25 || stats.Words != 4 ||
		!reflect.DeepEqual(stats.Bands, map[domain.Band]int{domain.BandNotStarted: 1, domain.BandMastered: 1, domain.BandHard: 1, domain.BandLearning: 1}) {
		t.Errorf("the figures are %+v", stats)
	}
	if want := (domain.HardWord{ID: "3", Term: "customs", ForgottenBy: 2}); stats.Hardest == nil || *stats.Hardest != want {
		t.Errorf("the hardest word is %+v, want the first of the two", stats.Hardest)
	}
	if easy := domain.StatsOf(words[:1], 4, 0); easy.Hardest != nil {
		t.Errorf("with nothing forgotten the hardest word is %+v", easy.Hardest)
	}
	if none := domain.StatsOf(words, 0, 0); none.KnownPercent != nil {
		t.Errorf("with no student the average is %d, want none", *none.KnownPercent)
	}
	if empty := domain.StatsOf(nil, 4, 0); empty.KnownPercent != nil || len(empty.Bands) != 0 {
		t.Errorf("an empty list's figures are %+v", empty)
	}
}
