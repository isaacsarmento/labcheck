package labcheck

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/xuri/excelize/v2"
)

func isXLSXPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".xlsx")
}

func readXLSX(path, sheet string) (*table, error) {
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

func allEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}
