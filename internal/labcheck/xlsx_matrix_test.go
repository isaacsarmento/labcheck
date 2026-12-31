package labcheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// These fixtures follow the stored-value semantics documented in issue #6:
// validation and reports use the raw stored cell values, number formats only
// classify date/time cells without rendering them, serial dates are converted
// to UTC using the workbook date system, and typed date cells bypass schema
// formats. Formats such as percent, currency and quoted literals therefore do
// not alter the extracted values.

func setXLSXHeader(t *testing.T, file *excelize.File, sheet string, headers []string) {
	t.Helper()
	for i, header := range headers {
		axis, err := excelize.CoordinatesToCellName(i+1, 1)
		if err != nil {
			t.Fatal(err)
		}
		setXLSXCell(t, file, sheet, axis, header, 0)
	}
}

func TestAnalyzeXLSXFormatMatrix(t *testing.T) {
	cases := []struct {
		name     string
		format   string
		date     bool
		timeOnly bool
	}{
		{"iso date", "yyyy-mm-dd", true, false},
		{"day first", "dd/mm/yyyy", true, false},
		{"month first", "mm/dd/yyyy", true, false},
		{"month name", "dd-mmm-yyyy", true, false},
		{"date and time", "yyyy-mm-dd hh:mm:ss", true, false},
		{"date and short time", "dd/mm/yyyy hh:mm", true, false},
		{"elapsed hours", "[h]:mm:ss", true, true},
		{"elapsed minutes", "[mm]:ss", true, true},
		{"elapsed seconds", "[ss]", true, true},
		{"am pm", "h:mm AM/PM", true, true},
		{"a p marker", "h:mm a/p", true, true},
		{"bracketed color", "[Red]dd/mm/yyyy", true, false},
		{"bracketed condition", "[>=100]yyyy-mm-dd;[Red]mm/dd/yyyy", true, false},
		{"locale bracket", "[$-409]dd-mmm-yyyy", true, false},
		{"escaped date", `yyyy\-mm\-dd "coleta"`, true, false},
		{"quoted literal before date", `"Data: "dd/mm/yyyy`, true, false},
		{"quoted literal only", `0.00 "days"`, false, false},
		{"escaped literal only", `0.00 \d\a\y\s`, false, false},
		{"general", "General", false, false},
		{"percent", "0.00%", false, false},
		{"scientific", "0.00E+00", false, false},
		{"currency", "[$R$-220] #,##0.00", false, false},
		{"accounting", `#,##0_);[Red](#,##0)`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := analyzeXLSXFormat(tc.format)
			if got.date != tc.date || got.timeOnly != tc.timeOnly {
				t.Errorf("analyzeXLSXFormat(%q) = %+v, want date=%v timeOnly=%v", tc.format, got, tc.date, tc.timeOnly)
			}
		})
	}
}

func TestBuiltInXLSXFormatMatrix(t *testing.T) {
	dateIDs := []int{
		14, 15, 16, 17, 18, 19, 20, 21, 22,
		27, 28, 29, 30, 31, 32, 33, 34, 35, 36,
		45, 46, 47,
		50, 51, 52, 53, 54, 55, 56, 57, 58,
	}
	for _, id := range dateIDs {
		if !builtInXLSXFormat(id).date {
			t.Errorf("built-in numFmt %d should be a date/time format", id)
		}
	}
	for _, id := range []int{18, 19, 20, 21, 45, 46, 47} {
		if !builtInXLSXFormat(id).timeOnly {
			t.Errorf("built-in numFmt %d should be time-only", id)
		}
	}
	for _, id := range []int{14, 15, 16, 17, 22, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 50, 51, 52, 53, 54, 55, 56, 57, 58} {
		if builtInXLSXFormat(id).timeOnly {
			t.Errorf("built-in numFmt %d should include a date component", id)
		}
	}
	nonDateIDs := []int{
		0, 1, 2, 3, 4, 9, 10, 11, 12, 13,
		37, 38, 39, 40, 41, 42, 43, 44, 48, 49,
		59, 60, 61, 62, 67, 68, 69, 70,
	}
	for _, id := range nonDateIDs {
		if builtInXLSXFormat(id).date {
			t.Errorf("built-in numFmt %d should not be a date/time format", id)
		}
	}
}

