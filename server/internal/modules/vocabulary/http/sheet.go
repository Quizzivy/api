// Package http serves the vocabulary module's operations.
package http

import (
	"bytes"
	"errors"
	"strings"

	"quizzivy/internal/modules/vocabulary/domain"
	"quizzivy/internal/platform/tabular"
)

// MaxImportRows is how many words one file or pasted text may hold, and
// MaxImportBytes how large a file may be.
const (
	MaxImportRows  = 2000
	MaxImportBytes = 2 << 20
)

// ErrNoRows refuses a file or a text that holds nothing below its header.
var ErrNoRows = errors.New("vocabulary: the sheet has no rows")

// SheetFromFile reads the rows of a CSV file or of a workbook's first sheet.
// A workbook is told from a CSV file by its bytes, never by its name. Every
// refusal is ErrNoRows or wraps one of tabular's errors.
func SheetFromFile(data []byte, firstRowIsHeader bool) (sheet []domain.SheetRow, err error) {
	format := tabular.FormatCSV
	if bytes.HasPrefix(data, []byte("PK")) || bytes.HasPrefix(data, []byte("\xD0\xCF\x11\xE0")) {
		format = tabular.FormatXLSX
	}
	table, err := tabular.ReadTable(bytes.NewReader(data), int64(len(data)), format, tabular.Limits{
		Bytes: MaxImportBytes, Rows: MaxImportRows, Columns: 20, CellChars: 1000,
	})
	if errors.Is(err, tabular.ErrEmpty) {
		return nil, ErrNoRows
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, table.Close()) }()
	if !firstRowIsHeader {
		sheet = append(sheet, domain.SheetRow{Line: table.HeaderLine, Cells: table.Header})
	}
	for row, err := range table.Rows() {
		if err != nil {
			return nil, err
		}
		sheet = append(sheet, domain.SheetRow{Line: row.Line, Cells: row.Cells})
	}
	return bounded(sheet)
}

// SheetFromText reads a pasted text: a word a line, its columns separated by
// tabs, as a copied sheet has them. Blank lines are not rows.
func SheetFromText(text string, firstRowIsHeader bool) ([]domain.SheetRow, error) {
	var sheet []domain.SheetRow
	header := firstRowIsHeader
	line := 0
	for raw := range strings.Lines(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")) {
		line++
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if header {
			header = false
			continue
		}
		sheet = append(sheet, domain.SheetRow{Line: line, Cells: strings.Split(raw, "\t")})
	}
	return bounded(sheet)
}

func bounded(sheet []domain.SheetRow) ([]domain.SheetRow, error) {
	switch {
	case len(sheet) == 0:
		return nil, ErrNoRows
	case len(sheet) > MaxImportRows:
		return nil, tabular.ErrTooManyRows
	}
	return sheet, nil
}
