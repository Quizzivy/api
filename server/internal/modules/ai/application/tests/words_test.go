package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"quizzivy/internal/modules/ai/application/ports"
	"quizzivy/internal/modules/ai/application/query"
	"quizzivy/internal/modules/ai/domain"
	"quizzivy/internal/modules/ai/domain/prompts"
	"quizzivy/internal/shared/validation"
)

func cityWords() query.Words {
	return query.Words{Actor: teacher, Text: sourceText, Count: 8, Level: "b1", MeaningLanguage: domain.Vietnamese}
}

func suggested(words ...map[string]string) string {
	raw, err := json.Marshal(map[string]any{"words": words})
	if err != nil {
		panic(err)
	}
	return string(raw)
}

func wordLike(changes map[string]string) map[string]string {
	word := map[string]string{"term": "planner", "partOfSpeech": "noun", "level": "b2", "meaning": "người quy hoạch", "example": "The planner drew a new park."}
	for key, value := range changes {
		word[key] = value
	}
	return word
}

func TestWordsAreAskedFromTheTextAndItsSettingsAndNothingStoredIsRead(t *testing.T) {
	o := newOps(t, true)
	o.reads.err = domain.ErrNotFound
	o.completer.object = func(ports.Request) string {
		return suggested(wordLike(nil), wordLike(map[string]string{"term": " take\n part in ", "partOfSpeech": "other", "level": "b1"}))
	}

	got, err := o.app.Queries.Words.Handle(context.Background(), cityWords())
	if err != nil {
		t.Fatal(err)
	}
	want := []prompts.Word{
		{Term: "planner", PartOfSpeech: "noun", Level: "b2", Meaning: "người quy hoạch", Example: "The planner drew a new park."},
		{Term: "take part in", Level: "b1", Meaning: "người quy hoạch", Example: "The planner drew a new park."},
	}
	if fmt.Sprint(got.Items) != fmt.Sprint(want) || got.Usage.Left != left {
		t.Errorf("suggested %+v with usage %+v, want %+v and what is left", got.Items, got.Usage, want)
	}
	if len(o.reads.calls) != 0 || o.reads.asked != 0 {
		t.Errorf("read %q and asked for preferences %d times, want nothing stored read for a text the caller sends whole", o.reads.called(), o.reads.asked)
	}
	sent := o.completer.text()
	for _, part := range []string{"Cities around the world", "up to 8 words", "CEFR B1", "in Vietnamese"} {
		if !strings.Contains(sent, part) {
			t.Errorf("the request to the assistant lacks %q:\n%s", part, sent)
		}
	}
}

func TestAWordTheListCouldNotTakeIsDroppedAndSoIsARepeat(t *testing.T) {
	o := newOps(t, true)
	o.completer.object = func(ports.Request) string {
		return suggested(
			wordLike(map[string]string{"term": " "}),
			wordLike(map[string]string{"term": strings.Repeat("a", prompts.MaxWordTerm+1)}),
			wordLike(map[string]string{"term": "no meaning", "meaning": ""}),
			wordLike(map[string]string{"term": "long meaning", "meaning": strings.Repeat("ă", prompts.MaxWordMeaning+1)}),
			wordLike(map[string]string{"term": "no example", "example": ""}),
			wordLike(map[string]string{"term": "long example", "example": strings.Repeat("a", prompts.MaxWordExample+1)}),
			wordLike(map[string]string{"term": "no such level", "level": "d1"}),
			wordLike(map[string]string{"meaning": strings.Repeat("ă", prompts.MaxWordMeaning)}),
			wordLike(map[string]string{"term": "Planner"}),
		)
	}

	got, err := o.app.Queries.Words.Handle(context.Background(), cityWords())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].Term != "planner" {
		t.Errorf("suggested %+v, want only the one word that fits, once", got.Items)
	}
}

func TestNoMoreWordsAreSuggestedThanWereAskedFor(t *testing.T) {
	o := newOps(t, true)
	o.completer.object = func(ports.Request) string {
		words := make([]map[string]string, 12)
		for i := range words {
			words[i] = wordLike(map[string]string{"term": fmt.Sprintf("word %d", i)})
		}
		return suggested(words...)
	}

	got, err := o.app.Queries.Words.Handle(context.Background(), cityWords())
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 8 || got.Items[7].Term != "word 7" {
		t.Errorf("suggested %d words, want the first 8 in their order", len(got.Items))
	}
}

func TestAnAnswerWithNoUsableWordIsUnusable(t *testing.T) {
	o := newOps(t, true)
	o.completer.object = func(ports.Request) string { return suggested(wordLike(map[string]string{"term": ""})) }

	if _, err := o.app.Queries.Words.Handle(context.Background(), cityWords()); !errors.Is(err, domain.ErrUnusable) {
		t.Fatalf("err = %v, want ErrUnusable", err)
	}
}

func TestATextOfMostlySpaceIsRefusedAndCostsNothing(t *testing.T) {
	o := newOps(t, true)
	q := cityWords()
	q.Text = "Too short." + strings.Repeat(" ", 100)

	_, err := o.app.Queries.Words.Handle(context.Background(), q)
	var refused *validation.Error
	if !errors.As(err, &refused) {
		t.Fatalf("err = %v, want the text refused", err)
	}
	if len(o.repo.reserved) != 0 || len(o.completer.requests) != 0 {
		t.Errorf("reserved %d, called %d; a refused text costs nothing", len(o.repo.reserved), len(o.completer.requests))
	}
}