func TestXLSXBuiltInNumFmtFixtures(t *testing.T) {
	type formatCase struct {
		id       int
		value    float64
		want     string
		timeOnly bool
	}

	var cases []formatCase
	for id := 14; id <= 17; id++ {
		cases = append(cases, formatCase{id: id, value: 46357, want: "2026-12-01"})
	}
	cases = append(cases, formatCase{id: 22, value: 46357.75, want: "2026-12-01 18:00:00"})
	for id := 18; id <= 21; id++ {
		cases = append(cases, formatCase{id: id, value: 0.75, want: "18:00:00", timeOnly: true})
	}
	for id := 27; id <= 36; id++ {
		cases = append(cases, formatCase{id: id, value: 46357, want: "2026-12-01"})
	}
	for id := 45; id <= 47; id++ {
		cases = append(cases, formatCase{id: id, value: 0.75, want: "18:00:00", timeOnly: true})
	}
	for id := 50; id <= 58; id++ {
		cases = append(cases, formatCase{id: id, value: 46357, want: "2026-12-01"})
	}

	// Built-in date layouts are locale-dependent display patterns. Issue #6
	// makes labcheck convert the stored serial to a UTC date instead of
	// rendering the format, so every date ID below yields the same value.
	path, file := newStyledXLSX(t, "builtin.xlsx")
	setXLSXHeader(t, file, "dados", []string{"id", "data"})
	for i, tc := range cases {
		r := i + 2
		style := newXLSXStyle(t, file, &excelize.Style{NumFmt: tc.id})
		setXLSXCell(t, file, "dados", fmt.Sprintf("A%d", r), fmt.Sprintf("fmt-%d", tc.id), 0)
		setXLSXCell(t, file, "dados", fmt.Sprintf("B%d", r), tc.value, style)
	}
	saveXLSX(t, path, file)

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.rows) != len(cases) {
		t.Fatalf("got %d rows, want %d", len(table.rows), len(cases))
	}
	for i, tc := range cases {
		if got := table.rows[i][1]; got != tc.want {
			t.Errorf("numFmt %d value = %q, want %q", tc.id, got, tc.want)
		}
		date, ok := table.dateAt(i, 1)
		if !ok {
			t.Errorf("numFmt %d cell should be marked as a typed date", tc.id)
			continue
		}
		if date.timeOnly != tc.timeOnly {
			t.Errorf("numFmt %d timeOnly = %v, want %v", tc.id, date.timeOnly, tc.timeOnly)
		}
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "data", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected clean built-in date formats, got %+v", result.Issues)
	}
}

