package labcheck

import (
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeTempBytes(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func rulesOf(result *Result) map[string]bool {
	rules := make(map[string]bool)
	for _, issue := range result.Issues {
		rules[issue.Rule] = true
	}
	return rules
}

type xlsxSheet struct {
	name string
	rows [][]string
}

func writeXLSX(t *testing.T, name string, sheets []xlsxSheet) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	file := excelize.NewFile()
	defer file.Close()
	for i, sheet := range sheets {
		if i == 0 {
			if err := file.SetSheetName("Sheet1", sheet.name); err != nil {
				t.Fatal(err)
			}
		} else if _, err := file.NewSheet(sheet.name); err != nil {
			t.Fatal(err)
		}
		for r, row := range sheet.rows {
			for c, value := range row {
				cell, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					t.Fatal(err)
				}
				if err := file.SetCellValue(sheet.name, cell, value); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckFindsLabProblems(t *testing.T) {
	csvPath := writeTemp(t, "dados.csv", "amostra_id;coleta;temperatura_c;grupo\n"+
		"A-001;2026-12-01;24,5;controle\n"+
		"A-001;01/12/2026;25,0;controle\n"+ // duplicate id
		"A-002;2026-13-01;;tratamento\n"+ // invalid date, missing required
		"X9;2026-12-02;240;outro\n") // pattern, above max, not allowed

	schemaPath := writeTemp(t, "schema.json", `{
		"delimiter": ";",
		"decimal": ",",
		"columns": [
			{"name": "amostra_id", "type": "string", "required": true, "unique": true, "pattern": "^A-[0-9]+$"},
			{"name": "coleta", "type": "date", "required": true},
			{"name": "temperatura_c", "type": "number", "required": true, "min": -10, "max": 60},
			{"name": "grupo", "type": "string", "required": true, "allowed": ["controle", "tratamento"]}
		]
	}`)

	schema, err := LoadSchema(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}

	rules := rulesOf(result)
	for _, want := range []string{
		"duplicate_value", "invalid_date", "missing_required",
		"pattern_mismatch", "above_max", "value_not_allowed",
	} {
		if !rules[want] {
			t.Errorf("expected rule %q, got issues %+v", want, result.Issues)
		}
	}
	if result.Errors == 0 {
		t.Error("expected errors")
	}
	if result.Conformance >= 100 {
		t.Errorf("expected conformance below 100, got %v", result.Conformance)
	}
}

func TestCheckCleanFilePasses(t *testing.T) {
	csvPath := writeTemp(t, "ok.csv", "id,valor\n1,10\n2,20\n")
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "integer", Required: true, Unique: true},
		{Name: "valor", Type: "number", Required: true},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected a clean result, got %+v", result.Issues)
	}
	if result.Conformance != 100 {
		t.Errorf("expected 100%% conformance, got %v", result.Conformance)
	}
}

func TestCheckReadsXLSXSheets(t *testing.T) {
	header := []string{"amostra_id", "coleta", "temperatura_c", "grupo"}
	path := writeXLSX(t, "dados.xlsx", []xlsxSheet{
		{"dados", [][]string{
			header,
			{"A-001", "2026-12-01", "24,5", "controle"},
			{"A-001", "01/12/2026", "25,0", "controle"},
			{"A-002", "2026-13-01", "", "tratamento"},
			{"X9", "2026-12-02", "240", "outro"},
		}},
		{"limpo", [][]string{
			header,
			{"A-001", "2026-12-01", "24,5", "controle"},
			{"A-002", "2026-12-02", "25,0", "tratamento"},
		}},
	})

	schema := &Schema{
		Decimal: ",",
		Columns: []Column{
			{Name: "amostra_id", Type: "string", Required: true, Unique: true, Pattern: "^A-[0-9]+$"},
			{Name: "coleta", Type: "date", Required: true},
			{Name: "temperatura_c", Type: "number", Required: true, Min: floatPtr(-10), Max: floatPtr(60)},
			{Name: "grupo", Type: "string", Required: true, Allowed: []string{"controle", "tratamento"}},
		},
	}

	result, err := CheckFile(path, schema)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"duplicate_value", "invalid_date", "missing_required",
		"pattern_mismatch", "above_max", "value_not_allowed",
	} {
		if !rulesOf(result)[want] {
			t.Errorf("expected rule %q, got issues %+v", want, result.Issues)
		}
	}

	clean, err := CheckFileSheet(path, schema, "limpo")
	if err != nil {
		t.Fatal(err)
	}
	if clean.Rows != 2 || clean.Errors != 0 || clean.Warnings != 0 {
		t.Errorf("expected clean sheet with 2 rows, got %+v", clean)
	}

	profile, err := ProfileFileSheet(path, "limpo")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Rows != 2 || len(profile.Columns) != 4 {
		t.Errorf("unexpected profile: %+v", profile)
	}
	if _, err := ProfileFileSheet(path, "nao_existe"); err == nil {
		t.Error("expected an error for an unknown sheet")
	}
	if _, err := CheckFileSheet(path, schema, "nao_existe"); err == nil {
		t.Error("expected an error for an unknown sheet")
	}
}

func TestCheckXLSXPadsTrailingBlanks(t *testing.T) {
	path := writeXLSX(t, "faltante.xlsx", []xlsxSheet{{
		"dados",
		[][]string{
			{"amostra_id", "coleta", "temperatura_c", "grupo"},
			{"A-001", "2026-12-01", "24,5"},
		},
	}})
	schema := &Schema{Decimal: ",", Columns: []Column{
		{Name: "amostra_id", Type: "string", Required: true},
		{Name: "coleta", Type: "date", Required: true},
		{Name: "temperatura_c", Type: "number", Required: true},
		{Name: "grupo", Type: "string", Required: true},
	}}

	result, err := CheckFile(path, schema)
	if err != nil {
		t.Fatal(err)
	}
	if rulesOf(result)["missing_required"] != true {
		t.Errorf("expected missing_required for trailing blank cell, got %+v", result.Issues)
	}
	if rulesOf(result)["ragged_row"] {
		t.Errorf("did not expect ragged_row for padded XLSX row, got %+v", result.Issues)
	}
}

func TestCheckXLSXNumericCellsUseSchemaDecimal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "numeros.xlsx")
	file := excelize.NewFile()
	defer file.Close()
	if err := file.SetSheetName("Sheet1", "dados"); err != nil {
		t.Fatal(err)
	}
	dateFmt := "yyyy-mm-dd"
	dateStyle, err := file.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt})
	if err != nil {
		t.Fatal(err)
	}
	numFmt := "#,##0.00"
	numStyle, err := file.NewStyle(&excelize.Style{CustomNumFmt: &numFmt})
	if err != nil {
		t.Fatal(err)
	}

	header := []string{"amostra_id", "coleta", "peso_g", "grupo"}
	for c, value := range header {
		cell, _ := excelize.CoordinatesToCellName(c+1, 1)
		if err := file.SetCellValue("dados", cell, value); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		id     string
		date   time.Time
		peso   float64
		grupo  string
		styled bool
	}{
		{"A-001", time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), 24.5, "controle", false},
		{"A-002", time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), 1234.5, "tratamento", true},
		{"A-003", time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), 25.0, "controle", false},
	}
	for i, row := range rows {
		r := i + 2
		file.SetCellValue("dados", "A"+strconv.Itoa(r), row.id)
		file.SetCellValue("dados", "B"+strconv.Itoa(r), row.date)
		file.SetCellStyle("dados", "B"+strconv.Itoa(r), "B"+strconv.Itoa(r), dateStyle)
		file.SetCellValue("dados", "C"+strconv.Itoa(r), row.peso)
		if row.styled {
			file.SetCellStyle("dados", "C"+strconv.Itoa(r), "C"+strconv.Itoa(r), numStyle)
		}
		file.SetCellValue("dados", "D"+strconv.Itoa(r), row.grupo)
	}
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}

	schema := &Schema{
		Decimal: ",",
		Columns: []Column{
			{Name: "amostra_id", Type: "string", Required: true, Unique: true, Pattern: "^A-[0-9]+$"},
			{Name: "coleta", Type: "date", Required: true, Formats: []string{"2006-01-02"}},
			{Name: "peso_g", Type: "number", Required: true, Min: floatPtr(20), Max: floatPtr(2000)},
			{Name: "grupo", Type: "string", Required: true, Allowed: []string{"controle", "tratamento"}},
		},
	}
	result, err := CheckFileSheet(path, schema, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected clean numeric XLSX result, got %+v", result.Issues)
	}

	profile, err := ProfileFileSheet(path, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if profile.Columns[2].Type != "number" || profile.Columns[2].Min == nil || *profile.Columns[2].Min != 24.5 {
		t.Errorf("unexpected numeric profile: %+v", profile.Columns[2])
	}
}

