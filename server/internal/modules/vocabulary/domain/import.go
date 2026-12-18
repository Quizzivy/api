package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"quizzivy/internal/shared/validation"
)

// The bounds of a list and of a word, which app.words checks too.
const (
	MaxListWords    = 2000
	MaxTermChars    = 120
	MaxMeaningChars = 300
	MaxExampleChars = 500
)

// maxReportedRows is how many rows an import's answer holds.
const maxReportedRows = 100

// PartOfSpeech is a word's part of speech, as app.words stores it. The empty
// one is none.
type PartOfSpeech string

const (
	Noun        PartOfSpeech = "noun"
	Verb        PartOfSpeech = "verb"
	Adjective   PartOfSpeech = "adjective"
	Adverb      PartOfSpeech = "adverb"
	PhrasalVerb PartOfSpeech = "phrasal_verb"
)

// partsOfSpeech are the names a sheet may use, in Vietnamese and in English.
// The Vietnamese abbreviations are left out: "đt" is a verb in one textbook and
// a pronoun in the next.
var partsOfSpeech = map[string]PartOfSpeech{
	"noun": Noun, "n": Noun, "danh từ": Noun,
	"verb": Verb, "v": Verb, "động từ": Verb,
	"adjective": Adjective, "adj": Adjective, "tính từ": Adjective,
	"adverb": Adverb, "adv": Adverb, "trạng từ": Adverb, "phó từ": Adverb,
	"phrasal verb": PhrasalVerb, "phrasal_verb": PhrasalVerb, "phr v": PhrasalVerb, "cụm động từ": PhrasalVerb,
}

// ParsePartOfSpeech reads a part of speech by its name in either language. An
// empty text is none, and ok is false for a text that names no part of speech.
func ParsePartOfSpeech(text string) (part PartOfSpeech, ok bool) {
	key := strings.ToLower(strings.TrimRight(strings.ReplaceAll(CleanText(text), ". ", " "), "."))
	if key == "" {
		return "", true
	}
	part, ok = partsOfSpeech[key]
	return part, ok
}

// WordText is what a teacher writes for a word.
type WordText struct {
	Term         string
	PartOfSpeech PartOfSpeech
	Meaning      string
	Example      string
}

// TermKey is what makes two terms the same word of a list: their text whatever
// its letter case, as the unique index on app.words has it.
func TermKey(term string) string { return strings.ToLower(term) }

// CleanText puts a text a teacher typed, pasted or exported on one line:
// composed characters, single spaces, and nothing invisible.
func CleanText(text string) string {
	visible := strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r), r == utf8.RuneError:
			return -1
		}
		return r
	}, norm.NFC.String(text))
	return strings.Join(strings.Fields(visible), " ")
}

// ImportOutcome is what an import did with a row.
type ImportOutcome string

const (
	ImportAdded ImportOutcome = "added"
	// ImportSkipped is a word the list, or an earlier row, has already.
	ImportSkipped  ImportOutcome = "skipped"
	ImportRejected ImportOutcome = "rejected"
)

// ImportReason is why a row was rejected.
type ImportReason string

const (
	TermEmpty           ImportReason = "TERM_EMPTY"
	TermTooLong         ImportReason = "TERM_TOO_LONG"
	PartOfSpeechUnknown ImportReason = "PART_OF_SPEECH_UNKNOWN"
	MeaningTooLong      ImportReason = "MEANING_TOO_LONG"
	ExampleTooLong      ImportReason = "EXAMPLE_TOO_LONG"
)

// SheetRow is one row of a file or of a pasted text. Cells are the term, its
// part of speech, its meaning and an example; a short row lacks the last ones,
// and a cell past the fourth is not read.
type SheetRow struct {
	Line  int
	Cells []string
}

// ImportRow is what became of one row. PartOfSpeech is the text of the cell
// when it names none.
type ImportRow struct {
	Line         int
	Term         string
	PartOfSpeech string
	Meaning      string
	Outcome      ImportOutcome
	Reason       ImportReason
}

// Import is what a sheet comes to: the words to add, in its order, and what
// became of its rows.
type Import struct {
	Words    []WordText
	Skipped  int
	Rejected int
	rows     []ImportRow
}

// PlanImport judges every row of a sheet against the terms a list has, by
// TermKey. It decides alone what an import does, so that a preview and the
// import it announces cannot differ.
func PlanImport(sheet []SheetRow, has map[string]bool) Import {
	plan := Import{rows: make([]ImportRow, 0, len(sheet))}
	seen := make(map[string]bool, len(sheet))
	for _, row := range sheet {
		word, judged := judgeRow(row)
		key := TermKey(word.Term)
		switch {
		case judged.Outcome == ImportRejected:
			plan.Rejected++
		case has[key] || seen[key]:
			judged.Outcome = ImportSkipped
			plan.Skipped++
		default:
			seen[key] = true
			plan.Words = append(plan.Words, word)
		}
		plan.rows = append(plan.rows, judged)
	}
	return plan
}

func judgeRow(row SheetRow) (WordText, ImportRow) {
	cell := func(i int) string {
		if i < len(row.Cells) {
			return CleanText(row.Cells[i])
		}
		return ""
	}
	part, known := ParsePartOfSpeech(cell(1))
	word := WordText{Term: cell(0), PartOfSpeech: part, Meaning: cell(2), Example: cell(3)}
	judged := ImportRow{
		Line: row.Line, Term: firstChars(word.Term, MaxTermChars), PartOfSpeech: string(part),
		Meaning: firstChars(word.Meaning, MaxMeaningChars), Outcome: ImportAdded,
	}
	if !known {
		judged.PartOfSpeech = firstChars(cell(1), MaxTermChars)
	}
	switch {
	case !validation.HasGlyph(word.Term):
		judged.Reason = TermEmpty
	case utf8.RuneCountInString(word.Term) > MaxTermChars:
		judged.Reason = TermTooLong
	case !known:
		judged.Reason = PartOfSpeechUnknown
	case utf8.RuneCountInString(word.Meaning) > MaxMeaningChars:
		judged.Reason = MeaningTooLong
	case utf8.RuneCountInString(word.Example) > MaxExampleChars:
		judged.Reason = ExampleTooLong
	}
	if judged.Reason != "" {
		judged.Outcome = ImportRejected
	}
	return word, judged
}

// Report is the rows an import's answer holds, in the sheet's order, and
// whether it leaves any out. A rejected row goes before any other, since it is
// what a teacher has to correct.
func (p Import) Report() (rows []ImportRow, truncated bool) {
	if len(p.rows) <= maxReportedRows {
		return p.rows, false
	}
	others := max(maxReportedRows-p.Rejected, 0)
	for _, row := range p.rows {
		if row.Outcome != ImportRejected {
			if others == 0 {
				continue
			}
			others--
		}
		if rows = append(rows, row); len(rows) == maxReportedRows {
			break
		}
	}
	return rows, true
}

func firstChars(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n])
}
