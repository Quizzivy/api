package tabular_test

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"quizzivy/internal/platform/tabular"
)

func TestAFileStemIsFoldedToASCII(t *testing.T) {
	for in, want := range map[string]string{
		"Lớp IELTS Đông 6.5":       "lop-ielts-dong-6-5",
		"  HK1 / 2026–2027 ":       "hk1-2026-2027",
		"=HYPERLINK(\"x\")":        "hyperlink-x",
		"Ôn tập":                   "on-tap",
		"日本語":                      "",
		strings.Repeat("abc ", 20): "abc-abc-abc-abc-abc-abc-abc-abc-abc-abc",
	} {
		if got := tabular.FileStem(in); got != want {
			t.Errorf("FileStem(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSheetNamesAreWhatExcelAcceptsAndUnique(t *testing.T) {
	var names tabular.SheetNames
	for _, c := range []struct{ in, want string }{
		{"Lớp A", "Lớp A"},
		{"lớp a", "lớp a (2)"},
		{"Lớp A", "Lớp A (3)"},
		{"[IELTS]: 6.5/7?*", "IELTS 6.57"},
		{"'Quoted'", "Quoted"},
		{"", "Sheet"},
		{"???", "Sheet (2)"},
		{strings.Repeat("Đ", 40), strings.Repeat("Đ", 31)},
		{strings.Repeat("Đ", 40), strings.Repeat("Đ", 27) + " (2)"},
	} {
		if got := names.Name(c.in); got != c.want {
			t.Errorf("Name(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAZipHoldsOneEscapedCSVPerFile(t *testing.T) {
	var out bytes.Buffer
	z := tabular.NewZip(&out)
	for _, stem := range []string{"Lớp A", "Lớp Á", "=1"} {
		c, err := z.CSV(stem)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Row("Student", "=HYPERLINK(\"x\")"); err != nil {
			t.Fatal(err)
		}
		if err := c.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range archive.File {
		names = append(names, f.Name)
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(r)
		if want := "\xEF\xBB\xBFStudent,\"'=HYPERLINK(\"\"x\"\")\"\r\n"; string(body) != want {
			t.Errorf("%s holds %q, want %q", f.Name, body, want)
		}
	}
	if strings.Join(names, " ") != "lop-a.csv lop-a-2.csv 1.csv" {
		t.Errorf("files %v", names)
	}
}

func TestAWorkbookWritesNumbersAsNumbersAndTextEscaped(t *testing.T) {
	book := tabular.NewWorkbook()
	for _, sheet := range []string{"Lớp A", "Lớp B"} {
		if err := book.Sheet(sheet); err != nil {
			t.Fatal(err)
		}
		if err := book.Row(tabular.Text("@SUM(A1)"), tabular.Number(87.5), tabular.Text("")); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if _, err := book.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if got := f.GetSheetList(); strings.Join(got, "|") != "Lớp A|Lớp B" {
		t.Fatalf("sheets %v, want Lớp A, Lớp B", got)
	}
	for _, sheet := range []string{"Lớp A", "Lớp B"} {
		if v, _ := f.GetCellValue(sheet, "A1"); v != "'@SUM(A1)" {
			t.Errorf("%s A1 = %q, want the escaped text", sheet, v)
		}
		if kind, _ := f.GetCellType(sheet, "B1"); kind != excelize.CellTypeNumber && kind != excelize.CellTypeUnset {
			t.Errorf("%s B1 is %v, want a number", sheet, kind)
		}
		if v, _ := f.GetCellValue(sheet, "B1"); v != "87.5" {
			t.Errorf("%s B1 = %q, want 87.5", sheet, v)
		}
		if formula, _ := f.GetCellFormula(sheet, "A1"); formula != "" {
			t.Errorf("%s A1 holds formula %q", sheet, formula)
		}
	}
}