func TestXLSXCustomDateFormatsMatrix(t *testing.T) {
	cases := []struct {
		name     string
		format   string
		value    float64
		want     string
		timeOnly bool
	}{
		{"iso", "yyyy-mm-dd", 46357, "2026-12-01", false},
		{"day first", "dd/mm/yyyy", 46357, "2026-12-01", false},
		{"month first", "mm/dd/yyyy", 46357, "2026-12-01", false},
		{"month name", "dd-mmm-yyyy", 46357, "2026-12-01", false},
		{"date and time", "yyyy-mm-dd hh:mm:ss", 46357.75, "2026-12-01 18:00:00", false},
		{"day first date and time", "dd/mm/yyyy hh:mm", 46357.25, "2026-12-01 06:00:00", false},
		{"elapsed time", "[h]:mm:ss", 0.75, "18:00:00", true},
		{"color bracket", "[Red]dd/mm/yyyy", 46357, "2026-12-01", false},
		{"condition bracket", "[>=0]yyyy-mm-dd;[Red]dd/mm/yyyy", 46357, "2026-12-01", false},
		{"locale bracket", "[$-409]dd-mmm-yyyy", 46357, "2026-12-01", false},
		{"escaped literal", `yyyy\-mm\-dd "coleta"`, 46357, "2026-12-01", false},
		{"quoted literal", `"Data: "dd/mm/yyyy`, 46357, "2026-12-01", false},
	}

	// Format strings only classify a serial as a date or time under issue #6;
	// quoted literals, colors and locale brackets never reach the cell value.
	path, file := newStyledXLSX(t, "datas_custom.xlsx")
	setXLSXHeader(t, file, "dados", []string{"id", "data"})
	for i, tc := range cases {
		r := i + 2
		style := newXLSXCustomStyle(t, file, tc.format)
		setXLSXCell(t, file, "dados", fmt.Sprintf("A%d", r), tc.name, 0)
		setXLSXCell(t, file, "dados", fmt.Sprintf("B%d", r), tc.value, style)
	}
	saveXLSX(t, path, file)

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range cases {
		if got := table.rows[i][1]; got != tc.want {
			t.Errorf("%s (%q) = %q, want %q", tc.name, tc.format, got, tc.want)
		}
		date, ok := table.dateAt(i, 1)
		if !ok {
			t.Errorf("%s (%q) should be a typed date", tc.name, tc.format)
			continue
		}
		if date.timeOnly != tc.timeOnly {
			t.Errorf("%s (%q) timeOnly = %v, want %v", tc.name, tc.format, date.timeOnly, tc.timeOnly)
		}
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "data", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("typed date cells should ignore schema formats, got %+v", result.Issues)
	}
	profile, err := ProfileFileSheet(path, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Columns[1].Type != "date" {
		t.Errorf("custom date cells should profile as date, got %q", profile.Columns[1].Type)
	}
}

func TestXLSXNumericFormatsMatrix(t *testing.T) {
	type formatCase struct {
		name   string
		format string
		value  any
		want   string
		number bool
	}
	cases := []formatCase{
		{"literal", `#,##0.00 "mg/dL"`, 24.5, "24,5", true},
		{"escaped", `0.00 \d`, 10.25, "10,25", true},
		{"conditional", `[>=0]#,##0.00;[Red]-#,##0.00`, -3.5, "-3,5", true},
		{"currency", `[$R$-220] #,##0.00`, 1234.5, "1234,5", true},
		{"percent", "0%", 0.25, "0,25", true},
		{"percent decimals", "0.00%", 0.125, "0,125", true},
		{"scientific", "0.00E+00", 0.000123, "0,000123", true},
		{"scientific integer", "##0.0E+0", 1234000, "1234000", true},
		{"general", "General", 46357, "46357", true},
		{"large number", "#,##0", 1234567890123, "1234567890123", true},
		{"quoted days literal", `0.00 "days"`, 2.5, "2,5", true},
		{"escaped days literal", `0.00 \d\a\y\s`, 3.5, "3,5", true},
		{"leading zero text", "000000", "000123", "000123", false},
	}

	// Issue #6 reports raw stored numbers. Percent, scientific, currency and
	// literal suffixes are display-only, so 0.25 stays "0,25" and not "25%";
	// leading-zero identifiers stored as text also stay exactly as written.
	path, file := newStyledXLSX(t, "formatos_numericos.xlsx")
	headers := make([]string, 0, len(cases)+1)
	headers = append(headers, "id")
	for _, tc := range cases {
		headers = append(headers, tc.name)
	}
	setXLSXHeader(t, file, "dados", headers)
	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	for i, tc := range cases {
		axis, err := excelize.CoordinatesToCellName(i+2, 2)
		if err != nil {
			t.Fatal(err)
		}
		style := newXLSXCustomStyle(t, file, tc.format)
		setXLSXCell(t, file, "dados", axis, tc.value, style)
	}
	saveXLSX(t, path, file)

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	row := table.rows[0]
	for i, tc := range cases {
		if got := row[i+1]; got != tc.want {
			t.Errorf("%s (%q) = %q, want %q", tc.name, tc.format, got, tc.want)
		}
		if _, ok := table.dateAt(0, i+1); ok {
			t.Errorf("%s (%q) must not be classified as a date", tc.name, tc.format)
		}
	}
	if len(row) != len(headers) {
		t.Errorf("row has %d cells, want %d", len(row), len(headers))
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true},
	}}
	for _, tc := range cases {
		colType := "string"
		if tc.number {
			colType = "number"
		}
		schema.Columns = append(schema.Columns, Column{Name: tc.name, Type: colType, Required: true})
	}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected clean numeric format result, got %+v", result.Issues)
	}
}

func TestXLSXGeneralNumberIsNotGuessedAsDate(t *testing.T) {
	path, file := newStyledXLSX(t, "general.xlsx")
	setXLSXHeader(t, file, "dados", []string{"id", "general", "com_data"})
	dateStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd")
	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", float64(46357), 0)
	setXLSXCell(t, file, "dados", "C2", float64(46357), dateStyle)
	saveXLSX(t, path, file)

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	if got := table.rows[0][1]; got != "46357" {
		t.Errorf("General serial = %q, want 46357", got)
	}
	if got := table.rows[0][2]; got != "2026-12-01" {
		t.Errorf("stored date serial = %q, want 2026-12-01", got)
	}
	if _, ok := table.dateAt(0, 1); ok {
		t.Error("a serial stored with General formatting must not be guessed as a date")
	}
	if _, ok := table.dateAt(0, 2); !ok {
		t.Error("a serial with a date style should be marked as a typed date")
	}

	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "general", Type: "date", Required: true},
		{Name: "com_data", Type: "date", Required: true},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 {
		t.Fatalf("expected one invalid_date error for the General serial, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "invalid_date" || issue.Line != 2 || issue.Column != "general" || issue.Value != "46357" {
		t.Errorf("unexpected issue: %+v", issue)
	}
}

