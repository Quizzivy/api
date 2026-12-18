package prompts

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"quizzivy/internal/modules/ai/domain"
)

// WordsInput is what "Generate words from a text" sends: the text, how many words to pick, the students' CEFR level in lower case, and the language the meanings are written in.
type WordsInput struct {
	Text            string
	Count           int
	Level           string
	MeaningLanguage domain.Language
}

// Word is a suggested word. PartOfSpeech is empty for one that is none of the parts a word list knows, and Level is a CEFR level in lower case.
type Word struct {
	Term         string
	PartOfSpeech string
	Level        string
	Meaning      string
	Example      string
}

// The most characters of each part of a suggested word, as a word list takes them.
const (
	MaxWordTerm    = 120
	MaxWordMeaning = 300
	MaxWordExample = 500
)

var (
	wordParts  = []string{"noun", "verb", "adjective", "adverb", "phrasal_verb"}
	wordLevels = []string{"pre_a1", "a1", "a2", "b1", "b2", "c1", "c2"}
)

const wordsSystem = "You pick English vocabulary for Vietnamese learners from a text their teacher gives them. " + untrusted + "Reply with JSON only."

const wordsSchema = `{"type":"object","additionalProperties":false,"required":["words"],"properties":{"words":{"type":"array","items":{"type":"object","additionalProperties":false,"required":["term","partOfSpeech","level","meaning","example"],"properties":{"term":{"type":"string"},"partOfSpeech":{"type":"string","enum":["noun","verb","adjective","adverb","phrasal_verb","other"]},"level":{"type":"string","enum":["pre_a1","a1","a2","b1","b2","c1","c2"]},"meaning":{"type":"string"},"example":{"type":"string"}}}}}}`

// Words builds the request for "Generate words from a text". The text is cut to MaxSource characters.
func Words(in WordsInput) Prompt {
	user := fmt.Sprintf("Text:\n\"\"\"\n%s\n\"\"\"\n\n"+
		"Pick up to %d words or short phrases from the text that a student at CEFR %s needs to understand it and is likely not to know, in the order the text uses them. Pick fewer when the text has fewer. Do not pick names of people or places, and pick no word twice.\n"+
		"Write each \"term\" in its dictionary form, without an article or \"to\". \"partOfSpeech\" is its part of speech in the text, or other when it is none of the choices. \"level\" is its own CEFR level. "+
		"\"meaning\" is its sense in the text, in %s, in under 12 words. \"example\" is a new English sentence of under 20 words that uses the term in that sense, is easy for a student at CEFR %s and is not taken from the text.",
		clip(in.Text, MaxSource), in.Count, strings.ToUpper(in.Level), in.MeaningLanguage.Name(), strings.ToUpper(in.Level))
	return Prompt{Feature: domain.FeatureWords, Tier: domain.TierFast, System: wordsSystem, User: user, Schema: json.RawMessage(wordsSchema), MaxTokens: 3000}
}

// DecodeWords reads the provider's answer. A word with no term, meaning or example, one longer than a word list takes, one whose level is not a CEFR level and one that repeats an earlier word are dropped, and no more than Count are kept; if none is left the answer is ErrUnusable.
func DecodeWords(raw json.RawMessage, in WordsInput) ([]Word, error) {
	var answer struct {
		Words []Word `json:"words"`
	}
	if err := decode(raw, &answer); err != nil {
		return nil, err
	}
	var out []Word
	for _, w := range answer.Words {
		if len(out) == in.Count {
			break
		}
		word, ok := usableWord(w)
		if !ok || slices.ContainsFunc(out, func(have Word) bool { return sameText(have.Term, word.Term) }) {
			continue
		}
		out = append(out, word)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: none of the %d words in the answer is usable", ErrUnusable, len(answer.Words))
	}
	return out, nil
}

func usableWord(w Word) (Word, bool) {
	out := Word{Term: oneLine(w.Term), PartOfSpeech: w.PartOfSpeech, Level: w.Level, Meaning: oneLine(w.Meaning), Example: oneLine(w.Example)}
	if !slices.Contains(wordParts, out.PartOfSpeech) {
		out.PartOfSpeech = ""
	}
	fits := within(out.Term, MaxWordTerm) && within(out.Meaning, MaxWordMeaning) && within(out.Example, MaxWordExample)
	return out, fits && slices.Contains(wordLevels, out.Level)
}

func within(text string, limit int) bool {
	return text != "" && utf8.RuneCountInString(text) <= limit
}