func TestSheetRejectedForCSV(t *testing.T) {
	csvPath := writeTemp(t, "ok.csv", "id,valor\n1,10\n")
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "integer", Required: true},
		{Name: "valor", Type: "number", Required: true},
	}}
	if _, err := CheckFileSheet(csvPath, schema, "Sheet1"); err == nil {
		t.Error("expected an error when using a sheet with CSV")
	}
	if _, err := ProfileFileSheet(csvPath, "Sheet1"); err == nil {
		t.Error("expected an error when using a sheet with CSV")
	}
}

func floatPtr(v float64) *float64 { return &v }

func TestLoadSchemaYAMLMatchesJSON(t *testing.T) {
	jsonPath := writeTemp(t, "schema.json", `{
		"delimiter": ";",
		"decimal": ",",
		"missing_values": ["NA"],
		"columns": [
			{"name": "amostra_id", "type": "string", "required": true, "unique": true, "pattern": "^A-[0-9]+$"},
			{"name": "coleta", "type": "date", "required": true, "formats": ["2006-01-02", "02/01/2006"]},
			{"name": "temperatura_c", "type": "number", "required": true, "min": -10, "max": 60},
			{"name": "grupo", "type": "string", "required": true, "allowed": ["controle", "tratamento"]}
		],
		"unique_keys": [["amostra_id", "coleta"]]
	}`)
	yamlContent := `delimiter: ";"
decimal: ","
missing_values:
  - "NA"
columns:
  - name: amostra_id
    type: string
    required: true
    unique: true
    pattern: "^A-[0-9]+$"
  - name: coleta
    type: date
    required: true
    formats:
      - "2006-01-02"
      - "02/01/2006"
  - name: temperatura_c
    type: number
    required: true
    min: -10
    max: 60
  - name: grupo
    type: string
    required: true
    allowed:
      - controle
      - tratamento
unique_keys:
  - [amostra_id, coleta]
`
	yamlPath := writeTemp(t, "schema.yaml", yamlContent)
	ymlPath := writeTemp(t, "schema.yml", yamlContent)

	jsonSchema, err := LoadSchema(jsonPath)
	if err != nil {
		t.Fatal(err)
	}
	yamlSchema, err := LoadSchema(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(jsonSchema, yamlSchema) {
		t.Errorf("YAML schema differs from JSON schema:\nJSON: %+v\nYAML: %+v", jsonSchema, yamlSchema)
	}
	if _, err := LoadSchema(ymlPath); err != nil {
		t.Errorf("expected .yml schema to load, got %v", err)
	}

	csvPath := writeTemp(t, "dados.csv", "amostra_id;coleta;temperatura_c;grupo\n"+
		"A-001;2026-12-01;24,5;controle\n"+
		"A-002;01/12/2026;70;outro\n")
	jsonResult, err := CheckFile(csvPath, jsonSchema)
	if err != nil {
		t.Fatal(err)
	}
	yamlResult, err := CheckFile(csvPath, yamlSchema)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(jsonResult, yamlResult) {
		t.Errorf("JSON and YAML schemas produced different results:\nJSON: %+v\nYAML: %+v", jsonResult, yamlResult)
	}
}

func TestLoadSchemaRejectsInvalidYAML(t *testing.T) {
	path := writeTemp(t, "schema.yaml", "columns: [\n")
	if _, err := LoadSchema(path); err == nil {
		t.Error("expected an error for invalid YAML")
	}
}

func TestCrossFieldRules(t *testing.T) {
	csvPath := writeTemp(t, "estudo.csv", "id;inicio;fim;inicial;final\n"+
		"1;2026-01-10;2026-01-12;10;12\n"+
		"2;2026-01-20;2026-01-18;10;11\n"+
		"3;2026-01-22;2026-01-25;14;13\n"+
		"4;2026-01-25;;10;12\n"+
		"5;2026-01-25;2026-01-26;NA;12\n")
	yamlPath := writeTemp(t, "rules.yaml", `delimiter: ";"
columns:
  - name: id
    type: integer
  - name: inicio
    type: date
    formats: ["2006-01-02"]
  - name: fim
    type: date
    formats: ["2006-01-02"]
  - name: inicial
    type: number
  - name: final
    type: number
cross_field_rules:
  - name: fim_apos_inicio
    left: fim
    operator: ">="
    right: inicio
  - name: final_nao_diminui
    left: final
    operator: ">="
    right: inicial
`)
	jsonPath := writeTemp(t, "rules.json", `{
		"delimiter": ";",
		"columns": [
			{"name": "id", "type": "integer"},
			{"name": "inicio", "type": "date", "formats": ["2006-01-02"]},
			{"name": "fim", "type": "date", "formats": ["2006-01-02"]},
			{"name": "inicial", "type": "number"},
			{"name": "final", "type": "number"}
		],
		"cross_field_rules": [
			{"name": "fim_apos_inicio", "left": "fim", "operator": ">=", "right": "inicio"},
			{"name": "final_nao_diminui", "left": "final", "operator": ">=", "right": "inicial"}
		]
	}`)

	for _, schemaPath := range []string{yamlPath, jsonPath} {
		schema, err := LoadSchema(schemaPath)
		if err != nil {
			t.Fatal(err)
		}
		result, err := CheckFile(csvPath, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Errors != 2 || result.Warnings != 0 {
			t.Fatalf("%s: expected 2 errors and no warnings, got %+v", schemaPath, result.Issues)
		}
		if result.Issues[0].Rule != "cross_field_violation" ||
			result.Issues[0].Line != 3 ||
			result.Issues[0].Column != "fim" ||
			result.Issues[0].Value != "2026-01-18" {
			t.Errorf("%s: unexpected first issue: %+v", schemaPath, result.Issues[0])
		}
		if result.Issues[1].Rule != "cross_field_violation" ||
			result.Issues[1].Line != 4 ||
			result.Issues[1].Column != "final" ||
			result.Issues[1].Value != "13" {
			t.Errorf("%s: unexpected second issue: %+v", schemaPath, result.Issues[1])
		}
	}

	cleanPath := writeTemp(t, "limpo.csv", "id;inicio;fim;inicial;final\n1;2026-01-10;2026-01-10;10;10\n")
	schema, err := LoadSchema(yamlPath)
	if err != nil {
		t.Fatal(err)
	}
	clean, err := CheckFile(cleanPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if clean.Errors != 0 || clean.Warnings != 0 {
		t.Errorf("expected clean cross-field result, got %+v", clean.Issues)
	}
}

func TestCompareValuesOperators(t *testing.T) {
	tests := []struct {
		op   string
		cmp  int
		want bool
	}{
		{">", 1, true}, {">", 0, false},
		{">=", 0, true}, {">=", -1, false},
		{"<", -1, true}, {"<", 0, false},
		{"<=", 0, true}, {"<=", 1, false},
		{"==", 0, true}, {"==", 1, false},
		{"!=", 1, true}, {"!=", 0, false},
	}
	for _, tc := range tests {
		if got := compareValues(tc.op, tc.cmp); got != tc.want {
			t.Errorf("compareValues(%q, %d) = %v, want %v", tc.op, tc.cmp, got, tc.want)
		}
	}
}

func TestUnitMixupWarnsOnHigherCluster(t *testing.T) {
	csvPath := writeTemp(t, "peso.csv", "id;peso_g\n"+
		"1;12,5\n"+
		"2;13,0\n"+
		"3;12,8\n"+
		"4;12500\n"+
		"5;13,2\n")
	schema := &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "peso_g", Type: "number", Min: floatPtr(0)},
		},
	}
	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 1 {
		t.Fatalf("expected 0 errors and 1 warning, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Severity != "warning" || issue.Rule != "possible_unit_mixup" ||
		issue.Line != 5 || issue.Column != "peso_g" || issue.Value != "12500" {
		t.Errorf("unexpected issue: %+v", issue)
	}
	if !strings.Contains(issue.Message, "larger") {
		t.Errorf("expected larger direction in message, got %q", issue.Message)
	}
}

func TestUnitMixupWarnsOnLowerCluster(t *testing.T) {
	csvPath := writeTemp(t, "peso.csv", "id;peso_g\n"+
		"1;12500\n"+
		"2;13000\n"+
		"3;12800\n"+
		"4;13\n"+
		"5;13,2\n")
	schema := &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "peso_g", Type: "number", Min: floatPtr(0)},
		},
	}
	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 2 {
		t.Fatalf("expected 0 errors and 2 warnings, got %+v", result.Issues)
	}
	for _, issue := range result.Issues {
		if issue.Rule != "possible_unit_mixup" || issue.Severity != "warning" {
			t.Errorf("unexpected issue: %+v", issue)
		}
		if !strings.Contains(issue.Message, "smaller") {
			t.Errorf("expected smaller direction in message, got %q", issue.Message)
		}
	}
}

