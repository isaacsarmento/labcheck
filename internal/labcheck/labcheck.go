// Package labcheck reads research spreadsheets (CSV and XLSX), profiles their
// columns and validates rows against a declarative schema.
package labcheck

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Schema describes what a valid spreadsheet looks like.
// It can be written in JSON or YAML with the same fields.
type Schema struct {
	Delimiter       string           `json:"delimiter,omitempty" yaml:"delimiter,omitempty"` // ",", ";", "\t" or "" for auto-detect
	Decimal         string           `json:"decimal,omitempty" yaml:"decimal,omitempty"`     // "." (default) or "," for Brazilian files
	MissingValues   []string         `json:"missing_values,omitempty" yaml:"missing_values,omitempty"`
	Columns         []Column         `json:"columns" yaml:"columns"`
	UniqueKeys      [][]string       `json:"unique_keys,omitempty" yaml:"unique_keys,omitempty"` // composite keys, e.g. [["sample_id", "replicate"]]
	CrossFieldRules []CrossFieldRule `json:"cross_field_rules,omitempty" yaml:"cross_field_rules,omitempty"`
}

type CrossFieldRule struct {
	Name     string `json:"name,omitempty" yaml:"name,omitempty"`
	Left     string `json:"left" yaml:"left"`
	Operator string `json:"operator" yaml:"operator"`
	Right    string `json:"right" yaml:"right"`
}

type Column struct {
	Name     string   `json:"name" yaml:"name"`
	Type     string   `json:"type" yaml:"type"` // string, number, integer, date or boolean
	Required bool     `json:"required,omitempty" yaml:"required,omitempty"`
	Unique   bool     `json:"unique,omitempty" yaml:"unique,omitempty"`
	Min      *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max      *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	Allowed  []string `json:"allowed,omitempty" yaml:"allowed,omitempty"`
	Pattern  string   `json:"pattern,omitempty" yaml:"pattern,omitempty"` // regular expression the value must match
	Formats  []string `json:"formats,omitempty" yaml:"formats,omitempty"` // Go date layouts, e.g. "2006-01-02", "02/01/2006"
}

type Issue struct {
	Severity string `json:"severity"` // "error" or "warning"
	Rule     string `json:"rule"`
	Line     int    `json:"line"` // line where the record starts, header is line 1
	Column   string `json:"column,omitempty"`
	Value    string `json:"value,omitempty"`
	Message  string `json:"message"`
}

type Result struct {
	File        string  `json:"file"`
	Rows        int     `json:"rows"`
	Columns     int     `json:"columns"`
	Errors      int     `json:"errors"`
	Warnings    int     `json:"warnings"`
	Conformance float64 `json:"conformance_percent"` // rows without errors, in percent
	Issues      []Issue `json:"issues"`
}

func LoadSchema(path string) (*Schema, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var schema Schema
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".yaml", ".yml":
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&schema); err != nil {
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			if err == nil {
				return nil, fmt.Errorf("invalid YAML: multiple documents are not supported")
			}
			return nil, fmt.Errorf("invalid YAML: %w", err)
		}
	default:
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&schema); err != nil {
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			if err == nil {
				return nil, fmt.Errorf("invalid JSON: multiple values are not supported")
			}
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
	}
	if err := validateSchema(&schema); err != nil {
		return nil, err
	}
	return &schema, nil
}

