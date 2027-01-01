package labcheck

import (
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/xuri/excelize/v2"
)

type cellPos struct {
	row int
	col int
}

// cellDate is a date or time resolved from XLSX stored metadata. value is in
// UTC; timeOnly values store a time of day on year 0, January 1.
type cellDate struct {
	value    time.Time
	timeOnly bool
}

func (d cellDate) String() string {
	if d.timeOnly {
		return d.value.Format("15:04:05.999")
	}
	if d.value.Hour() == 0 && d.value.Minute() == 0 && d.value.Second() == 0 && d.value.Nanosecond() == 0 {
		return d.value.Format("2006-01-02")
	}
	return d.value.Format("2006-01-02 15:04:05.999")
}

// dateAt reports whether the cell at row and col (data rows only, zero-based)
// was read from XLSX date metadata.
func (t *table) dateAt(row, col int) (cellDate, bool) {
	if t.dates == nil {
		return cellDate{}, false
	}
	d, ok := t.dates[cellPos{row: row, col: col}]
	return d, ok
}

func isXLSXPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".xlsx")
}

func readXLSX(path, sheet, decimal string) (*table, error) {
	return readXLSXWithOptions(path, sheet, decimal)
}

func readXLSXWithOptions(path, sheet, decimal string, opts ...excelize.Options) (*table, error) {
	return readXLSXTable(path, sheet, decimal, false, opts...)
}

func readXLSXTable(path, sheet, decimal string, retainNumbers bool, opts ...excelize.Options) (*table, error) {
	file, err := excelize.OpenFile(path, opts...)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	sheets := file.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("workbook has no sheets")
	}
	name := sheet
	if name == "" {
		name = sheets[0]
	} else if !contains(sheets, name) {
		return nil, fmt.Errorf("sheet %q not found (available: %s)", name, strings.Join(sheets, ", "))
	}

	// Raw values are the stored cell contents. Displayed values depend on
	// Excel's locale and number format, so they must not drive validation.
	records, err := file.GetRows(name, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("sheet %q is empty", name)
	}

	date1904 := false
	if props, err := file.GetWorkbookProps(); err == nil && props.Date1904 != nil {
		date1904 = *props.Date1904
	}

	styles := &xlsxStyleCache{file: file, cache: make(map[int]xlsxFormatKind)}
	dates := make(map[cellPos]cellDate)
	var numbers map[cellPos]string
	if retainNumbers {
		numbers = make(map[cellPos]string)
	}
	for r := range records {
		for c := range records[r] {
			axis, err := excelize.CoordinatesToCellName(c+1, r+1)
			if err != nil {
				continue
			}
			raw := records[r][c]
			value, date, isDate, isNumber := normalizeXLSXCell(file, name, axis, raw, decimal, date1904, styles)
			records[r][c] = value
			if r == 0 {
				continue
			}
			pos := cellPos{row: r - 1, col: c}
			if isDate {
				dates[pos] = date
			} else if isNumber && retainNumbers {
				numbers[pos] = raw
			}
		}
	}

	// Excel stores a rectangular grid, so trailing empty rows can exist
	// even when the user only filled the table above them.
	for len(records) > 1 && allEmpty(records[len(records)-1]) {
		records = records[:len(records)-1]
	}

	header := make([]string, len(records[0]))
	for i, cell := range records[0] {
		header[i] = strings.TrimSpace(cell)
	}
	rows := make([][]string, 0, len(records)-1)
	lines := make([]int, 0, len(records)-1)
	for i, record := range records[1:] {
		// GetRows trims trailing blank cells; pad them back so missing
		// required values are still reported at the right column.
		if len(record) < len(header) {
			padded := make([]string, len(header))
			copy(padded, record)
			record = padded
		}
		rows = append(rows, record)
		lines = append(lines, i+2)
	}
	return &table{header: header, rows: rows, lines: lines, dates: dates, numbers: numbers}, nil
}