func TestUnitMixupDetectsHundredFoldGap(t *testing.T) {
	csvPath := writeTemp(t, "peso.csv", "id;peso_g\n1;10\n2;10\n3;1000\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "peso_g", Type: "number"},
		},
	}
	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 1 {
		t.Fatalf("expected 0 errors and 1 warning, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "possible_unit_mixup" || issue.Line != 4 || issue.Value != "1000" {
		t.Errorf("unexpected issue: %+v", issue)
	}
	if !strings.Contains(issue.Message, "100x larger") {
		t.Errorf("expected 100x larger in message, got %q", issue.Message)
	}
}

func TestUnitMixupSkipsBalancedClusters(t *testing.T) {
	csvPath := writeTemp(t, "peso.csv", "id;peso_g\n1;10\n2;20\n3;30\n4;10000\n5;20000\n6;30000\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "peso_g", Type: "number"},
		},
	}
	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 || result.Warnings != 0 {
		t.Errorf("expected no warnings for balanced clusters, got %+v", result.Issues)
	}
}

func TestLoadSchemaRejectsBadCrossFieldRule(t *testing.T) {
	base := func(rules string) string {
		return `{"columns":[` +
			`{"name":"inicio","type":"date"},` +
			`{"name":"fim","type":"date"},` +
			`{"name":"peso","type":"number"},` +
			`{"name":"grupo","type":"string"}],` +
			`"cross_field_rules":` + rules + `}`
	}
	cases := map[string]string{
		"unknown column":   `[{"left":"fim","operator":">=","right":"ausente"}]`,
		"unknown operator": `[{"left":"fim","operator":"~","right":"inicio"}]`,
		"mismatched types": `[{"left":"fim","operator":">=","right":"peso"}]`,
		"string column":    `[{"left":"grupo","operator":"==","right":"grupo"}]`,
	}
	for name, rules := range cases {
		path := writeTemp(t, "bad.json", base(rules))
		if _, err := LoadSchema(path); err == nil {
			t.Errorf("%s: expected a schema error", name)
		}
	}
}

