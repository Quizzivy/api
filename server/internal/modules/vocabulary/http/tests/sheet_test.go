package http_test

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"quizzivy/internal/modules/vocabulary/domain"
	vocabularyhttp "quizzivy/internal/modules/vocabulary/http"
	"quizzivy/internal/platform/tabular"
)

func told(sheet []domain.SheetRow) string {
	var rows []string
	for _, row := range sheet {
		rows = append(rows, fmt.Sprintf("%d:%s", row.Line, strings.TrimSpace(strings.Join(row.Cells, "/"))))
	}
	return strings.Join(rows, " ")
}

func workbook(t *testing.T, rows ...[]string) []byte {
	t.Helper()
	book := tabular.NewWorkbook()
	if err := book.Sheet("Từ"); err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		var values []tabular.Value
		for _, cell := range row {
			values = append(values, tabular.Text(cell))
		}
		if err := book.Row(values...); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if _, err := book.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestTheRowsOfAFile(t *testing.T) {
	csv := []byte("\xEF\xBB\xBF\nword;part;meaning\nplatform;noun;sân ga\n\n\"get on\";;\"lên xe; lên tàu\"\n=CMD();;\n")
	for name, c := range map[string]struct {
		data   []byte
		header bool
		want   string
	}{
		"a CSV file with a header":    {csv, true, "3:platform/noun/sân ga 5:get on//lên xe; lên tàu 6:=CMD()//"},
		"and one without":             {csv, false, "2:word/part/meaning 3:platform/noun/sân ga 5:get on//lên xe; lên tàu 6:=CMD()//"},
		"a workbook with a header":    {workbook(t, []string{"word", "part"}, []string{"customs", "noun"}), true, "2:customs/noun"},
		"a workbook of one row alone": {workbook(t, []string{"customs", "noun"}), false, "1:customs/noun"},
	} {
		sheet, err := vocabularyhttp.SheetFromFile(c.data, c.header)
		if got := told(sheet); err != nil || got != c.want {
			t.Errorf("%s: %q, %v, want %q", name, got, err, c.want)
		}
	}
}

func TestTheRowsOfAPastedText(t *testing.T) {
	text := "word\tpart\r\nplatform\tnoun\tsân ga\r\n\r\ncustoms\rdelayed\tadjective"
	for header, want := range map[bool]string{
		true:  "2:platform/noun/sân ga 4:customs 5:delayed/adjective",
		false: "1:word/part 2:platform/noun/sân ga 4:customs 5:delayed/adjective",
	} {
		sheet, err := vocabularyhttp.SheetFromText(text, header)
		if got := told(sheet); err != nil || got != want {
			t.Errorf("firstRowIsHeader=%v: %q, %v, want %q", header, got, err, want)
		}
	}
}

func TestASheetThatCannotBeRead(t *testing.T) {
	lines := func(n int) string { return strings.Repeat("word\n", n) }
	file := func(text string, header bool) error {
		_, err := vocabularyhttp.SheetFromFile([]byte(text), header)
		return err
	}
	pasted := func(text string, header bool) error {
		_, err := vocabularyhttp.SheetFromText(text, header)
		return err
	}
	for name, c := range map[string]struct{ got, want error }{
		"an empty file":                     {file("", false), vocabularyhttp.ErrNoRows},
		"a file that is its header":         {file("word,part\n", true), vocabularyhttp.ErrNoRows},
		"an empty text":                     {pasted(" \n\t\n", false), vocabularyhttp.ErrNoRows},
		"2,000 rows under a header":         {file(lines(2001), true), nil},
		"2,001 rows":                        {file(lines(2001), false), tabular.ErrTooManyRows},
		"2,001 rows under a header":         {file(lines(2002), true), tabular.ErrTooManyRows},
		"2,001 pasted rows":                 {pasted(lines(2001), false), tabular.ErrTooManyRows},
		"a CSV file that is not UTF-8":      {file("caf\xe9,noun\n", false), tabular.ErrNotUTF8},
		"a ZIP archive that is no workbook": {file("PK\x03\x04nothing", false), tabular.ErrFormat},
		"a file over 2 MiB":                 {file(strings.Repeat("a", 2<<20+1), false), tabular.ErrTooLarge},
	} {
		if !errors.Is(c.got, c.want) {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}
}
