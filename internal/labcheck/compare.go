package labcheck

import (
	"fmt"
	"strings"
)

// Comparison shows what changed between two versions of the same dataset.
// Rows are matched by a key derived from the schema or chosen explicitly.
type Comparison struct {
	OldFile        string       `json:"old_file"`
	NewFile        string       `json:"new_file"`
	Key            []string     `json:"key"`
	Columns        []string     `json:"columns"`
	AddedColumns   []string     `json:"added_columns,omitempty"`
	RemovedColumns []string     `json:"removed_columns,omitempty"`
	OldRows        int          `json:"old_rows"`
	NewRows        int          `json:"new_rows"`
	Unchanged      int          `json:"unchanged"`
	Added          []RowDiff    `json:"added"`
	Removed        []RowDiff    `json:"removed"`
	Changed        []ChangedRow `json:"changed"`
}

type RowDiff struct {
	Line   int               `json:"line"`
	Key    map[string]string `json:"key"`
	Values map[string]string `json:"values"`
}

type ChangedRow struct {
	OldLine int               `json:"old_line"`
	NewLine int               `json:"new_line"`
	Key     map[string]string `json:"key"`
	Changes []CellChange      `json:"changes"`
}

type CellChange struct {
	Column string `json:"column"`
	Old    string `json:"old"`
	New    string `json:"new"`
}

// HasChanges reports whether the two versions differ in rows or columns.
func (c *Comparison) HasChanges() bool {
	return len(c.Changed) > 0 || len(c.Added) > 0 || len(c.Removed) > 0 ||
		len(c.AddedColumns) > 0 || len(c.RemovedColumns) > 0
}

// CompareFiles matches rows of oldPath and newPath by key and reports the
// differences. When key is empty it is inferred from the schema: the single
// unique column, otherwise the first composite unique key.
func CompareFiles(oldPath, newPath string, schema *Schema, key []string, sheet string) (*Comparison, error) {
	if sheet != "" && !isXLSXPath(oldPath) && !isXLSXPath(newPath) {
		return nil, fmt.Errorf("sheet selection is only supported for XLSX files")
	}
	oldTable, err := readCompareTable(oldPath, schema, sheet)
	if err != nil {
		return nil, err
	}
	newTable, err := readCompareTable(newPath, schema, sheet)
	if err != nil {
		return nil, err
	}
	keyColumns, err := resolveCompareKey(schema, key)
	if err != nil {
		return nil, err
	}
	oldIndex, err := indexCompareRows(oldTable, keyColumns, oldPath, schema)
	if err != nil {
		return nil, err
	}
	newIndex, err := indexCompareRows(newTable, keyColumns, newPath, schema)
	if err != nil {
		return nil, err
	}

	cmp := &Comparison{
		OldFile:        oldPath,
		NewFile:        newPath,
		Key:            keyColumns,
		Columns:        unionColumns(oldTable.header, newTable.header),
		AddedColumns:   columnsOnlyIn(newTable.header, oldTable.header),
		RemovedColumns: columnsOnlyIn(oldTable.header, newTable.header),
		OldRows:        len(oldTable.rows),
		NewRows:        len(newTable.rows),
		Added:          make([]RowDiff, 0),
		Removed:        make([]RowDiff, 0),
		Changed:        make([]ChangedRow, 0),
	}

	cell := func(t *table, row []string, column string) string {
		idx, ok := columnIndex(t.header, column)
		if !ok || idx >= len(row) {
			return ""
		}
		return row[idx]
	}
	rowValues := func(t *table, row []string) map[string]string {
		values := make(map[string]string, len(cmp.Columns))
		for _, column := range cmp.Columns {
			values[column] = cell(t, row, column)
		}
		return values
	}

	for r, row := range oldTable.rows {
		parts := rowKeyParts(oldTable, row, keyColumns)
		joined := compositeKey(parts)
		newRowIdx, ok := newIndex[joined]
		if !ok {
			cmp.Removed = append(cmp.Removed, RowDiff{
				Line:   oldTable.lineAt(r),
				Key:    keyMap(keyColumns, parts),
				Values: rowValues(oldTable, row),
			})
			continue
		}
		newRow := newTable.rows[newRowIdx]
		var changes []CellChange
		for _, column := range cmp.Columns {
			oldValue := cell(oldTable, row, column)
			newValue := cell(newTable, newRow, column)
			if oldValue != newValue {
				changes = append(changes, CellChange{Column: column, Old: oldValue, New: newValue})
			}
		}
		if len(changes) == 0 {
			cmp.Unchanged++
			continue
		}
		cmp.Changed = append(cmp.Changed, ChangedRow{
			OldLine: oldTable.lineAt(r),
			NewLine: newTable.lineAt(newRowIdx),
			Key:     keyMap(keyColumns, parts),
			Changes: changes,
		})
	}

	for r, row := range newTable.rows {
		parts := rowKeyParts(newTable, row, keyColumns)
		joined := compositeKey(parts)
		if _, ok := oldIndex[joined]; ok {
			continue
		}
		cmp.Added = append(cmp.Added, RowDiff{
			Line:   newTable.lineAt(r),
			Key:    keyMap(keyColumns, parts),
			Values: rowValues(newTable, row),
		})
	}
	return cmp, nil
}

