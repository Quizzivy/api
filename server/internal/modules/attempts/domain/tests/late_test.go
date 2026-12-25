package domain_test

import (
	"slices"
	"testing"
	"time"

	"quizzivy/internal/modules/attempts/domain"
)

// TestALateAnswerIsKeptOnlyWhenItWouldHaveChangedTheOneThatCounts fails when an
// answer that says what the counted one says is told as lost, when a blank one
// is kept, or when a different one is not.
func TestALateAnswerIsKeptOnlyWhenItWouldHaveChangedTheOneThatCounts(t *testing.T) {
	for name, c := range map[string]struct {
		counted, given string
		kept           bool
	}{
		"to a question left blank":           {"", `{"type":"choice","optionIds":["a"]}`, true},
		"blank, to a question left blank":    {"", `{"type":"choice","optionIds":[]}`, false},
		"a blank text":                       {"", "{\"type\":\"text\",\"value\":\" \\n\u00a0\ufeff\"}", false},
		"a gap filled and emptied":           {"", `{"type":"fill_blank","values":{"1":"","2":" "}}`, false},
		"no pair":                            {"", `{"type":"matching","pairs":{}}`, false},
		"blank, over an answer":              {`{"type":"text","value":"Tôi dậy sớm"}`, `{"type":"text","value":""}`, false},
		"the same choice in another order":   {`{"type":"choice","optionIds":["a","b"]}`, `{"type":"choice","optionIds":["b","a"]}`, false},
		"another choice":                     {`{"type":"choice","optionIds":["a"]}`, `{"type":"choice","optionIds":["b"]}`, true},
		"the same words":                     {`{"type":"text","value":"Tôi dậy sớm"}`, `{"value":"Tôi dậy sớm","type":"text"}`, false},
		"more words":                         {`{"type":"text","value":"Tôi dậy sớm"}`, `{"type":"text","value":"Tôi dậy sớm và chạy bộ"}`, true},
		"the same gaps, one of them unnamed": {`{"type":"fill_blank","values":{"1":"since"}}`, `{"type":"fill_blank","values":{"1":"since","2":""}}`, false},
		"one more gap":                       {`{"type":"fill_blank","values":{"1":"since"}}`, `{"type":"fill_blank","values":{"1":"since","2":"for"}}`, true},
		"false, which is an answer":          {"", `{"type":"true_false","value":false}`, true},
		"false over true":                    {`{"type":"true_false","value":true}`, `{"type":"true_false","value":false}`, true},
		"the same pairs":                     {`{"type":"matching","pairs":{"1":"a"}}`, `{"type":"matching","pairs":{"1":"a"}}`, false},
		"another pair":                       {`{"type":"matching","pairs":{"1":"a"}}`, `{"type":"matching","pairs":{"1":"b"}}`, true},
		"over an answer the policy removed":  {`{"removed": true}`, `{"type":"true_false","value":true}`, true},
		"a payload that is not one":          {"", `[]`, false},
	} {
		t.Run(name, func(t *testing.T) {
			counted := map[string][]byte{}
			if c.counted != "" {
				counted["q"] = []byte(c.counted)
			}
			end := time.Date(2026, 12, 25, 13, 30, 0, 0, time.UTC)
			got, _ := domain.Late.Keep([]domain.LateSubmission{{Answer: domain.Answer{QuestionID: "q", Payload: []byte(c.given)}}}, counted, end.Add(-time.Hour), end)
			if kept := len(got) == 1; kept != c.kept {
				t.Errorf("kept = %v, want %v", kept, c.kept)
			}
		})
	}
}

// TestTheDevicesClockOnlyEverRulesAnAnswerOut fails when an answer typed after
// the deadline by its own device's word is kept or goes unnamed, or when a time that cannot be
// is passed on as one.
func TestTheDevicesClockOnlyEverRulesAnAnswerOut(t *testing.T) {
	start := time.Date(2026, 12, 25, 12, 30, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	at := func(d time.Duration) *time.Time { return new(end.Add(d)) }
	given := func(id string, typed *time.Time) domain.LateSubmission {
		return domain.LateSubmission{Answer: domain.Answer{QuestionID: id, Payload: []byte(`{"type":"true_false","value":true}`)}, TypedAt: typed}
	}
	got, after := domain.Late.Keep([]domain.LateSubmission{
		given("before", at(-time.Minute)), given("on it", at(0)), given("after", at(time.Second)),
		given("unsaid", nil), given("before the paper began", at(-2*time.Hour)), given("after, and counted", at(time.Second)),
	}, map[string][]byte{"after, and counted": []byte(`{"type":"true_false","value":true}`)}, start, end)
	var ids []string
	typed := map[string]*time.Time{}
	for _, a := range got {
		ids = append(ids, a.QuestionID)
		typed[a.QuestionID] = a.TypedAt
	}
	if want := []string{"before", "on it", "unsaid", "before the paper began"}; !slices.Equal(ids, want) {
		t.Errorf("kept %v, want %v", ids, want)
	}
	if want := []string{"after"}; !slices.Equal(after, want) {
		t.Errorf("typed after the deadline: %v, want %v: an answer that counts already lost nothing", after, want)
	}
	if typed["before"] == nil || !typed["before"].Equal(*at(-time.Minute)) {
		t.Errorf("typedAt = %v, want the device's", typed["before"])
	}
	if typed["before the paper began"] != nil {
		t.Errorf("typedAt = %v, want none for a time before the paper began", typed["before the paper began"])
	}
}