func TestXLSXCellTypesMatrix(t *testing.T) {
	// Raw XML rewrites below cover producer-specific encodings (inline strings,
	// cached formula results, error cells and t="d" ISO dates) so no checked-in
	// binary fixtures are needed. Issue #6 keeps formula cached results, stored
	// error codes and true/false booleans instead of Excel's displayed values.
	path, file := newStyledXLSX(t, "tipos_matriz.xlsx")
	headers := []string{
		"id", "numero", "texto_shared", "texto_inline", "bool_true", "bool_false",
		"erro", "formula_num", "formula_text", "formula_date", "iso_date", "serial_date",
		"formula_empty",
	}
	setXLSXHeader(t, file, "dados", headers)
	dateStyle := newXLSXCustomStyle(t, file, "dd/mm/yyyy")

	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", 24.5, 0)
	setXLSXCell(t, file, "dados", "C2", "compartilhado", 0)
	setXLSXCell(t, file, "dados", "D2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "E2", true, 0)
	setXLSXCell(t, file, "dados", "F2", false, 0)
	setXLSXCell(t, file, "dados", "G2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "H2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "I2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "J2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "K2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "L2", float64(46357), dateStyle)
	setXLSXCell(t, file, "dados", "M2", "placeholder", 0)
	saveXLSX(t, path, file)

	rewriteXLSXSheet(t, path, func(sheetXML string) string {
		sheetXML = replaceXLSXCell(sheetXML, "D2", `<c r="D2" t="inlineStr"><is><t>inline com acento ç</t></is></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "G2", `<c r="G2" t="e"><v>#DIV/0!</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "H2", `<c r="H2"><f>1+2</f><v>3</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "I2", `<c r="I2" t="str"><f>"ok"</f><v>ok</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "J2", fmt.Sprintf(`<c r="J2" s="%d"><f>B2+0</f><v>46357</v></c>`, dateStyle))
		sheetXML = replaceXLSXCell(sheetXML, "K2", `<c r="K2" t="d"><v>2026-12-01T18:45:30Z</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "M2", `<c r="M2"><f>1+1</f></c>`)
		return sheetXML
	})

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"A-001", "24,5", "compartilhado", "inline com acento ç", "true", "false",
		"#DIV/0!", "3", "ok", "2026-12-01", "2026-12-01 18:45:30", "2026-12-01", "",
	}
	if len(table.rows) != 1 || len(table.rows[0]) != len(want) {
		t.Fatalf("unexpected table shape: %+v", table.rows)
	}
	for col, expected := range want {
		if got := table.rows[0][col]; got != expected {
			t.Errorf("column %d (%s) = %q, want %q", col, headers[col], got, expected)
		}
	}
	for _, col := range []int{9, 10, 11} {
		if _, ok := table.dateAt(0, col); !ok {
			t.Errorf("column %s should be marked as a typed date", headers[col])
		}
	}
	for _, col := range []int{1, 2, 3, 4, 5, 6, 7, 8, 12} {
		if _, ok := table.dateAt(0, col); ok {
			t.Errorf("column %s must not be marked as a typed date", headers[col])
		}
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "numero", Type: "number", Required: true},
		{Name: "texto_shared", Type: "string", Required: true},
		{Name: "texto_inline", Type: "string", Required: true},
		{Name: "bool_true", Type: "boolean", Required: true},
		{Name: "bool_false", Type: "boolean", Required: true},
		{Name: "erro", Type: "number", Required: true},
		{Name: "formula_num", Type: "integer", Required: true},
		{Name: "formula_text", Type: "string", Required: true, Allowed: []string{"ok"}},
		{Name: "formula_date", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
		{Name: "iso_date", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
		{Name: "serial_date", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
		{Name: "formula_empty", Type: "string"},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 || result.Warnings != 0 {
		t.Fatalf("expected one error for the error cell, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "invalid_number" || issue.Column != "erro" || issue.Value != "#DIV/0!" || issue.Line != 2 {
		t.Errorf("unexpected error cell issue: %+v", issue)
	}

	profile, err := ProfileFileSheet(path, "dados")
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := map[string]string{
		"numero":       "number",
		"texto_shared": "string",
		"texto_inline": "string",
		"bool_true":    "boolean",
		"bool_false":   "boolean",
		"formula_num":  "integer",
		"formula_text": "string",
		"formula_date": "date",
		"iso_date":     "date",
		"serial_date":  "date",
	}
	for _, col := range profile.Columns {
		if wantType, ok := wantTypes[col.Name]; ok && col.Type != wantType {
			t.Errorf("profile column %s = %q, want %q", col.Name, col.Type, wantType)
		}
	}
}

func TestXLSXDateSystemsAndFractionalTimesMatrix(t *testing.T) {
	cases := []struct {
		name      string
		date1904  bool
		serial    float64
		epoch     float64
		epochWant string
	}{
		{name: "1900", date1904: false, serial: 46357, epoch: 1, epochWant: "1900-01-01"},
		{name: "1904", date1904: true, serial: 44895, epoch: 0, epochWant: "1904-01-01"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path, file := newStyledXLSX(t, tc.name+".xlsx")
			date1904 := tc.date1904
			if err := file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &date1904}); err != nil {
				t.Fatal(err)
			}
			headers := []string{"id", "data", "data_hora", "madrugada", "hora", "epoca"}
			setXLSXHeader(t, file, "dados", headers)
			dateStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd")
			dateTimeStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd hh:mm:ss")
			timeStyle := newXLSXCustomStyle(t, file, "hh:mm:ss")
			setXLSXCell(t, file, "dados", "A2", "A-001", 0)
			setXLSXCell(t, file, "dados", "B2", tc.serial, dateStyle)
			setXLSXCell(t, file, "dados", "C2", tc.serial+0.75, dateTimeStyle)
			setXLSXCell(t, file, "dados", "D2", tc.serial+0.25, dateTimeStyle)
			setXLSXCell(t, file, "dados", "E2", 0.75, timeStyle)
			setXLSXCell(t, file, "dados", "F2", tc.epoch, dateStyle)
			saveXLSX(t, path, file)

			table, err := readTable(path, "", ",", "dados")
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"A-001", "2026-12-01", "2026-12-01 18:00:00", "2026-12-01 06:00:00", "18:00:00", tc.epochWant}
			for col, expected := range want {
				if got := table.rows[0][col]; got != expected {
					t.Errorf("column %d = %q, want %q", col, got, expected)
				}
			}
			for col := 1; col <= 5; col++ {
				if _, ok := table.dateAt(0, col); !ok {
					t.Errorf("column %d should be marked as a typed date", col)
				}
			}

			schema := &Schema{Columns: []Column{
				{Name: "id", Type: "string", Required: true},
				{Name: "data", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
				{Name: "data_hora", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
				{Name: "madrugada", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
				{Name: "hora", Type: "date", Required: true, Formats: []string{"15:04:05"}},
				{Name: "epoca", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
			}}
			result, err := CheckFileSheet(path, schema, "dados")
			if err != nil {
				t.Fatal(err)
			}
			if result.Errors != 0 || result.Warnings != 0 {
				t.Errorf("expected clean date-system result, got %+v", result.Issues)
			}
		})
	}
}

func TestXLSXCultureAndPatternOptionsDoNotChangeStoredDates(t *testing.T) {
	path, file := newStyledXLSX(t, "cultura.xlsx")
	headers := []string{"id", "builtin14", "builtin27", "hora20", "ddmm", "mmdd", "iso", "formula_date"}
	setXLSXHeader(t, file, "dados", headers)
	builtin14 := newXLSXStyle(t, file, &excelize.Style{NumFmt: 14})
	builtin27 := newXLSXStyle(t, file, &excelize.Style{NumFmt: 27})
	time20 := newXLSXStyle(t, file, &excelize.Style{NumFmt: 20})
	ddmm := newXLSXCustomStyle(t, file, "dd/mm/yyyy")
	mmdd := newXLSXCustomStyle(t, file, "mm/dd/yyyy")
	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", float64(46357), builtin14)
	setXLSXCell(t, file, "dados", "C2", float64(46357), builtin27)
	setXLSXCell(t, file, "dados", "D2", 0.75, time20)
	setXLSXCell(t, file, "dados", "E2", float64(46357), ddmm)
	setXLSXCell(t, file, "dados", "F2", float64(46357), mmdd)
	setXLSXCell(t, file, "dados", "G2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "H2", "placeholder", 0)
	saveXLSX(t, path, file)
	rewriteXLSXSheet(t, path, func(sheetXML string) string {
		sheetXML = replaceXLSXCell(sheetXML, "G2", `<c r="G2" t="d"><v>2026-12-01T18:45:30Z</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "H2", fmt.Sprintf(`<c r="H2" s="%d"><f>B2+0</f><v>46357</v></c>`, ddmm))
		return sheetXML
	})

	// CultureInfo and ShortDatePattern/LongDatePattern only change excelize's
	// display formatting. Stored values and date metadata must stay identical
	// across host locales, as required by issue #6.
	options := []struct {
		name string
		opts []excelize.Options
	}{
		{name: "default"},
		{name: "en-US", opts: []excelize.Options{{CultureInfo: excelize.CultureNameEnUS}}},
		{name: "ja-JP", opts: []excelize.Options{{CultureInfo: excelize.CultureNameJaJP}}},
		{name: "zh-CN", opts: []excelize.Options{{CultureInfo: excelize.CultureNameZhCN}}},
		{name: "short dmy", opts: []excelize.Options{{ShortDatePattern: "dd/mm/yyyy"}}},
		{name: "short mdy", opts: []excelize.Options{{ShortDatePattern: "mm/dd/yyyy"}}},
		{name: "long date", opts: []excelize.Options{{LongDatePattern: "yyyy-mm-dd"}}},
		{name: "combined", opts: []excelize.Options{{
			CultureInfo:      excelize.CultureNameKoKR,
			ShortDatePattern: "yyyy/mm/dd",
			LongDatePattern:  "yyyy-mm-dd",
			LongTimePattern:  "HH:mm:ss",
		}}},
	}
	want := []string{
		"A-001", "2026-12-01", "2026-12-01", "18:00:00",
		"2026-12-01", "2026-12-01", "2026-12-01 18:45:30", "2026-12-01",
	}
	for _, tc := range options {
		t.Run(tc.name, func(t *testing.T) {
			table, err := readXLSXWithOptions(path, "dados", ",", tc.opts...)
			if err != nil {
				t.Fatal(err)
			}
			if len(table.rows) != 1 {
				t.Fatalf("got %d rows, want 1", len(table.rows))
			}
			for col, expected := range want {
				if got := table.rows[0][col]; got != expected {
					t.Errorf("column %s = %q, want %q", headers[col], got, expected)
				}
			}
			for col := 1; col <= 7; col++ {
				if _, ok := table.dateAt(0, col); !ok {
					t.Errorf("column %s should be marked as a typed date", headers[col])
				}
			}
		})
	}
}

func TestXLSXWorkbookStructureMatrix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "estrutura.xlsx")
	file := excelize.NewFile()
	if err := file.SetSheetName("Sheet1", "primeira"); err != nil {
		t.Fatal(err)
	}
	for _, sheet := range []string{"segunda", "cabecalho", "vazia"} {
		if _, err := file.NewSheet(sheet); err != nil {
			t.Fatal(err)
		}
	}
	setXLSXHeader(t, file, "primeira", []string{"id", "valor"})
	setXLSXCell(t, file, "primeira", "A2", "A-001", 0)
	setXLSXCell(t, file, "primeira", "B2", "10,5", 0)
	setXLSXCell(t, file, "primeira", "A3", "A-002", 0)
	setXLSXCell(t, file, "primeira", "B3", "11,0", 0)

	setXLSXHeader(t, file, "segunda", []string{"id", "valor"})
	setXLSXCell(t, file, "segunda", "A2", "A-001", 0)
	setXLSXCell(t, file, "segunda", "B2", "20,0", 0)
	setXLSXCell(t, file, "segunda", "A3", "A-002", 0)
	setXLSXCell(t, file, "segunda", "B3", "abc", 0)

	setXLSXHeader(t, file, "cabecalho", []string{"id", "valor"})
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true, Unique: true},
		{Name: "valor", Type: "number", Required: true},
	}}

	t.Run("default first sheet", func(t *testing.T) {
		table, err := readTable(path, "", ",", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(table.rows) != 2 || table.rows[0][1] != "10,5" || table.rows[1][1] != "11,0" {
			t.Errorf("default sheet should be the first one, got %+v", table.rows)
		}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Errors != 0 || result.Warnings != 0 {
			t.Errorf("expected first sheet clean, got %+v", result.Issues)
		}
		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 2 || profile.Columns[1].Type != "number" {
			t.Errorf("unexpected default profile: %+v", profile)
		}
	})

	t.Run("selected sheet", func(t *testing.T) {
		table, err := readTable(path, "", ",", "segunda")
		if err != nil {
			t.Fatal(err)
		}
		if len(table.rows) != 2 || table.rows[0][1] != "20,0" || table.rows[1][1] != "abc" {
			t.Errorf("selected sheet rows = %+v", table.rows)
		}
		result, err := CheckFileSheet(path, schema, "segunda")
		if err != nil {
			t.Fatal(err)
		}
		if result.Errors != 1 || len(result.Issues) != 1 ||
			result.Issues[0].Rule != "invalid_number" || result.Issues[0].Line != 3 ||
			result.Issues[0].Column != "valor" || result.Issues[0].Value != "abc" {
			t.Errorf("unexpected selected sheet issues: %+v", result.Issues)
		}
		profile, err := ProfileFileSheet(path, "segunda")
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 2 || profile.Columns[1].Type != "string" {
			t.Errorf("unexpected selected profile: %+v", profile)
		}
	})

	t.Run("compare sheet selection", func(t *testing.T) {
		newPath := filepath.Join(t.TempDir(), "estrutura_v2.xlsx")
		updated := excelize.NewFile()
		if err := updated.SetSheetName("Sheet1", "primeira"); err != nil {
			t.Fatal(err)
		}
		if _, err := updated.NewSheet("segunda"); err != nil {
			t.Fatal(err)
		}
		setXLSXHeader(t, updated, "primeira", []string{"id", "valor"})
		setXLSXCell(t, updated, "primeira", "A2", "A-001", 0)
		setXLSXCell(t, updated, "primeira", "B2", "10,5", 0)
		setXLSXCell(t, updated, "primeira", "A3", "A-002", 0)
		setXLSXCell(t, updated, "primeira", "B3", "11,0", 0)
		setXLSXHeader(t, updated, "segunda", []string{"id", "valor"})
		setXLSXCell(t, updated, "segunda", "A2", "A-001", 0)
		setXLSXCell(t, updated, "segunda", "B2", "21,5", 0)
		setXLSXCell(t, updated, "segunda", "A3", "A-002", 0)
		setXLSXCell(t, updated, "segunda", "B3", "abc", 0)
		saveXLSX(t, newPath, updated)

		defaultCmp, err := CompareFiles(path, newPath, schema, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if defaultCmp.HasChanges() {
			t.Errorf("default sheets match, got %+v", defaultCmp)
		}
		selectedCmp, err := CompareFiles(path, newPath, schema, nil, "segunda")
		if err != nil {
			t.Fatal(err)
		}
		if !selectedCmp.HasChanges() || len(selectedCmp.Changed) != 1 {
			t.Errorf("selected sheet should differ, got %+v", selectedCmp)
		}
	})

	t.Run("missing sheet errors", func(t *testing.T) {
		if _, err := CheckFileSheet(path, schema, "ausente"); err == nil ||
			!strings.Contains(err.Error(), `sheet "ausente" not found`) ||
			!strings.Contains(err.Error(), "primeira") {
			t.Errorf("unexpected check missing sheet error: %v", err)
		}
		if _, err := ProfileFileSheet(path, "ausente"); err == nil ||
			!strings.Contains(err.Error(), `sheet "ausente" not found`) {
			t.Errorf("unexpected profile missing sheet error: %v", err)
		}
		if _, err := CompareFiles(path, path, schema, nil, "ausente"); err == nil ||
			!strings.Contains(err.Error(), `sheet "ausente" not found`) {
			t.Errorf("unexpected compare missing sheet error: %v", err)
		}
	})

	t.Run("empty sheet errors", func(t *testing.T) {
		if _, err := CheckFileSheet(path, schema, "vazia"); err == nil ||
			!strings.Contains(err.Error(), `sheet "vazia" is empty`) {
			t.Errorf("unexpected check empty sheet error: %v", err)
		}
		if _, err := ProfileFileSheet(path, "vazia"); err == nil ||
			!strings.Contains(err.Error(), `sheet "vazia" is empty`) {
			t.Errorf("unexpected profile empty sheet error: %v", err)
		}
		if _, err := CompareFiles(path, path, schema, nil, "vazia"); err == nil ||
			!strings.Contains(err.Error(), `sheet "vazia" is empty`) {
			t.Errorf("unexpected compare empty sheet error: %v", err)
		}
	})

	t.Run("header only sheet", func(t *testing.T) {
		result, err := CheckFileSheet(path, schema, "cabecalho")
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 0 || result.Columns != 2 || result.Errors != 0 || result.Warnings != 0 {
			t.Errorf("unexpected header-only check result: %+v", result)
		}
		profile, err := ProfileFileSheet(path, "cabecalho")
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 0 || len(profile.Columns) != 2 {
			t.Errorf("unexpected header-only profile: %+v", profile)
		}
		same, err := CompareFiles(path, path, schema, nil, "cabecalho")
		if err != nil {
			t.Fatal(err)
		}
		if same.HasChanges() {
			t.Errorf("header-only sheets should match, got %+v", same)
		}
		dataPath := writeXLSX(t, "cabecalho_dados.xlsx", []xlsxSheet{{
			"cabecalho",
			[][]string{{"id", "valor"}, {"A-001", "10,5"}},
		}})
		added, err := CompareFiles(path, dataPath, schema, nil, "cabecalho")
		if err != nil {
			t.Fatal(err)
		}
		if len(added.Added) != 1 || len(added.Changed) != 0 {
			t.Errorf("expected one added row against header-only sheet, got %+v", added)
		}
	})
}

func TestXLSXTrailingEmptyRowsAndColumns(t *testing.T) {
	path, file := newStyledXLSX(t, "vazios.xlsx")
	setXLSXHeader(t, file, "dados", []string{"id", "valor"})
	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", "10,5", 0)
	saveXLSX(t, path, file)

	rowPattern := regexp.MustCompile(`(?s)<row r="(\d+)"[^>]*>.*?</row>`)
	rewriteXLSXSheet(t, path, func(sheetXML string) string {
		sheetXML = rowPattern.ReplaceAllStringFunc(sheetXML, func(row string) string {
			switch {
			case strings.Contains(row, `r="1"`):
				return strings.TrimSuffix(row, "</row>") + `<c r="D1"/></row>`
			case strings.Contains(row, `r="2"`):
				return strings.TrimSuffix(row, "</row>") + `<c r="F2"/></row>`
			default:
				return row
			}
		})
		return strings.Replace(sheetXML, "</sheetData>", `<row r="10"><c r="A10"/></row></sheetData>`, 1)
	})

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.header) != 2 || len(table.rows) != 1 || len(table.rows[0]) != 2 {
		t.Fatalf("trailing empty rows/columns should be ignored, got header=%v rows=%v", table.header, table.rows)
	}
	if table.rows[0][0] != "A-001" || table.rows[0][1] != "10,5" {
		t.Errorf("unexpected values with trailing blanks: %v", table.rows[0])
	}

	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "valor", Type: "number", Required: true},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 || result.Rows != 1 {
		t.Errorf("expected clean result ignoring trailing blanks, got %+v", result)
	}
}