func readCompareTable(path string, schema *Schema, sheet string) (*table, error) {
	if !isXLSXPath(path) {
		sheet = ""
	}
	return readTable(path, schema.Delimiter, schema.Decimal, sheet)
}

func resolveCompareKey(schema *Schema, explicit []string) ([]string, error) {
	if len(explicit) > 0 {
		key := make([]string, 0, len(explicit))
		for _, name := range explicit {
			if name = strings.TrimSpace(name); name != "" {
				key = append(key, name)
			}
		}
		if len(key) == 0 {
			return nil, fmt.Errorf("comparison key is empty")
		}
		return key, nil
	}
	var unique []string
	for _, col := range schema.Columns {
		if col.Unique {
			unique = append(unique, col.Name)
		}
	}
	if len(unique) == 1 {
		return unique, nil
	}
	if len(schema.UniqueKeys) > 0 && len(schema.UniqueKeys[0]) > 0 {
		return schema.UniqueKeys[0], nil
	}
	return nil, fmt.Errorf("cannot infer a comparison key from the schema; pass --key <column[,column...]>")
}

func indexCompareRows(t *table, key []string, path string, schema *Schema) (map[string]int, error) {
	positions := make(map[string]int, len(key))
	for _, name := range key {
		idx, ok := columnIndex(t.header, name)
		if !ok {
			return nil, fmt.Errorf("%s: key column %q is not in the file", path, name)
		}
		positions[name] = idx
	}
	lines := make(map[string]int, len(t.rows))
	index := make(map[string]int, len(t.rows))
	for r, row := range t.rows {
		line := t.lineAt(r)
		parts := make([]string, len(key))
		for k, name := range key {
			idx := positions[name]
			if idx >= len(row) || schema.isMissing(row[idx]) {
				return nil, fmt.Errorf("%s: line %d has a missing key value in column %q", path, line, name)
			}
			parts[k] = strings.TrimSpace(row[idx])
		}
		joined := compositeKey(parts)
		if first, dup := lines[joined]; dup {
			return nil, fmt.Errorf("%s: key %s appears more than once (lines %d and %d)",
				path, formatKeyParts(key, parts), first, line)
		}
		lines[joined] = line
		index[joined] = r
	}
	return index, nil
}

func rowKeyParts(t *table, row []string, key []string) []string {
	parts := make([]string, len(key))
	for i, name := range key {
		idx, ok := columnIndex(t.header, name)
		if ok && idx < len(row) {
			parts[i] = strings.TrimSpace(row[idx])
		}
	}
	return parts
}

func keyMap(key, parts []string) map[string]string {
	m := make(map[string]string, len(key))
	for i := range key {
		m[key[i]] = parts[i]
	}
	return m
}

func formatKeyParts(key, parts []string) string {
	items := make([]string, len(key))
	for i := range key {
		items[i] = key[i] + "=" + parts[i]
	}
	return strings.Join(items, ", ")
}

func columnIndex(header []string, name string) (int, bool) {
	for i, column := range header {
		if column == name {
			return i, true
		}
	}
	return 0, false
}

func unionColumns(oldHeader, newHeader []string) []string {
	seen := make(map[string]bool, len(oldHeader)+len(newHeader))
	columns := make([]string, 0, len(oldHeader)+len(newHeader))
	for _, header := range [][]string{oldHeader, newHeader} {
		for _, name := range header {
			if !seen[name] {
				seen[name] = true
				columns = append(columns, name)
			}
		}
	}
	return columns
}

func columnsOnlyIn(header, other []string) []string {
	seen := make(map[string]bool, len(other))
	for _, name := range other {
		seen[name] = true
	}
	var columns []string
	for _, name := range header {
		if !seen[name] && !contains(columns, name) {
			columns = append(columns, name)
		}
	}
	return columns
}