func TestProfileInfersTypes(t *testing.T) {
	csvPath := writeTemp(t, "dados.csv", "id;temperatura;grupo\n1;24,5;controle\n2;25,0;tratamento\n")

	profile, err := ProfileFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(profile.Columns) != 3 {
		t.Fatalf("expected 3 columns, got %d", len(profile.Columns))
	}
	if profile.Columns[0].Type != "integer" {
		t.Errorf("id should be integer, got %s", profile.Columns[0].Type)
	}
	if profile.Columns[1].Type != "number" {
		t.Errorf("temperatura should be number, got %s", profile.Columns[1].Type)
	}
	if profile.Columns[2].Type != "string" {
		t.Errorf("grupo should be string, got %s", profile.Columns[2].Type)
	}
}

func TestLoadSchemaRejectsInvalidColumnsAndKeys(t *testing.T) {
	cases := map[string]string{
		"empty column name":  `{"columns":[{"name":"","type":"string"}]}`,
		"duplicate column":   `{"columns":[{"name":"id","type":"string"},{"name":"id","type":"number"}]}`,
		"min above max":      `{"columns":[{"name":"valor","type":"number","min":10,"max":5}]}`,
		"bad delimiter":      `{"delimiter":"|","columns":[{"name":"id","type":"string"}]}`,
		"bad decimal":        `{"decimal":";","columns":[{"name":"id","type":"string"}]}`,
		"empty unique key":   `{"columns":[{"name":"id","type":"string"}],"unique_keys":[[]]}`,
		"unknown unique key": `{"columns":[{"name":"id","type":"string"}],"unique_keys":[["id","coleta"]]}`,
	}
	for name, content := range cases {
		path := writeTemp(t, "bad.json", content)
		if _, err := LoadSchema(path); err == nil {
			t.Errorf("%s: expected a schema error", name)
		}
	}
}

func TestParseNumberFormats(t *testing.T) {
	tests := []struct {
		decimal string
		value   string
		want    float64
		wantErr bool
	}{
		{"", "1234.56", 1234.56, false},
		{"", "24,5", 24.5, false},
		{"", "1.234,56", 1234.56, false},
		{"", "1,234.56", 0, true},
		{",", "24,5", 24.5, false},
		{",", "1.234,56", 1234.56, false},
		{",", "1.234", 1234, false},
		{",", "1,234.56", 0, true},
		{".", "1.234", 1.234, false},
		{".", "24,5", 0, true},
	}
	for _, tc := range tests {
		schema := &Schema{Decimal: tc.decimal}
		got, err := schema.parseNumber(tc.value)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseNumber(%q, decimal %q) = %v, want error", tc.value, tc.decimal, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseNumber(%q, decimal %q): %v", tc.value, tc.decimal, err)
			continue
		}
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("parseNumber(%q, decimal %q) = %v, want %v", tc.value, tc.decimal, got, tc.want)
		}
	}
}

func TestParseNumberRejectsInvalidThousandsGrouping(t *testing.T) {
	tests := []struct {
		decimal string
		value   string
		want    float64
		wantErr bool
	}{
		{",", "1.234", 1234, false},
		{",", "1.234,5", 1234.5, false},
		{",", "-12.345.678,9", -12345678.9, false},
		{",", "12,5", 12.5, false},
		{",", "-0,75", -0.75, false},
		{",", "12.5", 0, true},
		{",", "0.75", 0, true},
		{",", "0.750", 0, true},
		{",", "1.23,4", 0, true},
		{",", "1..234", 0, true},
		{",", "1234.567", 0, true},
		{".", "12,5", 0, true},
		{".", "1,234.56", 0, true},
		{"", "1.234,56", 1234.56, false},
		{"", "12.5", 12.5, false},
		{"", "0.75", 0.75, false},
		{"", "1.23,4", 0, true},
		{"", "1234.567,8", 0, true},
	}
	for _, tc := range tests {
		schema := &Schema{Decimal: tc.decimal}
		got, err := schema.parseNumber(tc.value)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseNumber(%q, decimal %q) = %v, want error", tc.value, tc.decimal, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseNumber(%q, decimal %q): %v", tc.value, tc.decimal, err)
			continue
		}
		if math.Abs(got-tc.want) > 1e-9*math.Max(1, math.Abs(tc.want)) {
			t.Errorf("parseNumber(%q, decimal %q) = %v, want %v", tc.value, tc.decimal, got, tc.want)
		}
	}
}

func TestCheckReportsInvalidThousandsGrouping(t *testing.T) {
	csvPath := writeTemp(t, "grouping.csv", "id;valor\n"+
		"1;12.5\n"+
		"2;1.234,5\n"+
		"3;0.75\n"+
		"4;1.23,4\n")
	schema := &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "valor", Type: "number"},
		},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 3 || result.Warnings != 0 {
		t.Fatalf("expected 3 errors and no warnings, got %+v", result.Issues)
	}
	want := []Issue{
		{Severity: "error", Rule: "invalid_number", Line: 2, Column: "valor", Value: "12.5"},
		{Severity: "error", Rule: "invalid_number", Line: 4, Column: "valor", Value: "0.75"},
		{Severity: "error", Rule: "invalid_number", Line: 5, Column: "valor", Value: "1.23,4"},
	}
	for i, wantIssue := range want {
		got := result.Issues[i]
		if got.Severity != wantIssue.Severity || got.Rule != wantIssue.Rule ||
			got.Line != wantIssue.Line || got.Column != wantIssue.Column || got.Value != wantIssue.Value {
			t.Errorf("issue %d = %+v, want %+v", i, got, wantIssue)
		}
	}
}

