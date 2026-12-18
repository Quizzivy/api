package domain

import (
	"fmt"
	"unicode/utf8"

	"quizzivy/internal/shared/validation"
)

// Word is one word of a list. A field the word lacks is empty.
type Word struct {
	ID string
	WordText
	AudioAssetID string
}

// WordRow is a word with how it is going. Tally is nil when no class of the
// caller's has the list, and for a caller who may not read students' figures.
type WordRow struct {
	Word
	Tally *WordTally
}

// WordFields is what a write gives for a word: a nil field is unchanged, and an
// empty one other than Term is removed.
type WordFields struct {
	Term         *string
	PartOfSpeech *string
	Meaning      *string
	Example      *string
	AudioAssetID *string
}

// Clean returns the fields as they are stored, or a ValidationError naming each
// one outside its bounds.
func (f WordFields) Clean() (WordFields, error) {
	invalid := &ValidationError{}
	out := WordFields{PartOfSpeech: f.PartOfSpeech, AudioAssetID: f.AudioAssetID}
	bounded := func(field string, text *string, limit int) *string {
		if text == nil {
			return nil
		}
		clean := CleanText(*text)
		if utf8.RuneCountInString(clean) > limit {
			invalid.AddIn(field, fmt.Sprintf("Không được dài quá %d ký tự.", limit), fmt.Sprintf("Cannot be longer than %d characters.", limit))
		}
		return &clean
	}
	out.Term = bounded("term", f.Term, MaxTermChars)
	if out.Term != nil && !validation.HasGlyph(*out.Term) {
		invalid.AddIn("term", "Từ không được để trống.", "The word cannot be empty.")
	}
	out.Meaning = bounded("meaning", f.Meaning, MaxMeaningChars)
	out.Example = bounded("example", f.Example, MaxExampleChars)
	if f.PartOfSpeech != nil && !PartOfSpeech(*f.PartOfSpeech).known() {
		invalid.AddIn("partOfSpeech", "Từ loại không hợp lệ.", "The part of speech is not one of the known ones.")
	}
	if err := invalid.OrNil(); err != nil {
		return WordFields{}, err
	}
	return out, nil
}

func (p PartOfSpeech) known() bool {
	switch p {
	case "", Noun, Verb, Adjective, Adverb, PhrasalVerb:
		return true
	}
	return false
}

// MaxBulkWords is how many words one bulk action names.
const MaxBulkWords = 200

// BulkAction is what a bulk action does to each word.
type BulkAction string

const (
	BulkMove          BulkAction = "move"
	BulkResetProgress BulkAction = "reset_progress"
	BulkDelete        BulkAction = "delete"
)

// BulkFault is why a bulk action left a word as it was.
type BulkFault string

const (
	NotInList       BulkFault = "not_in_list"
	AlreadyInTarget BulkFault = "already_in_target"
	TargetFull      BulkFault = "target_full"
)

// Bulk is one action over some of a list's words. TargetListID is set for a
// move alone.
type Bulk struct {
	Action       BulkAction
	WordIDs      []string
	TargetListID string
}

// Check refuses a bulk action whose target does not fit it, or that names too
// many words or none.
func (b Bulk) Check(listID string) error {
	invalid := &ValidationError{}
	if len(b.WordIDs) == 0 || len(b.WordIDs) > MaxBulkWords {
		invalid.AddIn("wordIds", fmt.Sprintf("Cần chọn từ 1 đến %d từ.", MaxBulkWords), fmt.Sprintf("Choose between 1 and %d words.", MaxBulkWords))
	}
	switch moving := b.Action == BulkMove; {
	case moving && b.TargetListID == "":
		invalid.AddIn("targetListId", "Cần chọn danh sách để chuyển đến.", "Choose the list to move the words to.")
	case moving && b.TargetListID == listID:
		invalid.AddIn("targetListId", "Các từ này đã ở trong danh sách đó.", "The words are in that list already.")
	case !moving && b.TargetListID != "":
		invalid.AddIn("targetListId", "Chỉ dùng khi chuyển từ.", "Only a move takes a target list.")
	}
	if err := invalid.OrNil(); err != nil {
		return err
	}
	return nil
}

// BulkFailure is a word a bulk action left as it was.
type BulkFailure struct {
	WordID string
	Fault  BulkFault
}

// BulkResult is what a bulk action did, the failures in the order the words
// were named.
type BulkResult struct {
	Done   int
	Failed []BulkFailure
}

// Moved is a word that a move names, as its list has it.
type Moved struct {
	ID   string
	Term string
}

// PlanMove judges a move of wordIDs, in that order, out of a list that holds
// held into one that has the terms has, by TermKey. It answers the words to
// move and those left where they are.
func PlanMove(wordIDs []string, held []Moved, has map[string]bool) (moving []string, failed []BulkFailure) {
	terms := make(map[string]string, len(held))
	for _, word := range held {
		terms[word.ID] = word.Term
	}
	for _, id := range wordIDs {
		term, ok := terms[id]
		switch {
		case !ok:
			failed = append(failed, BulkFailure{id, NotInList})
		case has[TermKey(term)]:
			failed = append(failed, BulkFailure{id, AlreadyInTarget})
		case len(has)+len(moving) >= MaxListWords:
			failed = append(failed, BulkFailure{id, TargetFull})
		default:
			moving = append(moving, id)
		}
	}
	return moving, failed
}
