package tabular

import (
	"archive/zip"
	"fmt"
	"io"
	"strconv"
)

// Zip writes CSV files into one ZIP archive, streamed to its writer: each
// file is a CSV as NewCSV writes it, named "<stem>.csv" with stem folded by
// FileStem ("class" when nothing is left) and made unique by a "-2" suffix.
type Zip struct {
	out   *zip.Writer
	taken map[string]bool
}

// NewZip starts an archive on w.
func NewZip(w io.Writer) *Zip {
	return &Zip{out: zip.NewWriter(w), taken: map[string]bool{}}
}

// CSV starts the next file. The previous file's CSV must be flushed first.
func (z *Zip) CSV(stem string) (*CSV, error) {
	base := FileStem(stem)
	if base == "" {
		base = "class"
	}
	name := base
	for i := 2; z.taken[name]; i++ {
		name = base + "-" + strconv.Itoa(i)
	}
	z.taken[name] = true
	entry, err := z.out.Create(name + ".csv")
	if err != nil {
		return nil, fmt.Errorf("tabular: start %s.csv: %w", name, err)
	}
	return NewCSV(entry)
}

// Close writes the archive's directory.
func (z *Zip) Close() error {
	if err := z.out.Close(); err != nil {
		return fmt.Errorf("tabular: close the archive: %w", err)
	}
	return nil
}