func TestParseNumberRejectsNonFinite(t *testing.T) {
	values := []string{
		"NaN", "nan", "NAN",
		"Inf", "inf", "+Inf", "-Inf", "+inf", "-INF",
		"Infinity", "infinity", "INFINITY", "+Infinity", "-Infinity",
	}
	for _, decimal := range []string{"", ",", "."} {
		for _, value := range values {
			schema := &Schema{Decimal: decimal}
			if got, err := schema.parseNumber(value); err == nil {
				t.Errorf("parseNumber(%q, decimal %q) = %v, want error", value, decimal, got)
			}
		}
	}
}

func TestCheckRejectsNonFiniteAsInvalidNumber(t *testing.T) {
	csvPath := writeTemp(t, "nonfinite.csv", "id,valor\n"+
		"1,10\n"+
		"2,NaN\n"+
		"3,Inf\n"+
		"4,50\n"+
		"5,-Inf\n"+
		"6,Infinity\n")
	schema := &Schema{
		Delimiter: ",",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "valor", Type: "number", Min: floatPtr(-100), Max: floatPtr(100)},
		},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 4 || result.Warnings != 0 {
		t.Fatalf("expected 4 errors and no warnings, got %+v", result.Issues)
	}
	want := []Issue{
		{Severity: "error", Rule: "invalid_number", Line: 3, Column: "valor", Value: "NaN"},
		{Severity: "error", Rule: "invalid_number", Line: 4, Column: "valor", Value: "Inf"},
		{Severity: "error", Rule: "invalid_number", Line: 6, Column: "valor", Value: "-Inf"},
		{Severity: "error", Rule: "invalid_number", Line: 7, Column: "valor", Value: "Infinity"},
	}
	for i, wantIssue := range want {
		got := result.Issues[i]
		if got.Severity != wantIssue.Severity || got.Rule != wantIssue.Rule ||
			got.Line != wantIssue.Line || got.Column != wantIssue.Column || got.Value != wantIssue.Value {
			t.Errorf("issue %d = %+v, want %+v", i, got, wantIssue)
		}
	}
}

func TestCheckNonFiniteValuesStayOutOfStatistics(t *testing.T) {
	csvPath := writeTemp(t, "stats.csv", "id;valor\n"+
		"1;10\n"+
		"2;10\n"+
		"3;11\n"+
		"4;12\n"+
		"5;NaN\n"+
		"6;Inf\n"+
		"7;13\n"+
		"8;14\n"+
		"9;10.5\n"+
		"10;11.5\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "valor", Type: "number"},
		},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 2 || result.Warnings != 0 {
		t.Fatalf("expected 2 invalid_number errors and no statistical warnings, got %+v", result.Issues)
	}
	for _, issue := range result.Issues {
		if issue.Rule != "invalid_number" || issue.Severity != "error" {
			t.Errorf("unexpected non-finite issue: %+v", issue)
		}
		if issue.Line != 6 && issue.Line != 7 {
			t.Errorf("unexpected issue line for non-finite values: %+v", issue)
		}
	}
}

func TestProfileDoesNotTreatNonFiniteValuesAsNumbers(t *testing.T) {
	csvPath := writeTemp(t, "nan.csv", "id;valor\n1;10\n2;20\n3;NaN\n4;Inf\n")
	profile, err := ProfileFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	col := profile.Columns[1]
	if col.Type != "string" {
		t.Errorf("column with NaN/Inf should not be inferred as number, got %s", col.Type)
	}
	if col.Min != nil || col.Max != nil || col.Mean != nil {
		t.Errorf("non-finite values produced statistics: %+v", col)
	}
}

func TestLoadSchemaRejectsNonFiniteBounds(t *testing.T) {
	cases := []struct {
		name  string
		file  string
		field string
		body  string
	}{
		{"yaml min nan", "min.yaml", "min", "columns:\n  - name: valor\n    type: number\n    min: .nan\n"},
		{"yaml max inf", "max.yaml", "max", "columns:\n  - name: valor\n    type: number\n    max: .inf\n"},
		{"yaml min neg inf", "neginf.yaml", "min", "columns:\n  - name: valor\n    type: number\n    min: -.inf\n"},
	}
	for _, tc := range cases {
		path := writeTemp(t, tc.file, tc.body)
		_, err := LoadSchema(path)
		if err == nil {
			t.Errorf("%s: expected a schema error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: expected error to mention %q, got %v", tc.name, tc.field, err)
		}
	}
}

func TestMissingMarkersStillMissingAfterNonFiniteRejection(t *testing.T) {
	csvPath := writeTemp(t, "missing.csv", "id;valor\n"+
		"1;NA\n"+
		"2;N/A\n"+
		"3;null\n"+
		"4;NaN\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "valor", Type: "number", Required: true},
		},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 4 || result.Warnings != 0 {
		t.Fatalf("expected 3 missing_required and 1 invalid_number, got %+v", result.Issues)
	}
	for _, issue := range result.Issues[:3] {
		if issue.Rule != "missing_required" || issue.Line < 2 || issue.Line > 4 {
			t.Errorf("expected missing_required on lines 2-4, got %+v", issue)
		}
	}
	last := result.Issues[3]
	if last.Rule != "invalid_number" || last.Line != 5 || last.Value != "NaN" {
		t.Errorf("expected invalid_number for NaN on line 5, got %+v", last)
	}
}

