package labcheck

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func newStyledXLSX(t *testing.T, name string) (string, *excelize.File) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file := excelize.NewFile()
	if err := file.SetSheetName("Sheet1", "dados"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	return path, file
}

func saveXLSX(t *testing.T, path string, file *excelize.File) {
	t.Helper()
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
}

func setXLSXCell(t *testing.T, file *excelize.File, sheet, axis string, value any, style int) {
	t.Helper()
	if err := file.SetCellValue(sheet, axis, value); err != nil {
		t.Fatal(err)
	}
	if style != 0 {
		if err := file.SetCellStyle(sheet, axis, axis, style); err != nil {
			t.Fatal(err)
		}
	}
}

func newXLSXStyle(t *testing.T, file *excelize.File, style *excelize.Style) int {
	t.Helper()
	id, err := file.NewStyle(style)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newXLSXCustomStyle(t *testing.T, file *excelize.File, format string) int {
	t.Helper()
	return newXLSXStyle(t, file, &excelize.Style{CustomNumFmt: &format})
}

func rewriteXLSXSheet(t *testing.T, path string, rewrite func(sheetXML string) string) {
	t.Helper()
	type entryData struct {
		name string
		data []byte
	}
	in, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	var entries []entryData
	for _, entry := range in.File {
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name == "xl/worksheets/sheet1.xml" {
			data = []byte(rewrite(string(data)))
		}
		entries = append(entries, entryData{name: entry.Name, data: data})
	}
	if err := in.Close(); err != nil {
		t.Fatal(err)
	}

	rewritten := filepath.Join(filepath.Dir(path), "rewritten.xlsx")
	out, err := os.Create(rewritten)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(out)
	for _, entry := range entries {
		target, err := writer.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := target.Write(entry.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(rewritten, path); err != nil {
		t.Fatal(err)
	}
}

func replaceXLSXCell(sheetXML, ref, replacement string) string {
	pattern := regexp.MustCompile(`(?s)<c r="` + regexp.QuoteMeta(ref) + `"[^>]*?(?:/>|>.*?</c>)`)
	return pattern.ReplaceAllStringFunc(sheetXML, func(string) string { return replacement })
}

func TestXLSXDateCellsUseStoredSerialsNotDisplayFormats(t *testing.T) {
	path, file := newStyledXLSX(t, "datas.xlsx")
	headers := []string{"id", "coleta", "referencia", "peso", "volume", "cond"}
	for i, header := range headers {
		axis, _ := excelize.CoordinatesToCellName(i+1, 1)
		setXLSXCell(t, file, "dados", axis, header, 0)
	}

	ddmm := newXLSXCustomStyle(t, file, "dd/mm/yyyy")
	mmdd := newXLSXCustomStyle(t, file, "mm/dd/yyyy")
	builtin14 := newXLSXStyle(t, file, &excelize.Style{NumFmt: 14})
	dateLiteral := newXLSXCustomStyle(t, file, `yyyy\-mm\-dd "coleta"`)
	units := newXLSXCustomStyle(t, file, `#,##0.00 "mg/dL"`)
	escaped := newXLSXCustomStyle(t, file, `0.00 \d`)
	conditional := newXLSXCustomStyle(t, file, `[>=0]#,##0.00;[Red]-#,##0.00`)

	rows := []struct {
		id        string
		dateStyle int
		peso      float64
		pesoStyle int
		volume    float64
		volStyle  int
		cond      int
		condStyle int
	}{
		{"A-001", ddmm, 24.5, units, 10.25, 0, 5, 0},
		{"A-002", mmdd, 24.5, 0, 10.25, escaped, 5, 0},
		{"A-003", builtin14, 24.5, 0, 10.25, 0, 5, conditional},
		{"A-004", dateLiteral, 25.0, 0, 1.5, 0, 2, 0},
	}
	for i, row := range rows {
		r := i + 2
		setXLSXCell(t, file, "dados", fmt.Sprintf("A%d", r), row.id, 0)
		setXLSXCell(t, file, "dados", fmt.Sprintf("B%d", r), float64(46357), row.dateStyle)
		setXLSXCell(t, file, "dados", fmt.Sprintf("C%d", r), "2026-12-01", 0)
		setXLSXCell(t, file, "dados", fmt.Sprintf("D%d", r), row.peso, row.pesoStyle)
		setXLSXCell(t, file, "dados", fmt.Sprintf("E%d", r), row.volume, row.volStyle)
		setXLSXCell(t, file, "dados", fmt.Sprintf("F%d", r), row.cond, row.condStyle)
	}
	saveXLSX(t, path, file)

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	for r := range rows {
		if got := table.rows[r][1]; got != "2026-12-01" {
			t.Errorf("row %d coleta = %q, want canonical 2026-12-01", r+2, got)
		}
	}
	if got := table.rows[0][3]; got != "24,5" {
		t.Errorf("quoted unit format peso = %q, want 24,5", got)
	}
	if got := table.rows[1][4]; got != "10,25" {
		t.Errorf("escaped literal format volume = %q, want 10,25", got)
	}
	if got := table.rows[2][5]; got != "5" {
		t.Errorf("conditional color format cond = %q, want 5", got)
	}

	schema := &Schema{
		Decimal: ",",
		Columns: []Column{
			{Name: "id", Type: "string", Required: true, Unique: true},
			{Name: "coleta", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
			{Name: "referencia", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
			{Name: "peso", Type: "number", Required: true},
			{Name: "volume", Type: "number", Required: true},
			{Name: "cond", Type: "integer", Required: true},
		},
		CrossFieldRules: []CrossFieldRule{
			{Name: "same_day", Left: "coleta", Operator: "==", Right: "referencia"},
		},
	}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected clean date result, got %+v", result.Issues)
	}

	profile, err := ProfileFileSheet(path, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Columns[1].Type != "date" {
		t.Errorf("coleta should profile as date, got %q", profile.Columns[1].Type)
	}
}

func TestXLSXDateSystemsAndFractionalTimes(t *testing.T) {
	cases := []struct {
		name     string
		date1904 bool
		serial   float64
	}{
		{"date1900", false, 46357},
		{"date1904", true, 44895},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path, file := newStyledXLSX(t, tc.name+".xlsx")
			if tc.date1904 {
				date1904 := true
				if err := file.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &date1904}); err != nil {
					t.Fatal(err)
				}
			}
			headers := []string{"id", "data", "data_hora", "hora"}
			for i, header := range headers {
				axis, _ := excelize.CoordinatesToCellName(i+1, 1)
				setXLSXCell(t, file, "dados", axis, header, 0)
			}
			dateStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd")
			dateTimeStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd hh:mm:ss")
			timeStyle := newXLSXCustomStyle(t, file, "hh:mm")
			setXLSXCell(t, file, "dados", "A2", "A-001", 0)
			setXLSXCell(t, file, "dados", "B2", tc.serial, dateStyle)
			setXLSXCell(t, file, "dados", "C2", tc.serial+0.75, dateTimeStyle)
			setXLSXCell(t, file, "dados", "D2", 0.75, timeStyle)
			saveXLSX(t, path, file)

			table, err := readTable(path, "", ",", "dados")
			if err != nil {
				t.Fatal(err)
			}
			row := table.rows[0]
			if row[1] != "2026-12-01" || row[2] != "2026-12-01 18:00:00" || row[3] != "18:00:00" {
				t.Errorf("unexpected values: %q, %q, %q", row[1], row[2], row[3])
			}
			if _, ok := table.dateAt(0, 1); !ok {
				t.Error("expected data cell to be marked as a typed date")
			}
			if _, ok := table.dateAt(0, 3); !ok {
				t.Error("expected time-only cell to be marked as a typed date")
			}

			schema := &Schema{Columns: []Column{
				{Name: "id", Type: "string", Required: true},
				{Name: "data", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
				{Name: "data_hora", Type: "date", Required: true, Formats: []string{"2006-01-02 15:04:05"}},
				{Name: "hora", Type: "date", Required: true, Formats: []string{"15:04:05"}},
			}}
			result, err := CheckFileSheet(path, schema, "dados")
			if err != nil {
				t.Fatal(err)
			}
			if result.Errors != 0 || result.Warnings != 0 {
				t.Errorf("expected clean result, got %+v", result.Issues)
			}
		})
	}
}

func TestExcelSerialDate(t *testing.T) {
	cases := []struct {
		serial    float64
		date1904  bool
		timeOnly  bool
		want      string
		wantValid bool
	}{
		{46357, false, false, "2026-12-01", true},
		{46357.75, false, false, "2026-12-01 18:00:00", true},
		{46357.5, false, false, "2026-12-01 12:00:00", true},
		{1, false, false, "1900-01-01", true},
		{59, false, false, "1900-02-28", true},
		{60, false, false, "", false},
		{61, false, false, "1900-03-01", true},
		{44895, true, false, "2026-12-01", true},
		{44895.25, true, false, "2026-12-01 06:00:00", true},
		{0, true, false, "1904-01-01", true},
		{0, false, false, "", false},
		{0.5, false, false, "12:00:00", true},
		{0, false, true, "00:00:00", true},
		{0.5, false, true, "12:00:00", true},
		{0.5, true, true, "12:00:00", true},
		{-1, false, false, "", false},
		{2958465, false, false, "9999-12-31", true},
		{2958466, false, false, "", false},
	}
	for _, tc := range cases {
		got, ok := excelSerialDate(tc.serial, tc.date1904, tc.timeOnly)
		if ok != tc.wantValid {
			t.Errorf("excelSerialDate(%v, 1904=%v, timeOnly=%v) valid = %v, want %v", tc.serial, tc.date1904, tc.timeOnly, ok, tc.wantValid)
			continue
		}
		if !ok {
			continue
		}
		if got.String() != tc.want {
			t.Errorf("excelSerialDate(%v, 1904=%v, timeOnly=%v) = %q, want %q", tc.serial, tc.date1904, tc.timeOnly, got.String(), tc.want)
		}
	}
}

func TestAnalyzeXLSXFormat(t *testing.T) {
	cases := []struct {
		format   string
		date     bool
		timeOnly bool
	}{
		{"dd/mm/yyyy", true, false},
		{"mm/dd/yyyy", true, false},
		{"yyyy-mm-dd hh:mm:ss", true, false},
		{"[$-409]d/m/yyyy", true, false},
		{`yyyy"年"m"月"d"日"`, true, false},
		{`yyyy\-mm\-dd "coleta"`, true, false},
		{"hh:mm", true, true},
		{"mm:ss", true, true},
		{"[h]:mm:ss", true, true},
		{"h:mm AM/PM", true, true},
		{"mmm", true, false},
		{"General", false, false},
		{"0.00", false, false},
		{"#,##0.00", false, false},
		{"0.00E+00", false, false},
		{`#,##0.00 "mg/dL"`, false, false},
		{`0.00 \d`, false, false},
		{`#,##0_);[Red](#,##0)`, false, false},
		{"[>=100]0.00;[Red]-0.00", false, false},
		{"[$R$-220] #,##0.00", false, false},
		{"@", false, false},
		{"0%", false, false},
	}
	for _, tc := range cases {
		got := analyzeXLSXFormat(tc.format)
		if got.date != tc.date || got.timeOnly != tc.timeOnly {
			t.Errorf("analyzeXLSXFormat(%q) = %+v, want date=%v timeOnly=%v", tc.format, got, tc.date, tc.timeOnly)
		}
	}
}

func TestBuiltInXLSXFormat(t *testing.T) {
	dateIDs := []int{14, 15, 16, 17, 18, 19, 20, 21, 22, 27, 36, 45, 46, 47, 50, 58, 71, 74, 75, 77, 81}
	for _, id := range dateIDs {
		if !builtInXLSXFormat(id).date {
			t.Errorf("built-in numFmt %d should be a date/time format", id)
		}
	}
	for _, id := range []int{0, 1, 2, 3, 4, 9, 11, 12, 37, 44, 48, 49, 59, 62, 67, 70} {
		if builtInXLSXFormat(id).date {
			t.Errorf("built-in numFmt %d should not be a date/time format", id)
		}
	}
	for _, id := range []int{18, 19, 20, 21, 45, 46, 47, 75, 76, 78, 79, 80} {
		if !builtInXLSXFormat(id).timeOnly {
			t.Errorf("built-in numFmt %d should be time-only", id)
		}
	}
	for _, id := range []int{14, 22, 27, 36, 50, 58, 71, 77, 81} {
		if builtInXLSXFormat(id).timeOnly {
			t.Errorf("built-in numFmt %d should not be time-only", id)
		}
	}
}

func TestXLSXCellTypesAndCachedFormulaValues(t *testing.T) {
	path, file := newStyledXLSX(t, "tipos.xlsx")
	headers := []string{
		"id", "data_iso", "formula_data", "formula_num", "formula_text",
		"formula_vazia", "ativo", "outro_bool", "erro", "serial", "texto",
		"data_hora", "data_invalida",
	}
	for i, header := range headers {
		axis, _ := excelize.CoordinatesToCellName(i+1, 1)
		setXLSXCell(t, file, "dados", axis, header, 0)
	}
	dateStyle := newXLSXCustomStyle(t, file, "dd/mm/yyyy")

	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", "placeholder", 0)
	if err := file.SetCellFormula("dados", "C2", "B2+0"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("dados", "D2", "1+1"); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("dados", "E2", `"ok"`); err != nil {
		t.Fatal(err)
	}
	if err := file.SetCellFormula("dados", "F2", "1+1"); err != nil {
		t.Fatal(err)
	}
	setXLSXCell(t, file, "dados", "G2", true, 0)
	setXLSXCell(t, file, "dados", "H2", false, 0)
	setXLSXCell(t, file, "dados", "I2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "J2", float64(46357), 0)
	setXLSXCell(t, file, "dados", "K2", "46357", 0)
	setXLSXCell(t, file, "dados", "L2", "placeholder", 0)
	setXLSXCell(t, file, "dados", "M2", "placeholder", 0)
	saveXLSX(t, path, file)

	rewriteXLSXSheet(t, path, func(sheetXML string) string {
		sheetXML = replaceXLSXCell(sheetXML, "B2", `<c r="B2" t="d"><v>2026-12-01T00:00:00</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "C2", fmt.Sprintf(`<c r="C2" s="%d"><f>B2+0</f><v>46357</v></c>`, dateStyle))
		sheetXML = replaceXLSXCell(sheetXML, "D2", `<c r="D2"><f>1+1</f><v>2</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "E2", `<c r="E2" t="str"><f>"ok"</f><v>ok</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "I2", `<c r="I2" t="e"><v>#DIV/0!</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "L2", `<c r="L2" t="d"><v>2026-12-01T18:45:30Z</v></c>`)
		sheetXML = replaceXLSXCell(sheetXML, "M2", `<c r="M2" t="d"><v>not-a-date</v></c>`)
		return sheetXML
	})

	table, err := readTable(path, "", ",", "dados")
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]string{
		1:  "2026-12-01",          // t="d" ISO date
		2:  "2026-12-01",          // formula cached serial with date style
		3:  "2",                   // formula cached number
		4:  "ok",                  // formula cached string
		5:  "",                    // formula without cached result
		6:  "true",                // boolean true
		7:  "false",               // boolean false
		8:  "#DIV/0!",             // error cell kept as stored error code
		9:  "46357",               // General number stays numeric
		10: "46357",               // text stays text
		11: "2026-12-01 18:45:30", // t="d" ISO datetime
		12: "not-a-date",          // malformed t="d" kept raw for reporting
	}
	for col, expected := range want {
		if got := table.rows[0][col]; got != expected {
			t.Errorf("column %d = %q, want %q", col+1, got, expected)
		}
	}
	if _, ok := table.dateAt(0, 1); !ok {
		t.Error("t=\"d\" cell should be marked as a typed date")
	}
	if _, ok := table.dateAt(0, 2); !ok {
		t.Error("formula numeric cell with date style should be marked as a typed date")
	}
	if _, ok := table.dateAt(0, 9); ok {
		t.Error("General numeric cell must not be marked as a typed date")
	}
	if _, ok := table.dateAt(0, 12); ok {
		t.Error("malformed t=\"d\" cell must not be marked as a typed date")
	}

	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "data_iso", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
		{Name: "formula_data", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
		{Name: "formula_num", Type: "integer", Required: true},
		{Name: "formula_text", Type: "string", Required: true},
		{Name: "formula_vazia", Type: "string"},
		{Name: "ativo", Type: "boolean", Required: true},
		{Name: "outro_bool", Type: "boolean", Required: true},
		{Name: "erro", Type: "number", Required: true},
		{Name: "serial", Type: "date", Required: true},
		{Name: "texto", Type: "date", Required: true},
		{Name: "data_hora", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
		{Name: "data_invalida", Type: "date", Required: true},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 4 || result.Warnings != 0 {
		t.Fatalf("expected 4 errors and no warnings, got %+v", result.Issues)
	}
	byColumn := make(map[string]Issue, len(result.Issues))
	for _, issue := range result.Issues {
		byColumn[issue.Column] = issue
	}
	for column, value := range map[string]string{
		"erro":          "#DIV/0!",
		"serial":        "46357",
		"texto":         "46357",
		"data_invalida": "not-a-date",
	} {
		issue, ok := byColumn[column]
		if !ok {
			t.Errorf("expected an issue in column %q, got %+v", column, result.Issues)
			continue
		}
		if issue.Value != value {
			t.Errorf("column %q issue value = %q, want %q", column, issue.Value, value)
		}
		if column == "erro" && issue.Rule != "invalid_number" {
			t.Errorf("erro rule = %q, want invalid_number", issue.Rule)
		}
		if column != "erro" && issue.Rule != "invalid_date" {
			t.Errorf("%s rule = %q, want invalid_date", column, issue.Rule)
		}
	}
}

func TestXLSXInvalidDateSerialsAreReported(t *testing.T) {
	path, file := newStyledXLSX(t, "invalidos.xlsx")
	setXLSXCell(t, file, "dados", "A1", "id", 0)
	setXLSXCell(t, file, "dados", "B1", "data", 0)
	dateStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd")
	serials := []float64{-1, 60, 3000001}
	for i, serial := range serials {
		r := i + 2
		setXLSXCell(t, file, "dados", fmt.Sprintf("A%d", r), fmt.Sprintf("A-%d", i+1), 0)
		setXLSXCell(t, file, "dados", fmt.Sprintf("B%d", r), serial, dateStyle)
	}
	saveXLSX(t, path, file)

	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "data", Type: "date", Required: true},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != len(serials) {
		t.Fatalf("expected %d invalid_date errors, got %+v", len(serials), result.Issues)
	}
	wantValues := []string{"-1", "60", "3000001"}
	for i, issue := range result.Issues {
		if issue.Rule != "invalid_date" || issue.Line != i+2 || issue.Value != wantValues[i] {
			t.Errorf("issue %d = %+v, want invalid_date line %d value %q", i, issue, i+2, wantValues[i])
		}
	}
}

func TestXLSXDatesIndependentOfLocalTimezone(t *testing.T) {
	path, file := newStyledXLSX(t, "timezone.xlsx")
	setXLSXCell(t, file, "dados", "A1", "id", 0)
	setXLSXCell(t, file, "dados", "B1", "data", 0)
	setXLSXCell(t, file, "dados", "C1", "data_hora", 0)
	dateStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd")
	dateTimeStyle := newXLSXCustomStyle(t, file, "yyyy-mm-dd hh:mm:ss")
	setXLSXCell(t, file, "dados", "A2", "A-001", 0)
	setXLSXCell(t, file, "dados", "B2", float64(46357), dateStyle)
	setXLSXCell(t, file, "dados", "C2", 46357.75, dateTimeStyle)
	saveXLSX(t, path, file)

	original := time.Local
	defer func() { time.Local = original }()
	for _, zone := range []*time.Location{
		time.FixedZone("UTC-7", -7*3600),
		time.FixedZone("UTC+9", 9*3600),
	} {
		time.Local = zone
		table, err := readTable(path, "", ",", "dados")
		if err != nil {
			t.Fatal(err)
		}
		if table.rows[0][1] != "2026-12-01" || table.rows[0][2] != "2026-12-01 18:00:00" {
			t.Errorf("in zone %s: unexpected values %q, %q", zone, table.rows[0][1], table.rows[0][2])
		}
	}
}

func TestCompareXLSXDateDisplayFormatsMatch(t *testing.T) {
	makeBook := func(name, format string) string {
		path, file := newStyledXLSX(t, name)
		setXLSXCell(t, file, "dados", "A1", "id", 0)
		setXLSXCell(t, file, "dados", "B1", "data", 0)
		style := newXLSXCustomStyle(t, file, format)
		setXLSXCell(t, file, "dados", "A2", "A-001", 0)
		setXLSXCell(t, file, "dados", "B2", float64(46357), style)
		saveXLSX(t, path, file)
		return path
	}
	oldPath := makeBook("v1.xlsx", "dd/mm/yyyy")
	newPath := makeBook("v2.xlsx", "mm/dd/yyyy")
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "data", Type: "date"},
	}}

	cmp, err := CompareFiles(oldPath, newPath, schema, nil, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if cmp.HasChanges() {
		t.Errorf("dates with different display formats should compare equal, got %+v", cmp.Changed)
	}
}

func TestXLSXTextDateCellsAreStillValidatedAgainstFormats(t *testing.T) {
	path := writeXLSX(t, "texto.xlsx", []xlsxSheet{{"dados", [][]string{
		{"id", "data"},
		{"A-001", "01/02/2026"},
	}}})
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string", Required: true},
		{Name: "data", Type: "date", Required: true, Formats: []string{"02/01/2006"}},
	}}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Fatalf("text date matching the schema format should pass, got %+v", result.Issues)
	}

	schema.Columns[1].Formats = []string{"2006-01-02"}
	result, err = CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 1 || result.Issues[0].Rule != "invalid_date" || result.Issues[0].Value != "01/02/2026" {
		t.Errorf("expected text date outside formats to be invalid_date, got %+v", result.Issues)
	}
}
