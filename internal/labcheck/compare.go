package labcheck

import (
	"fmt"
	"sort"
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
	oldXLSX, newXLSX := isXLSXPath(oldPath), isXLSXPath(newPath)
	if sheet != "" && !oldXLSX && !newXLSX {
		return nil, fmt.Errorf("sheet selection is only supported for XLSX files")
	}

	// Index old by default, but in mixed comparisons always stream the CSV.
	indexNew := !oldXLSX && newXLSX
	indexedPath, streamPath := oldPath, newPath
	var stream *rowSource
	var err error
	if indexNew {
		indexedPath, streamPath = newPath, oldPath
		stream, err = openCSVRows(streamPath, schema.Delimiter)
		if err != nil {
			return nil, err
		}
		defer stream.close()
	}
	indexed, err := readCompareTable(indexedPath, schema, sheet)
	if err != nil {
		if indexNew {
			return nil, drainCompareRows(stream, err)
		}
		return nil, err
	}
	if !indexNew {
		streamSheet := sheet
		if !newXLSX {
			streamSheet = ""
		}
		stream, err = openRowSource(streamPath, schema.Delimiter, schema.Decimal, streamSheet)
		if err != nil {
			return nil, err
		}
		defer stream.close()
	}

	keyColumns, err := resolveCompareKey(schema, key)
	if err != nil {
		return nil, drainCompareRows(stream, err)
	}
	index, err := indexCompareRows(indexed, keyColumns, indexedPath, schema)
	if err != nil {
		if !indexNew {
			return nil, drainCompareRows(stream, err)
		}
		// The old CSV's parse and key errors both outrank the new XLSX's key error.
		if oldErr := scanCompareRows(stream, keyColumns, streamPath, schema, nil); oldErr != nil {
			return nil, oldErr
		}
		return nil, err
	}
	return compareIndexedRows(oldPath, newPath, schema, keyColumns, indexed, index, stream, indexNew)
}

// drainCompareRows preserves read error precedence without retaining rows.
func drainCompareRows(source *rowSource, fallback error) error {
	for _, err := range source.rows {
		if err != nil {
			return err
		}
	}
	return fallback
}

func compareIndexedRows(oldPath, newPath string, schema *Schema, key []string, indexed *table, index map[string]int, stream *rowSource, indexNew bool) (*Comparison, error) {
	oldHeader, newHeader := indexed.header, stream.header
	streamPath := newPath
	if indexNew {
		oldHeader, newHeader = newHeader, oldHeader
		streamPath = oldPath
	}
	cmp := &Comparison{
		OldFile:        oldPath,
		NewFile:        newPath,
		Key:            key,
		Columns:        unionColumns(oldHeader, newHeader),
		AddedColumns:   columnsOnlyIn(newHeader, oldHeader),
		RemovedColumns: columnsOnlyIn(oldHeader, newHeader),
		Added:          make([]RowDiff, 0),
		Removed:        make([]RowDiff, 0),
		Changed:        make([]ChangedRow, 0),
	}
	indexedOnly, streamOnly := &cmp.Removed, &cmp.Added
	if indexNew {
		indexedOnly, streamOnly = streamOnly, indexedOnly
	}

	matched := make([]bool, len(indexed.rows))
	err := scanCompareRows(stream, key, streamPath, schema, func(row dataRow, joined string, parts []string) {
		i, ok := index[joined]
		if !ok {
			*streamOnly = append(*streamOnly, compareRowDiff(cmp.Columns, stream.header, key, row))
			return
		}
		matched[i] = true
		oldRow, newRow := dataRow{values: indexed.rows[i], line: indexed.lineAt(i)}, row
		if indexNew {
			oldRow, newRow = newRow, oldRow
		}
		var changes []CellChange
		for _, column := range cmp.Columns {
			oldValue := compareCell(oldHeader, oldRow.values, column)
			newValue := compareCell(newHeader, newRow.values, column)
			if oldValue != newValue {
				changes = append(changes, CellChange{Column: column, Old: oldValue, New: newValue})
			}
		}
		if len(changes) == 0 {
			cmp.Unchanged++
			return
		}
		cmp.Changed = append(cmp.Changed, ChangedRow{
			OldLine: oldRow.line,
			NewLine: newRow.line,
			Key:     keyMap(key, parts),
			Changes: changes,
		})
	})
	if err != nil {
		return nil, err
	}
	for i, values := range indexed.rows {
		if !matched[i] {
			row := dataRow{values: values, line: indexed.lineAt(i)}
			*indexedOnly = append(*indexedOnly, compareRowDiff(cmp.Columns, indexed.header, key, row))
		}
	}
	if !indexNew {
		// Changes were collected in new-file order, but are reported in old-file order.
		sort.Slice(cmp.Changed, func(i, j int) bool { return cmp.Changed[i].OldLine < cmp.Changed[j].OldLine })
	}
	cmp.OldRows = cmp.Unchanged + len(cmp.Changed) + len(cmp.Removed)
	cmp.NewRows = cmp.Unchanged + len(cmp.Changed) + len(cmp.Added)
	return cmp, nil
}

