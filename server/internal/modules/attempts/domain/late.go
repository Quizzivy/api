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

// LateResult is what became of a LateInput. Late names its questions whose
// answer is kept for the teacher and does not count, those an earlier request
// brought included, and NotKept those whose answer neither counts nor is kept:
// typed after the deadline by its own device's word, second to another late
// answer, or not one that fits the paper. Dropped is the last of these alone.
type LateResult struct {
	ReceivedAt time.Time
	Late       []string
	NotKept    []string
	Dropped    []string
}

// LateAnswer is an answer that arrived after its paper's time ran out. It is
// kept apart from the answers that count and is worth nothing until a teacher
// accepts it. ReceivedAt, LastHeardAt and ResultReleased are the server's own;
// TypedAt is the device's word.
type LateAnswer struct {
	Payload []byte
	TypedAt *time.Time
	// ReceivedAt is when it reached the server.
	ReceivedAt time.Time
	// LastHeardAt is the last time before the deadline that the server heard
	// from the paper.
	LastHeardAt time.Time
	// ResultReleased is set when the student could already read something of the
	// paper's result when it arrived: the score of each question, its key, its
	// explanations or a transcript.
	ResultReleased bool
	AcceptedAt     *time.Time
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

// LateRefusedError refuses late answers for a paper that was handed in before its
// time ran out, or that ended in another session. QuestionIDs names those whose
// answer is not the one that counts.
type LateRefusedError struct{ QuestionIDs []string }

func (e *LateRefusedError) Error() string {
	return "attempts: late answers: " + ErrAttemptClosed.Error()
}

func (e *LateRefusedError) Unwrap() error { return ErrAttemptClosed }

// LateManager decides which of the answers that arrive late are worth keeping.
type LateManager struct{}

// Late is the one LateManager.
var Late LateManager

// Uncounted returns the answers that would have changed the paper, where counted
// holds the ones that count: it leaves out one that is the counted one and one
// that says nothing.
func (LateManager) Uncounted(answers []LateSubmission, counted map[string][]byte) []LateSubmission {
	var out []LateSubmission
	for _, a := range answers {
		given := readAnswer(a.Payload)
		stored, answered := counted[a.QuestionID]
		if given.blank() || answered && given.same(readAnswer(stored)) {
			continue
		}
		out = append(out, a)
	}
	return out
}

// Keep returns the uncounted answers of a paper that ran from startedAt to
// deadlineAt that are kept as late: all but those their own device says were
// typed after the deadline. A TypedAt before the paper began is no time at all,
// and is cleared.
func (LateManager) Keep(uncounted []LateSubmission, startedAt, deadlineAt time.Time) []LateSubmission {
	var out []LateSubmission
	for _, a := range uncounted {
		if a.TypedAt != nil && a.TypedAt.After(deadlineAt) {
			continue
		}
		if a.TypedAt != nil && a.TypedAt.Before(startedAt) {
			a.TypedAt = nil
		}
		out = append(out, a)
	}
	return out
}

// Settle tells the uncounted answers a teacher can read, being the ones held on
// the paper as late, from those nobody can.
func (LateManager) Settle(uncounted []LateSubmission, held map[string]LateAnswer) (late, notKept []string) {
	for _, a := range uncounted {
		if kept, ok := held[a.QuestionID]; ok && readAnswer(kept.Payload).same(readAnswer(a.Payload)) {
			late = append(late, a.QuestionID)
		} else {
			notKept = append(notKept, a.QuestionID)
		}
	}
	slices.Sort(late)
	slices.Sort(notKept)
	return late, notKept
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