func normalizeXLSXCell(file *excelize.File, sheet, axis, raw, decimal string, date1904 bool, styles *xlsxStyleCache) (text string, date cellDate, isDate, isNumber bool) {
	if raw == "" {
		return raw, cellDate{}, false, false
	}
	cellType, err := file.GetCellType(sheet, axis)
	if err != nil {
		return raw, cellDate{}, false, false
	}
	switch cellType {
	case excelize.CellTypeSharedString, excelize.CellTypeInlineString, excelize.CellTypeFormula:
		return raw, cellDate{}, false, false
	case excelize.CellTypeBool:
		return normalizeXLSXBool(raw), cellDate{}, false, false
	case excelize.CellTypeError:
		return raw, cellDate{}, false, false
	case excelize.CellTypeDate:
		date, ok := parseXLSXISODate(raw)
		if !ok {
			return raw, cellDate{}, false, false
		}
		return date.String(), date, true, false
	case excelize.CellTypeNumber, excelize.CellTypeUnset:
	default:
		return raw, cellDate{}, false, false
	}

	number, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return raw, cellDate{}, false, false
	}
	kind := styles.format(sheet, axis)
	if kind.date {
		if date, ok := excelSerialDate(number, date1904, kind.timeOnly); ok {
			return date.String(), date, true, false
		}
		return formatXLSXNumber(number, decimal), cellDate{}, false, false
	}
	return formatXLSXNumber(number, decimal), cellDate{}, false, true
}

func normalizeXLSXBool(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true":
		return "true"
	case "0", "false":
		return "false"
	}
	return raw
}

func formatXLSXNumber(value float64, decimal string) string {
	canonical := strconv.FormatFloat(value, 'f', -1, 64)
	if decimal == "," {
		canonical = strings.Replace(canonical, ".", ",", 1)
	}
	return canonical
}

// xlsxFormatKind classifies a stored number format. timeOnly marks clock
// formats with no date component such as hh:mm and [h]:mm:ss.
type xlsxFormatKind struct {
	date     bool
	timeOnly bool
}

type xlsxStyleCache struct {
	file  *excelize.File
	cache map[int]xlsxFormatKind
}

func (s *xlsxStyleCache) format(sheet, axis string) xlsxFormatKind {
	styleID, err := s.file.GetCellStyle(sheet, axis)
	if err != nil {
		return xlsxFormatKind{}
	}
	if kind, ok := s.cache[styleID]; ok {
		return kind
	}
	var kind xlsxFormatKind
	if style, err := s.file.GetStyle(styleID); err == nil {
		if style.CustomNumFmt != nil {
			kind = analyzeXLSXFormat(*style.CustomNumFmt)
		} else if style.NumFmt != 0 {
			kind = builtInXLSXFormat(style.NumFmt)
		}
	}
	s.cache[styleID] = kind
	return kind
}

// builtInXLSXFormat covers Excel built-in number format IDs. IDs 27-36 and
// 50-58 are locale-specific date or time layouts; they are always dates or
// times, though only some are time-only. Thai locale IDs 59-62 and 67-70 are
// numeric formats, while 71-81 are date/time layouts.
func builtInXLSXFormat(id int) xlsxFormatKind {
	switch {
	case id >= 14 && id <= 22:
		return xlsxFormatKind{date: true, timeOnly: id >= 18 && id <= 21}
	case id >= 27 && id <= 36:
		return xlsxFormatKind{date: true}
	case id >= 45 && id <= 47:
		return xlsxFormatKind{date: true, timeOnly: true}
	case id >= 50 && id <= 58:
		return xlsxFormatKind{date: true}
	case id >= 71 && id <= 81:
		timeOnly := id == 75 || id == 76 || (id >= 78 && id <= 80)
		return xlsxFormatKind{date: true, timeOnly: timeOnly}
	}
	return xlsxFormatKind{}
}

