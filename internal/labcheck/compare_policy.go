package labcheck

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type comparePolicy struct {
	schema  *Schema
	columns map[string]Column // nil for raw mode
}

func newComparePolicy(schema *Schema, mode CompareMode) comparePolicy {
	p := comparePolicy{schema: schema}
	if mode == CompareNormalized {
		p.columns = make(map[string]Column, len(schema.Columns))
		for _, col := range schema.Columns {
			p.columns[col.Name] = col
		}
	}
	return p
}

func (p comparePolicy) equal(column string, oldHeader, newHeader []string, oldRow, newRow dataRow, oldValue, newValue string) bool {
	col := p.columns[column]
	var oldPos, newPos int
	if col.Type == "date" || col.Type == "number" || col.Type == "integer" {
		var ok bool
		if oldPos, ok = columnIndex(oldHeader, column); !ok {
			oldPos = -1
		}
		if newPos, ok = columnIndex(newHeader, column); !ok {
			newPos = -1
		}
	}
	oldValue = reportCompareValue(col, oldRow, oldPos, oldValue)
	newValue = reportCompareValue(col, newRow, newPos, newValue)
	oldMissing, newMissing := p.schema.isMissing(oldValue), p.schema.isMissing(newValue)
	if oldMissing || newMissing {
		return oldMissing && newMissing
	}
	oldNormalized, oldOK := p.normalized(col, oldRow, oldPos, oldValue)
	newNormalized, newOK := p.normalized(col, newRow, newPos, newValue)
	if oldOK && newOK {
		return oldNormalized == newNormalized
	}
	return oldValue == newValue
}

func (p comparePolicy) normalized(col Column, row dataRow, pos int, value string) (string, bool) {
	switch col.Type {
	case "number", "integer":
		if raw, ok := storedCompareNumber(row, pos); ok {
			// SpreadsheetML stores numbers using a dot, irrespective of the schema's CSV locale.
			return exactCompareNumber(&Schema{Decimal: "."}, raw, col.Type == "integer")
		}
		return exactCompareNumber(p.schema, value, col.Type == "integer")
	case "date":
		var typed *cellDate
		if d, ok := row.dateAt(pos); ok {
			typed = &d
		}
		if parsed, err := ruleDateValue(value, col.Formats, typed); err == nil {
			return parsed.UTC().Format(time.RFC3339Nano), true
		}
	case "boolean":
		if b, err := parseBoolValue(value); err == nil {
			return strconv.FormatBool(b), true
		}
	}
	return "", false
}

func (p comparePolicy) rowKey(row dataRow, key []string, positions []int, parts []string, path string) (string, error) {
	for k, idx := range positions {
		col := p.columns[key[k]]
		var raw string
		if idx < len(row.values) {
			raw = reportCompareValue(col, row, idx, row.values[idx])
		}
		if p.schema.isMissing(raw) {
			return "", fmt.Errorf("%s: line %d has a missing key value in column %q", path, row.line, key[k])
		}
		if p.columns == nil {
			parts[k] = strings.TrimSpace(raw)
		} else if value, ok := p.normalized(col, row, idx, raw); ok {
			parts[k] = "\x01" + value
		} else {
			// Keep literal fallback text disjoint from normalized identities.
			parts[k] = "\x00" + raw
		}
	}
	return compositeKey(parts), nil
}

func (p comparePolicy) reportKey(key, header []string, row dataRow) map[string]string {
	values := make(map[string]string, len(key))
	for _, name := range key {
		values[name] = p.displayKeyPart(p.reportValue(name, header, row))
	}
	return values
}

func (p comparePolicy) reportValue(column string, header []string, row dataRow) string {
	pos, ok := columnIndex(header, column)
	if !ok || pos >= len(row.values) {
		return ""
	}
	return reportCompareValue(p.columns[column], row, pos, row.values[pos])
}

func reportCompareValue(col Column, row dataRow, pos int, value string) string {
	if col.Type == "number" || col.Type == "integer" {
		if raw, ok := storedCompareNumber(row, pos); ok {
			return raw
		}
	}
	return value
}

func storedCompareNumber(row dataRow, pos int) (string, bool) {
	if row.sheet == nil {
		return "", false
	}
	n, ok := row.sheet.numbers[cellPos{row: row.index, col: pos}]
	return n, ok
}

func (p comparePolicy) displayKeyPart(raw string) string {
	if p.columns == nil {
		return strings.TrimSpace(raw)
	}
	return raw
}

func (p comparePolicy) duplicateKey(path string, key []string, positions []int, row dataRow, first int) error {
	items := make([]string, len(key))
	for i, name := range key {
		pos := positions[i]
		items[i] = name + "=" + p.displayKeyPart(reportCompareValue(p.columns[name], row, pos, row.values[pos]))
	}
	return fmt.Errorf("%s: key %s appears more than once (lines %d and %d)",
		path, strings.Join(items, ", "), first, row.line)
}