func validateSchema(schema *Schema) error {
	if len(schema.Columns) == 0 {
		return fmt.Errorf("schema has no columns")
	}
	switch schema.Delimiter {
	case "", ",", ";", "\t", "tab":
	default:
		return fmt.Errorf("unsupported delimiter %q, use \",\", \";\" or \"\\t\"", schema.Delimiter)
	}
	switch schema.Decimal {
	case "", ".", ",":
	default:
		return fmt.Errorf("unsupported decimal separator %q, use \".\" or \",\"", schema.Decimal)
	}
	columnTypes := make(map[string]string, len(schema.Columns))
	for _, col := range schema.Columns {
		if col.Name == "" {
			return fmt.Errorf("column name is empty")
		}
		if _, ok := columnTypes[col.Name]; ok {
			return fmt.Errorf("column %q is declared more than once", col.Name)
		}
		switch col.Type {
		case "string", "number", "integer", "date", "boolean", "":
		default:
			return fmt.Errorf("column %q has unknown type %q", col.Name, col.Type)
		}
		if col.Min != nil && (math.IsNaN(*col.Min) || math.IsInf(*col.Min, 0)) {
			return fmt.Errorf("column %q has a non-finite min value", col.Name)
		}
		if col.Max != nil && (math.IsNaN(*col.Max) || math.IsInf(*col.Max, 0)) {
			return fmt.Errorf("column %q has a non-finite max value", col.Name)
		}
		if col.Min != nil && col.Max != nil && *col.Min > *col.Max {
			return fmt.Errorf("column %q has min %g greater than max %g", col.Name, *col.Min, *col.Max)
		}
		if col.Pattern != "" {
			if _, err := regexp.Compile(col.Pattern); err != nil {
				return fmt.Errorf("column %q has invalid pattern: %w", col.Name, err)
			}
		}
		columnTypes[col.Name] = col.Type
	}
	for i, key := range schema.UniqueKeys {
		if len(key) == 0 {
			return fmt.Errorf("unique key %d has no columns", i+1)
		}
		for _, name := range key {
			if _, ok := columnTypes[name]; !ok {
				return fmt.Errorf("unique key %d references unknown column %q", i+1, name)
			}
		}
	}
	for i, rule := range schema.CrossFieldRules {
		if rule.Left == "" || rule.Right == "" {
			return fmt.Errorf("cross-field rule %d must set left and right columns", i+1)
		}
		leftType, ok := columnTypes[rule.Left]
		if !ok {
			return fmt.Errorf("cross-field rule %d references unknown column %q", i+1, rule.Left)
		}
		rightType, ok := columnTypes[rule.Right]
		if !ok {
			return fmt.Errorf("cross-field rule %d references unknown column %q", i+1, rule.Right)
		}
		switch rule.Operator {
		case ">", ">=", "<", "<=", "==", "!=":
		default:
			return fmt.Errorf("cross-field rule %d has unknown operator %q", i+1, rule.Operator)
		}
		leftKind := comparisonKind(leftType)
		if leftKind == "" {
			return fmt.Errorf("cross-field rule %d needs date or numeric columns, column %q is %q", i+1, rule.Left, leftType)
		}
		if leftKind != comparisonKind(rightType) {
			return fmt.Errorf("cross-field rule %d compares incompatible column types %q and %q", i+1, leftType, rightType)
		}
	}
	return nil
}

func comparisonKind(columnType string) string {
	switch columnType {
	case "number", "integer":
		return "number"
	case "date":
		return "date"
	}
	return ""
}

// table is a parsed input file: the header plus data rows. It is shared by
// the CSV and XLSX readers. lines holds the line reported for each data row:
// the physical line where a CSV record starts, or the sheet row for XLSX.
// dates records cells read from XLSX date metadata so format rules do not
// re-parse their canonical ISO representation.
type table struct {
	header []string
	rows   [][]string
	lines  []int
	dates  map[cellPos]cellDate
}

// lineAt returns the reported line for data row r. For CSV records that is the
// physical line that opens the record, so a quoted field with embedded
// newlines belongs to its first line. For XLSX it is the sheet row.
func (t *table) lineAt(r int) int {
	return t.lines[r]
}

func readTable(path, delimiter, decimal, sheet string) (*table, error) {
	if isXLSXPath(path) {
		return readXLSX(path, sheet, decimal)
	}
	if sheet != "" {
		return nil, fmt.Errorf("sheet selection is only supported for XLSX files")
	}
	return readCSV(path, delimiter)
}