func TestLoadSchemaRejectsUnknownFields(t *testing.T) {
	cases := []struct {
		name  string
		file  string
		field string
		body  string
	}{
		{
			"json top-level", "top.json", "unknown_top",
			`{"unknown_top": true, "columns":[{"name":"id","type":"string"}]}`,
		},
		{
			"json column", "column.json", "requird",
			`{"columns":[{"name":"id","type":"string","requird":true}]}`,
		},
		{
			"json cross-field", "cross.json", "typo",
			`{"columns":[{"name":"a","type":"number"},{"name":"b","type":"number"}],` +
				`"cross_field_rules":[{"left":"a","operator":">","right":"b","typo":true}]}`,
		},
		{
			"yaml top-level", "top.yaml", "unknown_top",
			"unknown_top: true\ncolumns:\n  - name: id\n    type: string\n",
		},
		{
			"yaml column", "column.yaml", "requird",
			"columns:\n  - name: id\n    type: string\n    requird: true\n",
		},
		{
			"yaml cross-field", "cross.yaml", "typo",
			"columns:\n  - name: a\n    type: number\n  - name: b\n    type: number\n" +
				"cross_field_rules:\n  - left: a\n    operator: \">\"\n    right: b\n    typo: true\n",
		},
	}
	for _, tc := range cases {
		path := writeTemp(t, tc.file, tc.body)
		_, err := LoadSchema(path)
		if err == nil {
			t.Errorf("%s: expected an unknown-field schema error", tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: expected error to mention %q, got %v", tc.name, tc.field, err)
		}
	}
}

func TestSuggestedSchemaFromProfileLoads(t *testing.T) {
	csvPath := writeTemp(t, "profile.csv", "id;temperature;group\n"+
		"1;24,5;control\n"+
		"2;25,0;treatment\n")
	profile, err := ProfileFile(csvPath)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := RenderProfile(profile, "json")
	if err != nil {
		t.Fatal(err)
	}
	var output struct {
		Schema json.RawMessage `json:"suggested_schema"`
	}
	if err := json.Unmarshal([]byte(rendered), &output); err != nil {
		t.Fatal(err)
	}
	if len(output.Schema) == 0 {
		t.Fatal("profile JSON did not include suggested_schema")
	}
	schemaPath := writeTemp(t, "suggested.json", string(output.Schema))
	schema, err := LoadSchema(schemaPath)
	if err != nil {
		t.Fatalf("suggested schema was rejected: %v", err)
	}
	if len(schema.Columns) != 3 {
		t.Errorf("expected 3 columns from suggested schema, got %+v", schema.Columns)
	}
}

func TestCSVRejectsInvalidUTF8(t *testing.T) {
	cases := []struct {
		name    string
		content []byte
		line    int
	}{
		{"header", []byte("id;nome\xff\n1;Ana\n"), 1},
		{"second line", []byte("id;nome\n1;Jo\xe3o\n"), 2},
		{"third line", []byte("id;nome\n1;Ana\n2;Jos\xe9\n"), 3},
	}
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "string"},
		},
	}
	for _, tc := range cases {
		path := writeTempBytes(t, tc.name+".csv", tc.content)
		_, err := CheckFile(path, schema)
		if err == nil {
			t.Errorf("%s: expected an error for non-UTF-8 CSV", tc.name)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, "line "+strconv.Itoa(tc.line)) {
			t.Errorf("%s: expected error to cite line %d, got %v", tc.name, tc.line, err)
		}
		if !strings.Contains(msg, "CSV UTF-8") {
			t.Errorf("%s: expected error to suggest CSV UTF-8, got %v", tc.name, err)
		}
	}
}

func TestProfileAndCompareRejectInvalidUTF8(t *testing.T) {
	badContent := []byte("id;nome\n1;Jo\xe3o\n")
	badPath := writeTempBytes(t, "bad.csv", badContent)
	goodPath := writeTempBytes(t, "good.csv", []byte("id;nome\n1;Ana\n"))
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string", Unique: true},
			{Name: "nome", Type: "string"},
		},
	}

	if _, err := ProfileFile(badPath); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("profile: expected invalid UTF-8 error citing line 2, got %v", err)
	}
	if _, err := CompareFiles(goodPath, badPath, schema, nil, ""); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("compare new: expected invalid UTF-8 error citing line 2, got %v", err)
	}
	if _, err := CompareFiles(badPath, goodPath, schema, nil, ""); err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Errorf("compare old: expected invalid UTF-8 error citing line 2, got %v", err)
	}
}

func TestCSVAcceptsUTF8BOM(t *testing.T) {
	content := append([]byte{0xEF, 0xBB, 0xBF}, []byte("id;nome\n1;João\n")...)
	path := writeTempBytes(t, "bom.csv", content)
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string", Required: true},
			{Name: "nome", Type: "string", Required: true},
		},
	}

	result, err := CheckFile(path, schema)
	if err != nil {
		t.Fatalf("UTF-8 BOM should be accepted: %v", err)
	}
	if result.Errors != 0 || result.Warnings != 0 || result.Rows != 1 || result.Columns != 2 {
		t.Errorf("unexpected BOM result: %+v", result)
	}
	if profile, err := ProfileFile(path); err != nil {
		t.Errorf("profile should accept UTF-8 BOM: %v", err)
	} else if len(profile.Columns) != 2 || profile.Columns[0].Name != "id" {
		t.Errorf("unexpected BOM profile: %+v", profile.Columns)
	}
}

