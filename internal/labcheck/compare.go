package labcheck

import (
	"fmt"
	"sort"
	"strings"
)

// CompareMode controls whether cells and keys are compared as text or by schema type.
type CompareMode string

const (
	CompareRaw        CompareMode = "raw"
	CompareNormalized CompareMode = "normalized"
)

// ParseCompareMode accepts the two explicit comparison modes.
func ParseCompareMode(value string) (CompareMode, error) {
	mode := CompareMode(value)
	if mode != CompareRaw && mode != CompareNormalized {
		return "", fmt.Errorf("unknown comparison mode %q, use raw or normalized", value)
	}
	return mode, nil
}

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
	Mode           CompareMode  `json:"mode,omitempty"`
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
	return compareFiles(oldPath, newPath, schema, key, sheet, "")
}

// CompareFilesWithMode compares in an explicit mode and records it in the result.
func CompareFilesWithMode(oldPath, newPath string, schema *Schema, key []string, sheet string, mode CompareMode) (*Comparison, error) {
	if _, err := ParseCompareMode(string(mode)); err != nil {
		return nil, err
	}
	return compareFiles(oldPath, newPath, schema, key, sheet, mode)
}

func compareFiles(oldPath, newPath string, schema *Schema, key []string, sheet string, mode CompareMode) (*Comparison, error) {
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
	indexed, err := readCompareTable(indexedPath, schema, sheet, mode)
	if err != nil {
		if indexNew {
			return nil, drainCompareRows(stream, err)
		}
		return nil, err
	}
	if !indexNew {
		if newXLSX {
			var t *table
			t, err = readCompareTable(streamPath, schema, sheet, mode)
			if err == nil {
				stream = tableRows(t)
			}
		} else {
			stream, err = openCSVRows(streamPath, schema.Delimiter)
		}
		if err != nil {
			return nil, err
		}
		defer stream.close()
	}

	keyColumns, err := resolveCompareKey(schema, key)
	if err != nil {
		return nil, drainCompareRows(stream, err)
	}
	policy := newComparePolicy(schema, mode)
	index, err := indexCompareRows(indexed, keyColumns, indexedPath, policy)
	if err != nil {
		if !indexNew {
			return nil, drainCompareRows(stream, err)
		}
		// The old CSV's parse and key errors both outrank the new XLSX's key error.
		if oldErr := scanCompareRows(stream, keyColumns, streamPath, policy, nil); oldErr != nil {
			return nil, oldErr
		}
		return nil, err
	}
	cmp, err := compareIndexedRows(oldPath, newPath, policy, keyColumns, indexed, index, stream, indexNew)
	if err != nil {
		return nil, err
	}
	cmp.Mode = mode
	return cmp, nil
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

func compareIndexedRows(oldPath, newPath string, policy comparePolicy, key []string, indexed *table, index map[string]int, stream *rowSource, indexNew bool) (*Comparison, error) {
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
	err := scanCompareRows(stream, key, streamPath, policy, func(row dataRow, joined string) {
		i, ok := index[joined]
		if !ok {
			*streamOnly = append(*streamOnly, compareRowDiff(cmp.Columns, stream.header, key, row, policy))
			return
		}
		matched[i] = true
		oldRow, newRow := tableCompareRow(indexed, i), row
		if indexNew {
			oldRow, newRow = newRow, oldRow
		}
		var changes []CellChange
		for _, column := range cmp.Columns {
			oldValue := compareCell(oldHeader, oldRow.values, column)
			newValue := compareCell(newHeader, newRow.values, column)
			changed := oldValue != newValue
			if policy.columns != nil {
				changed = !policy.equal(column, oldHeader, newHeader, oldRow, newRow, oldValue, newValue)
			}
			if changed {
				if policy.columns != nil {
					oldValue = policy.reportValue(column, oldHeader, oldRow)
					newValue = policy.reportValue(column, newHeader, newRow)
				}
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
			Key:     policy.reportKey(key, oldHeader, oldRow),
			Changes: changes,
		})
	})
	if err != nil {
		return nil, err
	}
	for i := range indexed.rows {
		if !matched[i] {
			row := tableCompareRow(indexed, i)
			*indexedOnly = append(*indexedOnly, compareRowDiff(cmp.Columns, indexed.header, key, row, policy))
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

func tableCompareRow(t *table, i int) dataRow {
	return dataRow{values: t.rows[i], line: t.lineAt(i), sheet: t, index: i}
}

func compareCell(header, row []string, column string) string {
	idx, ok := columnIndex(header, column)
	if !ok || idx >= len(row) {
		return ""
	}
	return row[idx]
}

func compareRowDiff(columns, header, key []string, row dataRow, policy comparePolicy) RowDiff {
	values := make(map[string]string, len(columns))
	for _, column := range columns {
		values[column] = policy.reportValue(column, header, row)
	}
	return RowDiff{Line: row.line, Key: policy.reportKey(key, header, row), Values: values}
}

func readCompareTable(path string, schema *Schema, sheet string, mode CompareMode) (*table, error) {
	if isXLSXPath(path) {
		return readXLSXTable(path, sheet, schema.Decimal, mode == CompareNormalized)
	}
	return readCSV(path, schema.Delimiter)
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

func indexCompareRows(t *table, key []string, path string, policy comparePolicy) (map[string]int, error) {
	positions, err := compareKeyPositions(t.header, key, path)
	if err != nil {
		return nil, err
	}
	index := make(map[string]int, len(t.rows))
	parts := make([]string, len(key))
	for r := range t.rows {
		row := tableCompareRow(t, r)
		joined, err := policy.rowKey(row, key, positions, parts, path)
		if err != nil {
			return nil, err
		}
		if first, dup := index[joined]; dup {
			return nil, policy.duplicateKey(path, key, positions, row, t.lineAt(first))
		}
		index[joined] = r
	}
	return index, nil
}

// scanCompareRows lends visit the row only for the call.
func scanCompareRows(source *rowSource, key []string, path string, policy comparePolicy, visit func(dataRow, string)) error {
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
		joined, keyErr = policy.rowKey(row, key, positions, parts, path)
		if keyErr != nil {
			continue
		}
		if first, dup := seen[joined]; dup {
			keyErr = policy.duplicateKey(path, key, positions, row, first)
			continue
		}
		seen[joined] = row.line
		if visit != nil {
			visit(row, joined)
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