func readCSV(path, delimiter string) (*table, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	if line := firstInvalidUTF8Line(raw); line > 0 {
		return nil, fmt.Errorf("%s is not valid UTF-8 (first invalid byte on line %d); save it as \"CSV UTF-8\" and try again", path, line)
	}
	text := strings.TrimPrefix(string(raw), "\ufeff") // Excel BOM

	reader := newCSVReader(text, sniffDelimiter(text, delimiter))

	var records [][]string
	var lines []int
	for {
		record, readErr := reader.Read()
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("cannot parse CSV: %w", readErr)
		}
		line, _ := reader.FieldPos(0)
		records = append(records, record)
		lines = append(lines, line)
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("file is empty")
	}

	header := make([]string, len(records[0]))
	for i, name := range records[0] {
		header[i] = strings.TrimSpace(name)
	}
	return &table{header: header, rows: records[1:], lines: lines[1:]}, nil
}

func firstInvalidUTF8Line(data []byte) int {
	if utf8.Valid(data) {
		return 0
	}
	line := 1
	for i := 0; i < len(data); {
		if data[i] == '\n' {
			line++
			i++
			continue
		}
		if data[i] < utf8.RuneSelf {
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && size == 1 {
			return line
		}
		i += size
	}
	return 0
}

func newCSVReader(text string, delimiter rune) *csv.Reader {
	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = delimiter
	reader.FieldsPerRecord = -1 // ragged rows are a finding, not a crash
	reader.TrimLeadingSpace = true
	return reader
}

func sniffDelimiter(text, configured string) rune {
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
		reader := newCSVReader(text, candidate)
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

func (s *Schema) isMissing(value string) bool {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case "", "na", "n/a", "null", "nil", "-":
		return true
	}
	for _, extra := range s.MissingValues {
		if v == strings.ToLower(strings.TrimSpace(extra)) {
			return true
		}
	}
	return false
}

// parseNumber accepts plain numbers, decimal commas like "24,5" and Brazilian
// thousands separators like "1.234,56". A dot is only accepted as a thousands
// separator when it forms valid groups: 1 to 3 leading digits without a leading
// zero, then groups of exactly 3. An explicit decimal "." rejects commas, while
// the default (empty) accepts both dot-decimal and comma-decimal values.
func (s *Schema) parseNumber(value string) (float64, error) {
	v := strings.ReplaceAll(strings.TrimSpace(value), " ", "")
	if v == "" {
		return 0, fmt.Errorf("invalid number %q", value)
	}
	var normalized string
	var err error
	switch s.Decimal {
	case ",":
		normalized, err = normalizeCommaDecimal(v)
	case ".":
		if strings.Contains(v, ",") {
			return 0, fmt.Errorf("invalid number %q", value)
		}
		normalized = v
	default:
		normalized, err = normalizeAutoDecimal(v)
	}
	if err != nil {
		return 0, fmt.Errorf("invalid number %q", value)
	}
	n, err := strconv.ParseFloat(normalized, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("invalid number %q", value)
	}
	return n, nil
}

func normalizeCommaDecimal(v string) (string, error) {
	sign := ""
	if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		sign, v = v[:1], v[1:]
	}
	parts := strings.Split(v, ",")
	if len(parts) > 2 {
		return "", fmt.Errorf("too many decimal separators")
	}
	intPart := parts[0]
	fracPart := ""
	hasFraction := len(parts) == 2
	if hasFraction {
		fracPart = parts[1]
		if fracPart == "" || !allDigits(fracPart) {
			return "", fmt.Errorf("invalid decimal digits")
		}
	}
	digits, err := normalizeIntegerPart(intPart)
	if err != nil {
		return "", err
	}
	if hasFraction {
		return sign + digits + "." + fracPart, nil
	}
	return sign + digits, nil
}