func TestCheckQuotedHeaderAutoDelimiter(t *testing.T) {
	path := writeTemp(t, "nomes.csv", "\"nome, completo\";idade\nAna;30\n")
	schema := &Schema{Columns: []Column{
		{Name: "nome, completo", Type: "string"},
		{Name: "idade", Type: "integer"},
	}}
	result, err := CheckFile(path, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 1 || result.Columns != 2 || len(result.Issues) != 0 {
		t.Fatalf("expected one row with two columns and no issues, got %+v", result)
	}
}

func TestSniffDelimiter(t *testing.T) {
	for _, tc := range []struct {
		name, text, configured string
		want                   rune
	}{
		{"quoted commas", "\"a,b,c\";d\n\"x,y,z\";1\n", "", ';'},
		{"escaped quotes", "id,\"a\"\";b;c\"\n1,\"x;y;z\"\n", "", ','},
		{"quoted tabs", "\"a\tb\tc\";d\n1;\"x\ty\tz\"\n", "", ';'},
		{"tab and multiline header", "\"a,b\r\nc;d\"\tid\r\n\"x,y;z\"\t1\r\n", "", '\t'},
		{"ambiguous header", "city,state;id\nRecife,PE;1\nNatal;2\n", "", ';'},
		{"quoted data", "a,b;id\n\"x,y\";1\n\"z,w\";2\n", "", ';'},
		{"single column", "\"a;b;c\"\n\"x;y;z\"\n", "", ','},
		{"tie", "a,b;c\nx,y;z\n", "", ','},
		{"tie after ten records", "a,b;c\n" + strings.Repeat("x,y;z\n", 10) + "last;row\n", "", ','},
		{"header only", "a;b;c,d\n", "", ';'},
		{"ragged row", "a;b;c\n1;2\n", "", ';'},
		{"explicit comma", "a;b\nx;y\n", ",", ','},
		{"explicit semicolon", "a,b\nx,y\n", ";", ';'},
		{"explicit tab", "a,b\nx,y\n", "tab", '\t'},
		{"literal tab", "a,b\nx,y\n", "\t", '\t'},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := func() io.Reader { return strings.NewReader(tc.text) }
			if got := sniffCSVDelimiter(start, tc.configured); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckHeaderAndRowRules(t *testing.T) {
	csvPath := writeTemp(t, "estrutura.csv", "id;id;extra\n"+
		"1;2;ok\n"+
		"3;4\n"+
		"5;6;ok\n"+
		"1;2;ok\n")
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string"},
		{Name: "ausente", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	byRule := make(map[string]Issue)
	for _, issue := range result.Issues {
		byRule[issue.Rule] = issue
	}
	for _, want := range []string{
		"duplicate_header", "missing_column", "unexpected_column",
		"ragged_row", "duplicate_row",
	} {
		if _, ok := byRule[want]; !ok {
			t.Errorf("expected rule %q, got issues %+v", want, result.Issues)
		}
	}
	if issue := byRule["duplicate_header"]; issue.Line != 1 || issue.Column != "id" || issue.Severity != "error" {
		t.Errorf("unexpected duplicate_header issue: %+v", issue)
	}
	if issue := byRule["missing_column"]; issue.Line != 1 || issue.Column != "ausente" || issue.Severity != "error" {
		t.Errorf("unexpected missing_column issue: %+v", issue)
	}
	if issue := byRule["unexpected_column"]; issue.Line != 1 || issue.Column != "extra" || issue.Severity != "warning" {
		t.Errorf("unexpected unexpected_column issue: %+v", issue)
	}
	if issue := byRule["ragged_row"]; issue.Line != 3 || issue.Severity != "error" {
		t.Errorf("unexpected ragged_row issue: %+v", issue)
	}
	if issue := byRule["duplicate_row"]; issue.Line != 5 || issue.Severity != "warning" {
		t.Errorf("unexpected duplicate_row issue: %+v", issue)
	}
	if result.Errors != 3 || result.Warnings != 2 {
		t.Errorf("expected 3 errors and 2 warnings, got %d and %d", result.Errors, result.Warnings)
	}
}

func TestCheckFieldRules(t *testing.T) {
	csvPath := writeTemp(t, "campos.csv", "id;inteiro;valor;ativo;peso\n"+
		"1;1.5;abc;talvez; 20 \n"+
		"2;2;5;sim;30\n")
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string"},
		{Name: "inteiro", Type: "integer"},
		{Name: "valor", Type: "number", Min: floatPtr(10)},
		{Name: "ativo", Type: "boolean"},
		{Name: "peso", Type: "number"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	byRule := make(map[string]Issue)
	for _, issue := range result.Issues {
		byRule[issue.Rule] = issue
	}
	for _, want := range []string{
		"invalid_integer", "invalid_number", "invalid_boolean",
		"surrounding_spaces", "below_min",
	} {
		if _, ok := byRule[want]; !ok {
			t.Errorf("expected rule %q, got issues %+v", want, result.Issues)
		}
	}
	if issue := byRule["invalid_integer"]; issue.Line != 2 || issue.Column != "inteiro" || issue.Value != "1.5" {
		t.Errorf("unexpected invalid_integer issue: %+v", issue)
	}
	if issue := byRule["invalid_boolean"]; issue.Line != 2 || issue.Column != "ativo" {
		t.Errorf("unexpected invalid_boolean issue: %+v", issue)
	}
	if issue := byRule["surrounding_spaces"]; issue.Line != 2 || issue.Column != "peso" || issue.Severity != "warning" {
		t.Errorf("unexpected surrounding_spaces issue: %+v", issue)
	}
	if issue := byRule["below_min"]; issue.Line != 3 || issue.Column != "valor" || issue.Value != "5" {
		t.Errorf("unexpected below_min issue: %+v", issue)
	}
	if result.Errors != 4 || result.Warnings != 1 {
		t.Errorf("expected 4 errors and 1 warning, got %d and %d", result.Errors, result.Warnings)
	}
}

func TestCheckDuplicateUniqueKey(t *testing.T) {
	csvPath := writeTemp(t, "chave.csv", "id;coleta;valor\n"+
		"1;2026-01-01;10\n"+
		"1;2026-01-02;20\n"+
		"1;2026-01-01;30\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "coleta", Type: "date", Formats: []string{"2006-01-02"}},
			{Name: "valor", Type: "number"},
		},
		UniqueKeys: [][]string{{"id", "coleta"}},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 || result.Warnings != 0 {
		t.Fatalf("expected 1 error and no warnings, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "duplicate_key" || issue.Line != 4 || issue.Column != "id+coleta" || issue.Value != "1 + 2026-01-01" {
		t.Errorf("unexpected issue: %+v", issue)
	}
}

func TestCompositeKeyIsCollisionFree(t *testing.T) {
	tuples := [][]string{
		{"x\x1fy", "z"},
		{"x", "y\x1fz"},
		{"a\nb\x1fc", "d"},
		{"a\nb", "c\x1fd"},
		{"", ""},
		{"", "", ""},
		{"a", "bc"},
		{"ab", "c"},
		{"", "a"},
		{"a", ""},
		{"a:b", "c"},
		{"a", "b:c"},
		{"3:foo", "bar"},
		{"3:foobar"},
		{"foo"},
	}
	seen := make(map[string][]string, len(tuples))
	for _, parts := range tuples {
		key := compositeKey(parts)
		if previous, ok := seen[key]; ok && !reflect.DeepEqual(previous, parts) {
			t.Errorf("compositeKey collision: %q and %q both encode to %q", previous, parts, key)
		}
		seen[key] = parts
	}
}

func TestCheckCompositeKeyWithSeparatorsDoesNotCollide(t *testing.T) {
	csvPath := writeTemp(t, "chave_separador.csv", "id;nome;valor\n"+
		"\"x\x1fy\";z;1\n"+
		"x;\"y\x1fz\";2\n"+
		"\"a\nb\x1fc\";d;3\n"+
		"\"a\nb\";\"c\x1fd\";4\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "string"},
			{Name: "valor", Type: "number"},
		},
		UniqueKeys: [][]string{{"id", "nome"}},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 0 {
		t.Fatalf("expected no issues for distinct keys, got %+v", result.Issues)
	}
}

func TestCheckCompositeKeyReportsRealDuplicateWithSeparators(t *testing.T) {
	csvPath := writeTemp(t, "chave_duplicada.csv", "id;nome;valor\n"+
		"\"x\x1fy\";z;1\n"+
		"\"x\x1fy\";z;2\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "string"},
			{Name: "valor", Type: "number"},
		},
		UniqueKeys: [][]string{{"id", "nome"}},
	}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 1 || len(result.Issues) != 1 {
		t.Fatalf("expected one duplicate_key error, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "duplicate_key" || issue.Line != 3 || issue.Column != "id+nome" || issue.Value != "x\x1fy + z" {
		t.Errorf("unexpected issue: %+v", issue)
	}
}

func TestCheckDuplicateRowWithSeparatorsDoesNotCollide(t *testing.T) {
	csvPath := writeTemp(t, "linhas.csv", "a;b;c\n"+
		"\"x\x1fy\";z;\n"+
		"x;\"y\x1fz\";\n"+
		"\"a\nb\x1fc\";d;\n"+
		"\"a\nb\";\"c\x1fd\";\n")
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "a", Type: "string"},
		{Name: "b", Type: "string"},
		{Name: "c", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 0 {
		t.Fatalf("expected distinct rows to produce no issues, got %+v", result.Issues)
	}
}

func TestCheckDuplicateRowReportsRealDuplicateWithSeparators(t *testing.T) {
	csvPath := writeTemp(t, "linhas_duplicadas.csv", "a;b;c\n"+
		"\"x\x1fy\";z;\n"+
		"\"x\x1fy\";z;\n")
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "a", Type: "string"},
		{Name: "b", Type: "string"},
		{Name: "c", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Warnings != 1 || len(result.Issues) != 1 {
		t.Fatalf("expected one duplicate_row warning, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "duplicate_row" || issue.Line != 3 || !strings.Contains(issue.Message, "line 2") {
		t.Errorf("unexpected issue: %+v", issue)
	}
}

func TestCheckReportsPhysicalLinesForMultilineRecords(t *testing.T) {
	csvPath := writeTemp(t, "multiline.csv", "id;valor;nota\n"+ // line 1
		"1;10;\"linha1\nlinha2\"\n"+ // lines 2-3
		"1;abc;\"a\nb\nc\"\n"+ // lines 4-6
		"2;\"2\nx\";\"y\nz\"\n"+ // lines 7-9
		"3;abc;ok\n") // line 10
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "valor", Type: "number"},
		{Name: "nota", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if result.Rows != 4 || result.Errors != 4 || result.Conformance != 25 {
		t.Errorf("unexpected summary: rows=%d errors=%d conformance=%v", result.Rows, result.Errors, result.Conformance)
	}

	byRule := make(map[string][]Issue)
	for _, issue := range result.Issues {
		byRule[issue.Rule] = append(byRule[issue.Rule], issue)
	}
	duplicates := byRule["duplicate_value"]
	if len(duplicates) != 1 || duplicates[0].Line != 4 || !strings.Contains(duplicates[0].Message, "line 2") {
		t.Errorf("expected duplicate_value on line 4 citing line 2, got %+v", duplicates)
	}
	invalid := byRule["invalid_number"]
	wantLines := []int{4, 7, 10}
	wantValues := []string{"abc", "2\nx", "abc"}
	if len(invalid) != len(wantLines) {
		t.Fatalf("expected %d invalid_number issues, got %+v", len(wantLines), invalid)
	}
	for i := range wantLines {
		if invalid[i].Line != wantLines[i] || invalid[i].Value != wantValues[i] {
			t.Errorf("invalid_number %d = %+v, want line %d value %q", i, invalid[i], wantLines[i], wantValues[i])
		}
	}

	rendered, err := Render(result, "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded Result
	if err := json.Unmarshal([]byte(rendered), &decoded); err != nil {
		t.Fatal(err)
	}
	wantJSONLines := []int{4, 4, 7, 10}
	if len(decoded.Issues) != len(wantJSONLines) {
		t.Fatalf("expected %d JSON issues, got %+v", len(wantJSONLines), decoded.Issues)
	}
	for i, want := range wantJSONLines {
		if decoded.Issues[i].Line != want {
			t.Errorf("JSON issue %d line = %d, want %d: %+v", i, decoded.Issues[i].Line, want, decoded.Issues[i])
		}
	}
}

func TestCheckReportsPhysicalLinesWithCRLFMultilineRecords(t *testing.T) {
	csvPath := writeTemp(t, "crlf.csv", "id;nota\r\n"+
		"1;\"l1\r\nl2\"\r\n"+ // lines 2-3
		"1;\"l3\r\nl4\"\r\n"+ // lines 4-5
		"2;ok\r\n") // line 6
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "nota", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 1 {
		t.Fatalf("expected one duplicate_value issue, got %+v", result.Issues)
	}
	issue := result.Issues[0]
	if issue.Rule != "duplicate_value" || issue.Line != 4 || !strings.Contains(issue.Message, "line 2") {
		t.Errorf("unexpected issue: %+v", issue)
	}
}

func TestCheckReportsPhysicalLinesAfterMultilineHeader(t *testing.T) {
	csvPath := writeTemp(t, "header.csv", "id;\"nota\n\"\n"+ // header lines 1-2
		"1;\"l1\nl2\"\n"+ // lines 3-4
		"x;ok\n"+ // line 5
		"1;ok\n") // line 6
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "number", Unique: true},
		{Name: "nota", Type: "string"},
	}}

	result, err := CheckFile(csvPath, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Issues) != 2 {
		t.Fatalf("expected two issues, got %+v", result.Issues)
	}
	if issue := result.Issues[0]; issue.Rule != "invalid_number" || issue.Line != 5 || issue.Value != "x" {
		t.Errorf("unexpected invalid_number issue: %+v", issue)
	}
	if issue := result.Issues[1]; issue.Rule != "duplicate_value" || issue.Line != 6 || !strings.Contains(issue.Message, "line 3") {
		t.Errorf("unexpected duplicate_value issue: %+v", issue)
	}
}