// analyzeXLSXFormat scans an Excel number format code for date/time tokens
// while skipping literals in quotes, backslash escapes, skip/fill characters
// and bracket sections such as [Red], [>=100], [$-409] and currency codes.
func analyzeXLSXFormat(format string) xlsxFormatKind {
	runes := []rune(format)
	hasDate, hasTime, hasMonth := false, false, false
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '"':
			for i++; i < len(runes) && runes[i] != '"'; i++ {
				if runes[i] == '\\' {
					i++
				}
			}
		case '\\', '_', '*':
			i++
		case '[':
			end := i + 1
			for end < len(runes) && runes[end] != ']' {
				end++
			}
			if end < len(runes) && isElapsedTimeToken(string(runes[i+1:end])) {
				hasTime = true
			}
			i = end
		default:
			if hasRunePrefixFold(runes[i:], "am/pm") {
				hasTime = true
				i += 4
				continue
			}
			if hasRunePrefixFold(runes[i:], "a/p") {
				hasTime = true
				i += 2
				continue
			}
			switch unicode.ToLower(runes[i]) {
			case 'y', 'd':
				hasDate = true
			case 'h', 's':
				hasTime = true
			case 'm':
				hasMonth = true
			}
		}
	}
	if hasDate || hasTime {
		return xlsxFormatKind{date: true, timeOnly: !hasDate && hasTime}
	}
	if hasMonth {
		return xlsxFormatKind{date: true}
	}
	return xlsxFormatKind{}
}

func isElapsedTimeToken(content string) bool {
	content = strings.TrimSpace(content)
	if content == "" {
		return false
	}
	for _, r := range strings.ToLower(content) {
		if r != 'h' && r != 'm' && r != 's' {
			return false
		}
	}
	return true
}

func hasRunePrefixFold(runes []rune, prefix string) bool {
	p := []rune(prefix)
	if len(runes) < len(p) {
		return false
	}
	for i := range p {
		if unicode.ToLower(runes[i]) != p[i] {
			return false
		}
	}
	return true
}

const (
	xlsxMillisecondsPerDay = int64(24 * 60 * 60 * 1000)
	xlsxMaxSerial          = 3_000_000 // past 9999-12-31; guards int conversion
)

// excelSerialDate converts an Excel date serial using the workbook's 1900 or
// 1904 date system. It rejects serials that do not map to a real date, such
// as negative values, 1900's nonexistent February 29 (serial 60) and dates
// after 9999-12-31.
func excelSerialDate(serial float64, date1904, timeOnly bool) (cellDate, bool) {
	if math.IsNaN(serial) || math.IsInf(serial, 0) || serial < 0 || serial > xlsxMaxSerial {
		return cellDate{}, false
	}
	whole := int(math.Floor(serial))
	ms := int64(math.Round((serial - float64(whole)) * float64(xlsxMillisecondsPerDay)))
	if ms >= xlsxMillisecondsPerDay {
		ms -= xlsxMillisecondsPerDay
		whole++
	}
	if timeOnly || (!date1904 && whole == 0 && serial > 0) {
		t := time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(ms) * time.Millisecond)
		return cellDate{value: t, timeOnly: true}, true
	}

	var date time.Time
	switch {
	case date1904:
		date = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, whole)
	case whole < 1 || whole == 60:
		return cellDate{}, false
	case whole < 60:
		date = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, whole-1)
	default:
		date = time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, whole)
	}
	if date.Year() > 9999 {
		return cellDate{}, false
	}
	if ms > 0 {
		date = date.Add(time.Duration(ms) * time.Millisecond)
	}
	return cellDate{value: date}, true
}

func parseXLSXISODate(raw string) (cellDate, bool) {
	s := strings.TrimSpace(raw)
	for _, candidate := range []string{s, strings.ReplaceAll(s, ",", ".")} {
		for _, layout := range []string{
			"2006-01-02",
			"2006-01-02T15:04:05",
			"2006-01-02T15:04:05.999999999",
			"2006-01-02 15:04:05",
			"2006-01-02 15:04:05.999999999",
			"20060102T150405",
			"20060102T150405.999999999",
		} {
			if t, err := time.Parse(layout, candidate); err == nil {
				return cellDate{value: t.UTC()}, true
			}
		}
		if t, err := time.Parse(time.RFC3339Nano, candidate); err == nil {
			return cellDate{value: t.UTC()}, true
		}
		for _, layout := range []string{"20060102T150405Z0700", "20060102T150405Z07:00"} {
			if t, err := time.Parse(layout, candidate); err == nil {
				return cellDate{value: t.UTC()}, true
			}
		}
	}
	return cellDate{}, false
}

func allEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