func TestXLSXRaggedRowsMatrix(t *testing.T) {
	t.Run("short row is padded", func(t *testing.T) {
		path := writeXLSX(t, "curta.xlsx", []xlsxSheet{{
			"dados",
			[][]string{{"id", "valor", "grupo"}, {"A-001", "10"}},
		}})
		schema := &Schema{Decimal: ",", Columns: []Column{
			{Name: "id", Type: "string", Required: true},
			{Name: "valor", Type: "number", Required: true},
			{Name: "grupo", Type: "string", Required: true},
		}}
		result, err := CheckFileSheet(path, schema, "dados")
		if err != nil {
			t.Fatal(err)
		}
		if result.Errors != 1 || result.Issues[0].Rule != "missing_required" || result.Issues[0].Column != "grupo" {
			t.Errorf("short XLSX row should report missing_required, got %+v", result.Issues)
		}
		for _, issue := range result.Issues {
			if issue.Rule == "ragged_row" {
				t.Errorf("short XLSX row should be padded, not ragged: %+v", result.Issues)
			}
		}
	})

	t.Run("long row is ragged", func(t *testing.T) {
		path := writeXLSX(t, "longa.xlsx", []xlsxSheet{{
			"dados",
			[][]string{{"id", "valor"}, {"A-001", "10", "extra"}},
		}})
		schema := &Schema{Decimal: ",", Columns: []Column{
			{Name: "id", Type: "string", Required: true},
			{Name: "valor", Type: "number", Required: true},
		}}
		result, err := CheckFileSheet(path, schema, "dados")
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Issues) != 1 || result.Issues[0].Rule != "ragged_row" ||
			result.Issues[0].Line != 2 || !strings.Contains(result.Issues[0].Message, "3 fields") {
			t.Errorf("long XLSX row should report ragged_row, got %+v", result.Issues)
		}
	})
}

