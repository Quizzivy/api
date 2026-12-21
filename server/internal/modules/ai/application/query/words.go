package query

import (
	"context"
	"strings"
	"unicode/utf8"

	"quizzivy/internal/modules/ai/application/internal/support"
	"quizzivy/internal/modules/ai/domain"
	"quizzivy/internal/modules/ai/domain/prompts"
	"quizzivy/internal/shared/actor"
	"quizzivy/internal/shared/validation"
)

// Words picks from a text the words a student at Level needs to understand it, with meanings in MeaningLanguage. It reads nothing stored and writes nothing; the teacher adds the words they keep to a list through the list's own write.
type Words struct {
	Actor           actor.Actor
	Text            string
	Count           int
	Level           string
	MeaningLanguage domain.Language
}

// PickedWords is the suggested words and what the call cost.
type PickedWords struct {
	Items []prompts.Word
	Usage domain.Usage
}

type WordsHandler struct{ *support.Service }

func (h WordsHandler) Handle(ctx context.Context, q Words) (PickedWords, error) {
	if h.Completer == nil {
		return PickedWords{}, domain.ErrOff
	}
	text := strings.TrimSpace(q.Text)
	if utf8.RuneCountInString(text) < MinSource {
		return PickedWords{}, validation.Refuse("text", "Hãy thêm một đoạn văn dài ít nhất vài câu.", "Add a text of at least a few sentences.")
	}
	in := prompts.WordsInput{Text: text, Count: q.Count, Level: q.Level, MeaningLanguage: q.MeaningLanguage}
	got, err := asker(h).ask(ctx, q.Actor, prompts.Words(in))
	if err != nil {
		return PickedWords{}, err
	}
	items, err := prompts.DecodeWords(got.Object, in)
	if err != nil {
		return PickedWords{}, asker(h).unusable(ctx, domain.FeatureWords, got.RequestID, err)
	}
	return PickedWords{Items: items, Usage: got.Usage}, nil
}
