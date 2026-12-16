package tabular

import (
	"fmt"
	"io"

	"github.com/xuri/excelize/v2"
)

// Value is one cell a workbook writes: a number when Number is set, else
// text, which passes through EscapeCell.
type Value struct {
	Text   string
	Number *float64
}

// Text is a text cell.
func Text(s string) Value { return Value{Text: s} }

// Number is a numeric cell.
func Number(f float64) Value { return Value{Number: &f} }

// Workbook writes an XLSX file a sheet at a time through excelize's
// StreamWriter, so a sheet's rows are not held as cells in memory. Sheet
// names come from SheetNames.
type Workbook struct {
	file   *excelize.File
	stream *excelize.StreamWriter
	names  SheetNames
	row    int
	sheets int
}

// NewWorkbook starts an empty workbook.
func NewWorkbook() *Workbook { return &Workbook{file: excelize.NewFile()} }

// Sheet starts the next sheet, named from name.
func (b *Workbook) Sheet(name string) error {
	if err := b.flush(); err != nil {
		return err
	}
	name = b.names.Name(name)
	first := b.file.GetSheetName(0)
	if b.sheets == 0 {
		if err := b.file.SetSheetName(first, name); err != nil {
			return fmt.Errorf("tabular: name sheet %q: %w", name, err)
		}
	} else if _, err := b.file.NewSheet(name); err != nil {
		return fmt.Errorf("tabular: add sheet %q: %w", name, err)
	}
	stream, err := b.file.NewStreamWriter(name)
	if err != nil {
		return fmt.Errorf("tabular: stream sheet %q: %w", name, err)
	}
	b.stream, b.row = stream, 0
	b.sheets++
	return nil
}

// Row writes the sheet's next row.
func (b *Workbook) Row(values ...Value) error {
	if b.stream == nil {
		return fmt.Errorf("tabular: a row before any sheet")
	}
	b.row++
	cells := make([]any, len(values))
	for i, v := range values {
		if v.Number != nil {
			cells[i] = *v.Number
		} else {
			cells[i] = EscapeCell(v.Text)
		}
	}
	at, err := excelize.CoordinatesToCellName(1, b.row)
	if err != nil {
		return err
	}
	if err := b.stream.SetRow(at, cells); err != nil {
		return fmt.Errorf("tabular: write row %d: %w", b.row, err)
	}
	return nil
}

func (b *Workbook) flush() error {
	if b.stream == nil {
		return nil
	}
	if err := b.stream.Flush(); err != nil {
		return fmt.Errorf("tabular: flush sheet: %w", err)
	}
	b.stream = nil
	return nil
}

// WriteTo writes the finished workbook to w; a workbook without sheets has
// one empty sheet.
func (b *Workbook) WriteTo(w io.Writer) (int64, error) {
	if err := b.flush(); err != nil {
		return 0, err
	}
	defer func() { _ = b.file.Close() }()
	b.file.SetActiveSheet(0)
	n, err := b.file.WriteTo(w)
	if err != nil {
		return n, fmt.Errorf("tabular: write the workbook: %w", err)
	}
	return n, nil
}