func TestXLSXMalformedWorkbookErrors(t *testing.T) {
	dir := t.TempDir()
	notZip := filepath.Join(dir, "corrompido.xlsx")
	if err := os.WriteFile(notZip, []byte("isto nao e um zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Required: true},
	}}

	if _, err := CheckFileSheet(notZip, schema, ""); err == nil {
		t.Error("check should reject a malformed XLSX file")
	}
	if _, err := ProfileFileSheet(notZip, ""); err == nil {
		t.Error("profile should reject a malformed XLSX file")
	}
	if _, err := CompareFiles(notZip, notZip, schema, nil, ""); err == nil {
		t.Error("compare should reject a malformed XLSX file")
	}

	badSheet := writeXLSX(t, "planilha_ruim.xlsx", []xlsxSheet{{
		"dados",
		[][]string{{"id"}, {"A-001"}},
	}})
	rewriteXLSXSheet(t, badSheet, func(string) string {
		return "<worksheet><sheetData>"
	})
	if _, err := CheckFileSheet(badSheet, schema, "dados"); err == nil {
		t.Error("check should reject a malformed sheet")
	}
	if _, err := ProfileFileSheet(badSheet, "dados"); err == nil {
		t.Error("profile should reject a malformed sheet")
	}
	if _, err := CompareFiles(badSheet, badSheet, schema, nil, "dados"); err == nil {
		t.Error("compare should reject a malformed sheet")
	}
}