func compareCell(header, row []string, column string) string {
	idx, ok := columnIndex(header, column)
	if !ok || idx >= len(row) {
		return ""
	}
	return row[idx]
}

func compareRowDiff(columns, header, key []string, row dataRow) RowDiff {
	values := make(map[string]string, len(columns))
	for _, column := range columns {
		values[column] = compareCell(header, row.values, column)
	}
	keys := make(map[string]string, len(key))
	for _, name := range key {
		keys[name] = strings.TrimSpace(values[name])
	}
	return RowDiff{Line: row.line, Key: keys, Values: values}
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
	positions, err := compareKeyPositions(t.header, key, path)
	if err != nil {
		return nil, err
	}
	index := make(map[string]int, len(t.rows))
	parts := make([]string, len(key))
	for r, row := range t.rows {
		line := t.lineAt(r)
		joined, err := compareRowKey(row, line, key, positions, parts, path, schema)
		if err != nil {
			return nil, err
		}
		if first, dup := index[joined]; dup {
			return nil, duplicateCompareKey(path, key, parts, t.lineAt(first), line)
		}
		index[joined] = r
	}
	return index, nil
}

// scanCompareRows lends visit the row and key-part slices only for the call.
func scanCompareRows(source *rowSource, key []string, path string, schema *Schema, visit func(dataRow, string, []string)) error {
	positions, keyErr := compareKeyPositions(source.header, key, path)
	parts := make([]string, len(key))
	seen := make(map[string]int)
	for row, err := range source.rows {
		if err != nil {
			return err
		}
		// A later parse error outranks the first key error.
		if keyErr != nil {
			continue
		}
		var joined string
		joined, keyErr = compareRowKey(row.values, row.line, key, positions, parts, path, schema)
		if keyErr != nil {
			continue
		}
		if first, dup := seen[joined]; dup {
			keyErr = duplicateCompareKey(path, key, parts, first, row.line)
			continue
		}
		seen[joined] = row.line
		if visit != nil {
			visit(row, joined, parts)
		}
	}
	return keyErr
}

func compareKeyPositions(header, key []string, path string) ([]int, error) {
	positions := make([]int, len(key))
	for k, name := range key {
		idx, ok := columnIndex(header, name)
		if !ok {
			return nil, fmt.Errorf("%s: key column %q is not in the file", path, name)
		}
		positions[k] = idx
	}
	return positions, nil
}

func compareRowKey(row []string, line int, key []string, positions []int, parts []string, path string, schema *Schema) (string, error) {
	for k, idx := range positions {
		if idx >= len(row) || schema.isMissing(row[idx]) {
			return "", fmt.Errorf("%s: line %d has a missing key value in column %q", path, line, key[k])
		}
		parts[k] = strings.TrimSpace(row[idx])
	}
	return compositeKey(parts), nil
}

func duplicateCompareKey(path string, key, parts []string, first, line int) error {
	return fmt.Errorf("%s: key %s appears more than once (lines %d and %d)",
		path, formatKeyParts(key, parts), first, line)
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
