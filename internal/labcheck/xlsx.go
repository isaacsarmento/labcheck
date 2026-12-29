package labcheck

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

func isXLSXPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".xlsx")
}

func readXLSX(path, sheet, decimal string) (*table, error) {
	file, err := excelize.OpenFile(path)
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

	records, err := file.GetRows(name)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("sheet %q is empty", name)
	}
	rawRecords, err := file.GetRows(name, excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, err
	}

	styleCache := make(map[int]bool)
	for r := range records {
		if r >= len(rawRecords) {
			break
		}
		for c := range records[r] {
			if c >= len(rawRecords[r]) {
				continue
			}
			records[r][c] = normalizeXLSXCell(file, name, r, c, records[r][c], rawRecords[r][c], decimal, styleCache)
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
	for _, record := range records[1:] {
		// GetRows trims trailing blank cells; pad them back so missing
		// required values are still reported at the right column.
		if len(record) < len(header) {
			padded := make([]string, len(header))
			copy(padded, record)
			record = padded
		}
		rows = append(rows, record)
	}
	return &table{header: header, rows: rows}, nil
}

func normalizeXLSXCell(file *excelize.File, sheet string, r, c int, formatted, raw, decimal string, styleCache map[int]bool) string {
	if formatted == "" {
		return formatted
	}
	axis, err := excelize.CoordinatesToCellName(c+1, r+1)
	if err != nil {
		return formatted
	}
	cellType, err := file.GetCellType(sheet, axis)
	if err != nil {
		return formatted
	}
	if cellType != excelize.CellTypeUnset && cellType != excelize.CellTypeNumber {
		return formatted
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return formatted
	}
	if isDateStyle(file, sheet, axis, styleCache) {
		return formatted
	}
	canonical := strconv.FormatFloat(value, 'f', -1, 64)
	if decimal == "," {
		canonical = strings.Replace(canonical, ".", ",", 1)
	}
	return canonical
}

func isDateStyle(file *excelize.File, sheet, axis string, cache map[int]bool) bool {
	styleID, err := file.GetCellStyle(sheet, axis)
	if err != nil {
		return false
	}
	if isDate, ok := cache[styleID]; ok {
		return isDate
	}
	style, err := file.GetStyle(styleID)
	if err != nil {
		cache[styleID] = false
		return false
	}
	isDate := isDateNumFmt(style.NumFmt)
	if style.CustomNumFmt != nil {
		isDate = looksLikeDateFormat(*style.CustomNumFmt)
	}
	cache[styleID] = isDate
	return isDate
}

func isDateNumFmt(id int) bool {
	switch {
	case id >= 14 && id <= 22:
		return true
	case id >= 27 && id <= 36:
		return true
	case id >= 45 && id <= 47:
		return true
	case id >= 50 && id <= 58:
		return true
	}
	return false
}

func looksLikeDateFormat(format string) bool {
	var cleaned strings.Builder
	inQuote, inBracket := false, false
	for _, r := range strings.ToLower(format) {
		switch {
		case r == '"' && !inBracket:
			inQuote = !inQuote
		case r == '[' && !inQuote:
			inBracket = true
		case r == ']' && !inQuote:
			inBracket = false
		case !inQuote && !inBracket:
			cleaned.WriteRune(r)
		}
	}
	for _, r := range cleaned.String() {
		switch r {
		case 'y', 'd', 'h', 's', 'm':
			return true
		}
	}
	return false
}

func allEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
