package domain_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"quizzivy/internal/modules/vocabulary/domain"
)

func sheet(rows ...[]string) []domain.SheetRow {
	out := make([]domain.SheetRow, len(rows))
	for i, cells := range rows {
		out[i] = domain.SheetRow{Line: i + 2, Cells: cells}
	}
	return out
}

func TestWhatASheetComesTo(t *testing.T) {
	long := func(n int) string { return strings.Repeat("ữ", n) }
	plan := domain.PlanImport(sheet(
		[]string{"platform", "noun", "sân ga", "Wait on the platform."},
		[]string{"  Departure ", "danh từ"},
		[]string{"get on", "Phr. V.", "lên xe"},
		[]string{"PLATFORM", "n."},
		[]string{"", "noun", "hành lý xách tay"},
		[]string{"delayed", "tt", "bị hoãn"},
		[]string{"customs"},
		[]string{"=CMD()", "", "công thức"},
		[]string{long(121)},
		[]string{long(120), "", long(301)},
		[]string{"a", "", long(300), long(501)},
		[]string{"b", "", "", long(500), "a fifth cell"},
	), map[string]bool{"customs": true})

	want := []domain.WordText{
		{Term: "platform", PartOfSpeech: domain.Noun, Meaning: "sân ga", Example: "Wait on the platform."},
		{Term: "Departure", PartOfSpeech: domain.Noun},
		{Term: "get on", PartOfSpeech: domain.PhrasalVerb, Meaning: "lên xe"},
		{Term: "=CMD()", Meaning: "công thức"},
		{Term: "b", Example: long(500)},
	}
	if !slices.Equal(plan.Words, want) {
		t.Errorf("the words are\n%+v\nwant\n%+v", plan.Words, want)
	}
	if plan.Skipped != 2 || plan.Rejected != 5 {
		t.Errorf("%d skipped and %d rejected, want 2 and 5", plan.Skipped, plan.Rejected)
	}
	rows, truncated := plan.Report()
	var told []string
	for _, row := range rows {
		told = append(told, fmt.Sprintf("%d %s%s", row.Line, row.Outcome[:1], row.Reason))
	}
	if got := strings.Join(told, ", "); truncated || got != "2 a, 3 a, 4 a, 5 s, 6 rTERM_EMPTY, 7 rPART_OF_SPEECH_UNKNOWN, 8 s, 9 a, 10 rTERM_TOO_LONG, 11 rMEANING_TOO_LONG, 12 rEXAMPLE_TOO_LONG, 13 a" {
		t.Errorf("the rows are %s, truncated=%v", got, truncated)
	}
	if rows[5].PartOfSpeech != "tt" || rows[8].Term != long(120) {
		t.Errorf("a refused row shows %q and %d bytes of its term, want the cell's text and its first 120 characters", rows[5].PartOfSpeech, len(rows[8].Term))
	}
}

// TestALongReportKeepsEveryRejectedRow fails when a row to correct is hidden
// behind rows that are fine.
func TestALongReportKeepsEveryRejectedRow(t *testing.T) {
	build := func(good, bad int) domain.Import {
		var rows [][]string
		for i := range good {
			rows = append(rows, []string{fmt.Sprintf("word %d", i)})
		}
		for range bad {
			rows = append(rows, []string{""})
		}
		return domain.PlanImport(sheet(rows...), nil)
	}
	for _, c := range []struct{ good, bad, shown, rejected int }{{150, 3, 100, 3}, {20, 130, 100, 100}, {100, 0, 100, 0}} {
		plan := build(c.good, c.bad)
		rows, truncated := plan.Report()
		rejected := 0
		for _, row := range rows {
			if row.Outcome == domain.ImportRejected {
				rejected++
			}
		}
		if len(rows) != c.shown || rejected != c.rejected || truncated != (c.good+c.bad > 100) {
			t.Errorf("%d good and %d bad rows: %d shown, %d of them rejected, truncated=%v", c.good, c.bad, len(rows), rejected, truncated)
		}
		if !slices.IsSortedFunc(rows, func(a, b domain.ImportRow) int { return a.Line - b.Line }) {
			t.Errorf("%d good and %d bad rows: not in the sheet's order", c.good, c.bad)
		}
	}
}

func TestATextIsPutOnOneCleanLine(t *testing.T) {
	for in, want := range map[string]string{
		" get\n\ton ":                  "get on",
		"zero\u200bwidth\x00":          "zerowidth",
		"no\u00a0break":                "no break",
		"nghi\u0303a \u0111a\u0323t":   "nghĩa đạt",
		"\ufeffword":                   "word",
		"mother-in-law, o'clock (n.)!": "mother-in-law, o'clock (n.)!",
	} {
		if got := domain.CleanText(in); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
}
