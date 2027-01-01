package labcheck

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"iter"
	"math"
	"os"
	"strings"
	"unicode/utf8"
)

type dataRow struct {
	values []string
	line   int
	sheet  *table
	index  int
}

func (r dataRow) dateAt(col int) (cellDate, bool) {
	if r.sheet == nil {
		return cellDate{}, false
	}
	return r.sheet.dateAt(r.index, col)
}

type rowSource struct {
	header []string
	// rows is single-use. CSV value slices are valid only until the next row;
	// individual strings can be retained by rules and aggregates.
	rows  iter.Seq2[dataRow, error]
	close func()
}

func openRowSource(path, delimiter, decimal, sheet string) (*rowSource, error) {
	if isXLSXPath(path) {
		t, err := readXLSX(path, sheet, decimal)
		if err != nil {
			return nil, err
		}
		return tableRows(t), nil
	}
	if sheet != "" {
		return nil, fmt.Errorf("sheet selection is only supported for XLSX files")
	}
	return openCSVRows(path, delimiter)
}

func tableRows(t *table) *rowSource {
	return &rowSource{
		header: t.header,
		rows: func(yield func(dataRow, error) bool) {
			for i, values := range t.rows {
				if !yield(dataRow{values: values, line: t.lineAt(i), sheet: t, index: i}, nil) {
					return
				}
			}
		},
		close: func() {},
	}
}

func openCSVRows(path, delimiter string) (*rowSource, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	source, err := csvRows(file, path, delimiter)
	if err != nil {
		file.Close()
		return nil, err
	}
	source.close = func() { file.Close() }
	return source, nil
}

func csvRows(file *os.File, path, delimiter string) (*rowSource, error) {
	// Validate the bytes first so an invalid encoding still takes precedence
	// over a CSV syntax error, even when the invalid byte is later in the file.
	line, err := invalidUTF8Line(file)
	if err != nil {
		return nil, err
	}
	if line > 0 {
		return nil, fmt.Errorf("%s is not valid UTF-8 (first invalid byte on line %d); save it as \"CSV UTF-8\" and try again", path, line)
	}

	var bom [3]byte
	n, err := file.ReadAt(bom[:], 0)
	if err != nil && err != io.EOF {
		return nil, err
	}
	var offset int64
	if string(bom[:n]) == "\ufeff" {
		offset = int64(n)
	}
	start := func() io.Reader { return io.NewSectionReader(file, offset, math.MaxInt64-offset) }
	reader := newCSVReader(start(), sniffCSVDelimiter(start, delimiter))
	reader.ReuseRecord = true
	first, err := reader.Read()
	if err == io.EOF {
		return nil, fmt.Errorf("file is empty")
	}
	if err != nil {
		return nil, fmt.Errorf("cannot parse CSV: %w", err)
	}
	header := make([]string, len(first))
	for i, name := range first {
		header[i] = strings.TrimSpace(name)
	}
	return &rowSource{
		header: header,
		rows: func(yield func(dataRow, error) bool) {
			for {
				values, err := reader.Read()
				if err == io.EOF {
					return
				}
				if err != nil {
					yield(dataRow{}, fmt.Errorf("cannot parse CSV: %w", err))
					return
				}
				line, _ := reader.FieldPos(0)
				if !yield(dataRow{values: values, line: line}, nil) {
					return
				}
			}
		},
	}, nil
}

// invalidUTF8Line scans fixed-size chunks, carrying an incomplete rune into
// the next read. LF counts physical lines even inside quoted fields.
func invalidUTF8Line(r io.Reader) (int, error) {
	buf := make([]byte, 32*1024)
	line, pending, invalid := 1, 0, 0
	for {
		n, err := r.Read(buf[pending:])
		if err != nil && err != io.EOF {
			return 0, err
		}
		if invalid == 0 {
			data := buf[:pending+n]
			pending = 0
			if utf8.Valid(data) {
				line += bytes.Count(data, []byte{'\n'})
			} else {
				for len(data) > 0 {
					if err == nil && !utf8.FullRune(data) {
						pending = copy(buf, data)
						break
					}
					r, size := utf8.DecodeRune(data)
					if r == utf8.RuneError && size == 1 {
						invalid = line
						break
					}
					if r == '\n' {
						line++
					}
					data = data[size:]
				}
			}
		}
		if err == io.EOF {
			return invalid, nil
		}
	}
}

func newCSVReader(input io.Reader, delimiter rune) *csv.Reader {
	reader := csv.NewReader(input)
	reader.Comma = delimiter
	reader.FieldsPerRecord = -1 // ragged rows are a finding, not a crash
	reader.TrimLeadingSpace = true
	return reader
}

func sniffCSVDelimiter(start func() io.Reader, configured string) rune {
	switch configured {
	case ",":
		return ','
	case ";":
		return ';'
	case "\t", "tab":
		return '\t'
	}
	// Parse logical records so quoted delimiters and newlines stay inside fields.
	// A candidate that never splits the header cannot win on consistency alone.
	best, bestMatches, bestWidth := ',', 0, 1
	for _, candidate := range []rune{',', ';', '\t'} {
		reader := newCSVReader(start(), candidate)
		reader.ReuseRecord = true
		header, err := reader.Read()
		if err != nil || len(header) < 2 {
			continue
		}
		width := len(header)
		matches := 0
		for i := 0; i < 10; i++ {
			row, err := reader.Read()
			if err != nil {
				break
			}
			if len(row) == width {
				matches++
			}
		}
		if matches > bestMatches || (matches == bestMatches && width > bestWidth) {
			best, bestMatches, bestWidth = candidate, matches, width
		}
	}
	return best
}