func normalizeIntegerPart(part string) (string, error) {
	if part == "" {
		return "", fmt.Errorf("missing integer part")
	}
	if strings.Contains(part, ".") {
		if !validThousandsGrouping(part) {
			return "", fmt.Errorf("invalid thousands grouping")
		}
		return strings.ReplaceAll(part, ".", ""), nil
	}
	if !allDigits(part) {
		return "", fmt.Errorf("invalid integer digits")
	}
	return part, nil
}

func normalizeAutoDecimal(v string) (string, error) {
	comma := strings.LastIndex(v, ",")
	if comma < 0 {
		return v, nil
	}
	if strings.Count(v, ",") > 1 {
		return "", fmt.Errorf("too many decimal separators")
	}
	if dot := strings.LastIndex(v, "."); dot > comma {
		return "", fmt.Errorf("invalid decimal separator order")
	}
	return normalizeCommaDecimal(v)
}

func validThousandsGrouping(part string) bool {
	groups := strings.Split(part, ".")
	if len(groups) < 2 {
		return false
	}
	first := groups[0]
	if len(first) < 1 || len(first) > 3 || first[0] == '0' || !allDigits(first) {
		return false
	}
	for _, group := range groups[1:] {
		if len(group) != 3 || !allDigits(group) {
			return false
		}
	}
	return true
}

func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func parseDate(value string, formats []string) error {
	_, err := parseDateValue(value, formats)
	return err
}

func parseDateValue(value string, formats []string) (time.Time, error) {
	if len(formats) == 0 {
		formats = []string{"2006-01-02", "02/01/2006", "02/01/2006 15:04:05", "2006-01-02 15:04:05", time.RFC3339}
	}
	for _, layout := range formats {
		if t, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("no layout matches")
}

func compareValues(operator string, cmp int) bool {
	switch operator {
	case ">":
		return cmp > 0
	case ">=":
		return cmp >= 0
	case "<":
		return cmp < 0
	case "<=":
		return cmp <= 0
	case "==":
		return cmp == 0
	case "!=":
		return cmp != 0
	}
	return false
}

func compareRuleValues(schema *Schema, leftCol, rightCol Column, leftValue, rightValue string, leftDate, rightDate *cellDate) (int, bool) {
	switch comparisonKind(leftCol.Type) {
	case "number":
		left, err := schema.parseNumber(leftValue)
		if err != nil {
			return 0, false
		}
		right, err := schema.parseNumber(rightValue)
		if err != nil {
			return 0, false
		}
		switch {
		case left < right:
			return -1, true
		case left > right:
			return 1, true
		default:
			return 0, true
		}
	case "date":
		left, err := ruleDateValue(leftValue, leftCol.Formats, leftDate)
		if err != nil {
			return 0, false
		}
		right, err := ruleDateValue(rightValue, rightCol.Formats, rightDate)
		if err != nil {
			return 0, false
		}
		switch {
		case left.Before(right):
			return -1, true
		case left.After(right):
			return 1, true
		default:
			return 0, true
		}
	}
	return 0, false
}

func ruleDateValue(value string, formats []string, typed *cellDate) (time.Time, error) {
	if typed != nil {
		return typed.value, nil
	}
	return parseDateValue(value, formats)
}

func parseBool(value string) error {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "false", "sim", "não", "nao", "1", "0", "yes", "no":
		return nil
	}
	return fmt.Errorf("not a boolean")
}

// CheckFile validates one CSV or XLSX file against the schema.
func CheckFile(path string, schema *Schema) (*Result, error) {
	return CheckFileSheet(path, schema, "")
}

