package domain

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
)

// LateInput hands over the answers a tab still held when its paper's time ran
// out: typed while the connection was gone, and never saved.
type LateInput struct {
	AttemptID string
	StudentID string
	SessionID string
	Answers   []LateSubmission
}

// LateSubmission is one such answer. TypedAt is when the student's device says
// it was last changed, which nothing can check, and nil when it says nothing.
type LateSubmission struct {
	Answer
	TypedAt *time.Time
}

// LateResult is what became of a LateInput. Late names its questions whose late
// answer is kept and does not count, those kept by an earlier request included,
// TypedAfter the ones whose answer was not kept because its device says it was
// typed after the deadline, and Dropped those whose answer does not fit the paper.
type LateResult struct {
	ReceivedAt time.Time
	Late       []string
	TypedAfter []string
	Dropped    []string
}

// LateAnswer is an answer that arrived after its paper's time ran out. It is
// kept apart from the answers that count and is worth nothing until a teacher
// accepts it. ReceivedAt, LastHeardAt and KeyReleased are the server's own;
// TypedAt is the device's word.
type LateAnswer struct {
	Payload []byte
	TypedAt *time.Time
	// ReceivedAt is when it reached the server.
	ReceivedAt time.Time
	// LastHeardAt is the last time before the deadline that the server heard
	// from the paper.
	LastHeardAt time.Time
	// KeyReleased is set when the student could already read the paper's correct
	// answers or explanations when it arrived.
	KeyReleased bool
	AcceptedAt  *time.Time
	// AcceptedBy is the name of who accepted it, nil until then and once that
	// account was anonymised.
	AcceptedBy *string
	// Replaced is the answer that counted before this one was accepted, nil when
	// there was none.
	Replaced []byte
}

// LateAnswerMissingError names the questions of an acceptance that have no late
// answer on the attempt; nothing was accepted.
type LateAnswerMissingError struct{ QuestionIDs []string }

func (e *LateAnswerMissingError) Error() string {
	return "review: no late answer for: " + strings.Join(e.QuestionIDs, ", ")
}

// LateManager decides which of the answers that arrive late are worth keeping.
type LateManager struct{}

// Late is the one LateManager.
var Late LateManager

// Keep returns the answers of a paper that ran from startedAt to deadlineAt that
// are kept as late, where counted holds the ones that count. It leaves out an
// answer that is the counted one and one that says nothing, and names in after
// the questions of those its own device says were typed after the deadline, which
// are not kept either. A TypedAt before the paper began is no time at all, and is
// cleared.
func (LateManager) Keep(answers []LateSubmission, counted map[string][]byte, startedAt, deadlineAt time.Time) (kept []LateSubmission, after []string) {
	for _, a := range answers {
		given := readAnswer(a.Payload)
		stored, answered := counted[a.QuestionID]
		if given.blank() || answered && given.same(readAnswer(stored)) {
			continue
		}
		if a.TypedAt != nil && a.TypedAt.After(deadlineAt) {
			after = append(after, a.QuestionID)
			continue
		}
		if a.TypedAt != nil && a.TypedAt.Before(startedAt) {
			a.TypedAt = nil
		}
		kept = append(kept, a)
	}
	return kept, after
}

// answerBody is what an answer of any type says, with nothing in it that two
// spellings of one answer could differ by: the picks in order and once each, and
// no blank or item that was left empty.
type answerBody struct {
	kind   string
	value  any
	picks  []string
	values map[string]string
	pairs  map[string]string
}

func readAnswer(payload []byte) answerBody {
	var raw struct {
		Type      string            `json:"type"`
		Value     any               `json:"value"`
		OptionIDs []string          `json:"optionIds"`
		Values    map[string]string `json:"values"`
		Pairs     map[string]string `json:"pairs"`
	}
	if err := json.Unmarshal(payload, &raw); err != nil {
		return answerBody{}
	}
	out := answerBody{kind: raw.Type, value: raw.Value, values: raw.Values, pairs: raw.Pairs}
	out.picks = slices.Compact(slices.Sorted(slices.Values(raw.OptionIDs)))
	if text, ok := raw.Value.(string); ok && isBlank(text) {
		out.value = nil
	}
	maps.DeleteFunc(out.values, func(_, value string) bool { return isBlank(value) })
	maps.DeleteFunc(out.pairs, func(_, option string) bool { return option == "" })
	return out
}

func (a answerBody) blank() bool {
	return a.value == nil && len(a.picks) == 0 && len(a.values) == 0 && len(a.pairs) == 0
}

func (a answerBody) same(b answerBody) bool {
	return a.kind == b.kind && a.value == b.value && slices.Equal(a.picks, b.picks) &&
		maps.Equal(a.values, b.values) && maps.Equal(a.pairs, b.pairs)
}

// isBlank is JavaScript's trim() leaving nothing, as answered.SaysSomething
// reads it.
func isBlank(s string) bool {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' }) == ""
}
