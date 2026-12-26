package export

import (
	"encoding/csv"
	"io"
)

// SafeCell protects a text cell against spreadsheet formula injection: a cell
// that starts with = + - @, a tab or a carriage return is prefixed with a
// single quote, so spreadsheet apps show it as text instead of running it.
// Use it for text that people typed; numbers, dates and ids written by the
// app are left alone so a negative amount stays -12.50.
func SafeCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	return s
}

// CSVWriter writes UTF-8 CSV with a header row. Columns marked as text are
// passed through SafeCell.
type CSVWriter struct {
	w    *csv.Writer
	text []bool
}

// CSVColumn is one column of a CSV file.
type CSVColumn struct {
	Name string
	// Text marks free text that people typed (names, descriptions, notes),
	// which is protected with SafeCell.
	Text bool
}

// NewCSVWriter writes the header row and returns a writer for the rows.
func NewCSVWriter(w io.Writer, cols []CSVColumn) (*CSVWriter, error) {
	cw := &CSVWriter{w: csv.NewWriter(w), text: make([]bool, len(cols))}
	header := make([]string, len(cols))
	for i, c := range cols {
		header[i] = c.Name
		cw.text[i] = c.Text
	}
	return cw, cw.w.Write(header)
}

// Write writes one row; it must have one value per column.
func (c *CSVWriter) Write(row []string) error {
	out := make([]string, len(row))
	for i, v := range row {
		if i < len(c.text) && c.text[i] {
			v = SafeCell(v)
		}
		out[i] = v
	}
	return c.w.Write(out)
}

// Flush writes buffered rows and returns any write error.
func (c *CSVWriter) Flush() error {
	c.w.Flush()
	return c.w.Error()
}