// CheckFileSheet validates a file and selects an XLSX sheet when given.
func CheckFileSheet(path string, schema *Schema, sheet string) (*Result, error) {
	t, err := readTable(path, schema.Delimiter, schema.Decimal, sheet)
	if err != nil {
		return nil, err
	}

	result := &Result{File: path, Rows: len(t.rows), Columns: len(t.header)}
	add := func(severity, rule string, line int, column, value, message string) {
		result.Issues = append(result.Issues, Issue{
			Severity: severity, Rule: rule, Line: line,
			Column: column, Value: value, Message: message,
		})
	}

	// Header checks: duplicates, missing and unexpected columns.
	index := make(map[string]int, len(t.header))
	for i, name := range t.header {
		if _, seen := index[name]; seen {
			add("error", "duplicate_header", 1, name, "", "column appears more than once in the header")
		}
		index[name] = i
	}
	inSchema := make(map[string]bool, len(schema.Columns))
	columnsByName := make(map[string]Column, len(schema.Columns))
	for _, col := range schema.Columns {
		inSchema[col.Name] = true
		columnsByName[col.Name] = col
		if _, ok := index[col.Name]; !ok {
			add("error", "missing_column", 1, col.Name, "", "column declared in the schema is not in the file")
		}
	}
	for _, name := range t.header {
		if !inSchema[name] {
			add("warning", "unexpected_column", 1, name, "", "column is not declared in the schema")
		}
	}

	// Per-column state for unique and outlier checks.
	seenUnique := make(map[string]map[string]int) // column -> value -> first line
	numeric := make(map[string][]point)           // column -> values for IQR outliers
	for _, col := range schema.Columns {
		if col.Unique {
			seenUnique[col.Name] = make(map[string]int)
		}
	}
	seenComposite := make([]map[string]int, len(schema.UniqueKeys))
	for i := range seenComposite {
		seenComposite[i] = make(map[string]int)
	}
	seenRows := make(map[string]int)

	for r, row := range t.rows {
		line := t.lineAt(r)

		if len(row) != len(t.header) {
			add("error", "ragged_row", line, "", "",
				fmt.Sprintf("row has %d fields, header has %d", len(row), len(t.header)))
		}

		rowKey := compositeKey(row)
		if first, dup := seenRows[rowKey]; dup {
			add("warning", "duplicate_row", line, "", "",
				fmt.Sprintf("row is identical to line %d", first))
		} else {
			seenRows[rowKey] = line
		}

		cell := func(name string) (string, bool) {
			i, ok := index[name]
			if !ok || i >= len(row) {
				return "", false
			}
			return row[i], true
		}

		for _, col := range schema.Columns {
			raw, ok := cell(col.Name)
			if !ok {
				continue
			}
			value := strings.TrimSpace(raw)
			if raw != value && value != "" {
				add("warning", "surrounding_spaces", line, col.Name, raw,
					"value has leading or trailing spaces")
			}
			if schema.isMissing(value) {
				if col.Required {
					add("error", "missing_required", line, col.Name, raw,
						"required value is empty")
				}
				continue
			}

			switch col.Type {
			case "number", "integer":
				n, err := schema.parseNumber(value)
				if err != nil {
					add("error", "invalid_number", line, col.Name, raw, "value is not a number")
					break
				}
				if col.Type == "integer" && n != math.Trunc(n) {
					add("error", "invalid_integer", line, col.Name, raw, "value is not an integer")
				}
				if col.Min != nil && n < *col.Min {
					add("error", "below_min", line, col.Name, raw,
						fmt.Sprintf("value %g is below the minimum %g", n, *col.Min))
				}
				if col.Max != nil && n > *col.Max {
					add("error", "above_max", line, col.Name, raw,
						fmt.Sprintf("value %g is above the maximum %g", n, *col.Max))
				}
				numeric[col.Name] = append(numeric[col.Name], point{line: line, value: n, raw: raw})
			case "date":
				if _, typed := t.dateAt(r, index[col.Name]); !typed {
					if err := parseDate(value, col.Formats); err != nil {
						add("error", "invalid_date", line, col.Name, raw,
							"value does not match the expected date format")
					}
				}
			case "boolean":
				if err := parseBool(value); err != nil {
					add("error", "invalid_boolean", line, col.Name, raw, "value is not a boolean")
				}
			}

			if len(col.Allowed) > 0 && !contains(col.Allowed, value) {
				add("error", "value_not_allowed", line, col.Name, raw,
					"value is not in the allowed list: "+strings.Join(col.Allowed, ", "))
			}
			if col.Pattern != "" {
				if matched, _ := regexp.MatchString(col.Pattern, value); !matched {
					add("error", "pattern_mismatch", line, col.Name, raw,
						"value does not match pattern "+col.Pattern)
				}
			}
			if col.Unique {
				if first, dup := seenUnique[col.Name][value]; dup {
					add("error", "duplicate_value", line, col.Name, raw,
						fmt.Sprintf("value already appears on line %d", first))
				} else {
					seenUnique[col.Name][value] = line
				}
			}
		}

		for k, keyColumns := range schema.UniqueKeys {
			parts := make([]string, 0, len(keyColumns))
			complete := true
			for _, name := range keyColumns {
				v, ok := cell(name)
				if !ok || schema.isMissing(v) {
					complete = false
					break
				}
				parts = append(parts, strings.TrimSpace(v))
			}
			if !complete {
				continue
			}
			key := compositeKey(parts)
			if first, dup := seenComposite[k][key]; dup {
				add("error", "duplicate_key", line, strings.Join(keyColumns, "+"), strings.Join(parts, " + "),
					fmt.Sprintf("key already appears on line %d", first))
			} else {
				seenComposite[k][key] = line
			}
		}

		for _, rule := range schema.CrossFieldRules {
			leftRaw, okLeft := cell(rule.Left)
			rightRaw, okRight := cell(rule.Right)
			if !okLeft || !okRight {
				continue
			}
			leftValue := strings.TrimSpace(leftRaw)
			rightValue := strings.TrimSpace(rightRaw)
			if schema.isMissing(leftValue) || schema.isMissing(rightValue) {
				continue
			}
			var leftDate, rightDate *cellDate
			if d, ok := t.dateAt(r, index[rule.Left]); ok {
				leftDate = &d
			}
			if d, ok := t.dateAt(r, index[rule.Right]); ok {
				rightDate = &d
			}
			cmp, valid := compareRuleValues(schema, columnsByName[rule.Left], columnsByName[rule.Right], leftValue, rightValue, leftDate, rightDate)
			if !valid || compareValues(rule.Operator, cmp) {
				continue
			}
			message := fmt.Sprintf("%s %s %s does not hold (%s=%s, %s=%s)",
				rule.Left, rule.Operator, rule.Right, rule.Left, leftValue, rule.Right, rightValue)
			if rule.Name != "" {
				message = fmt.Sprintf("rule %s failed: %s", rule.Name, message)
			}
			add("error", "cross_field_violation", line, rule.Left, leftRaw, message)
		}
	}

	// Outliers by the IQR rule. A warning, never an error: an outlier can
	// be a real measurement, but in lab data it is often a unit mix-up.
	for column, points := range numeric {
		for _, p := range iqrOutliers(points) {
			add("warning", "possible_outlier", p.line, column, p.raw,
				"value is far from the rest of the column, check for a unit mix-up")
		}
	}

	// Unit mix-ups by magnitude clustering. Also a warning, never an error.
	for column, points := range numeric {
		for _, mix := range unitMixups(points) {
			direction := "smaller"
			if mix.larger {
				direction = "larger"
			}
			add("warning", "possible_unit_mixup", mix.line, column, mix.raw,
				fmt.Sprintf("value is about %sx %s in magnitude than the main group, check for a unit mix-up",
					formatRatio(mix.factor), direction))
		}
	}

	sort.SliceStable(result.Issues, func(i, j int) bool {
		a, b := result.Issues[i], result.Issues[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.Rule < b.Rule
	})

	rowsWithError := make(map[int]bool)
	for _, issue := range result.Issues {
		if issue.Severity == "error" {
			result.Errors++
			if issue.Line > 1 {
				rowsWithError[issue.Line] = true
			}
		} else {
			result.Warnings++
		}
	}
	if result.Rows > 0 {
		result.Conformance = 100 * float64(result.Rows-len(rowsWithError)) / float64(result.Rows)
	} else {
		result.Conformance = 100
	}
	if result.Issues == nil {
		result.Issues = []Issue{}
	}
	return result, nil
}

type point struct {
	line  int
	value float64
	raw   string
}

func iqrOutliers(points []point) []point {
	if len(points) < 8 {
		return nil
	}
	values := make([]float64, len(points))
	for i, p := range points {
		values[i] = p.value
	}
	sort.Float64s(values)
	q1 := quantile(values, 0.25)
	q3 := quantile(values, 0.75)
	iqr := q3 - q1
	if iqr == 0 {
		return nil
	}
	low, high := q1-1.5*iqr, q3+1.5*iqr
	var out []point
	for _, p := range points {
		if p.value < low || p.value > high {
			out = append(out, p)
		}
	}
	return out
}

type magnitudeWarning struct {
	point
	factor float64
	larger bool
}

func unitMixups(points []point) []magnitudeWarning {
	type magnitudePoint struct {
		point
		magnitude float64
	}
	items := make([]magnitudePoint, 0, len(points))
	for _, p := range points {
		abs := math.Abs(p.value)
		if abs == 0 {
			continue
		}
		items = append(items, magnitudePoint{point: p, magnitude: math.Log10(abs)})
	}
	if len(items) < 3 {
		return nil
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].magnitude != items[j].magnitude {
			return items[i].magnitude < items[j].magnitude
		}
		return items[i].line < items[j].line
	})

	var clusters [][]magnitudePoint
	start := 0
	for i := 1; i < len(items); i++ {
		if items[i].magnitude-items[i-1].magnitude >= 2.0-1e-9 {
			clusters = append(clusters, items[start:i])
			start = i
		}
	}
	clusters = append(clusters, items[start:])
	if len(clusters) < 2 {
		return nil
	}

	mainIdx, mainCount, tied := 0, 0, false
	for i, cluster := range clusters {
		switch {
		case len(cluster) > mainCount:
			mainIdx, mainCount, tied = i, len(cluster), false
		case len(cluster) == mainCount:
			tied = true
		}
	}
	if tied {
		return nil
	}

	mainValues := make([]float64, 0, mainCount)
	for _, item := range clusters[mainIdx] {
		mainValues = append(mainValues, math.Abs(item.value))
	}
	sort.Float64s(mainValues)
	median := quantile(mainValues, 0.5)
	if median == 0 {
		return nil
	}

	var warnings []magnitudeWarning
	for i, cluster := range clusters {
		if i == mainIdx {
			continue
		}
		for _, item := range cluster {
			ratio := math.Abs(item.value) / median
			larger := ratio > 1
			if !larger {
				ratio = 1 / ratio
			}
			warnings = append(warnings, magnitudeWarning{point: item.point, factor: ratio, larger: larger})
		}
	}
	return warnings
}

func formatRatio(f float64) string {
	if f >= 10 {
		return fmt.Sprintf("%.0f", f)
	}
	return fmt.Sprintf("%.1f", f)
}

func quantile(sorted []float64, q float64) float64 {
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	return sorted[lo] + (sorted[hi]-sorted[lo])*(pos-float64(lo))
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// compositeKey encodes key parts injectively with length prefixes so values
// containing separators, newlines or empty parts cannot collide.
func compositeKey(parts []string) string {
	var b strings.Builder
	for _, part := range parts {
		b.WriteString(strconv.Itoa(len(part)))
		b.WriteByte(':')
		b.WriteString(part)
	}
	return b.String()
}
