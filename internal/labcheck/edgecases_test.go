package labcheck

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"
)

func assertIssueFields(t *testing.T, result *Result, want []Issue) {
	t.Helper()
	if len(result.Issues) != len(want) {
		t.Fatalf("got %d issues, want %d:\ngot:  %+v\nwant: %+v", len(result.Issues), len(want), result.Issues, want)
	}
	for i, expected := range want {
		got := result.Issues[i]
		if got.Severity != expected.Severity || got.Rule != expected.Rule ||
			got.Line != expected.Line || got.Column != expected.Column || got.Value != expected.Value {
			t.Errorf("issue %d = %+v, want severity=%q rule=%q line=%d column=%q value=%q",
				i, got, expected.Severity, expected.Rule, expected.Line, expected.Column, expected.Value)
		}
	}
}

func TestEdgeQuotedFields(t *testing.T) {
	t.Run("embedded delimiters and escaped quotes", func(t *testing.T) {
		path := writeTemp(t, "quoted.csv", "id;nota;valor\n"+
			"A-1;\"contém; ponto e vírgula, e vírgula\";10\n"+
			"A-2;\"ele disse \"\"ok\"\"\";20\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string", Required: true, Unique: true},
			{Name: "nota", Type: "string"},
			{Name: "valor", Type: "number"},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 2 || result.Columns != 3 || len(result.Issues) != 0 {
			t.Fatalf("expected a clean 2x3 result, got %+v", result)
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 2 || len(profile.Columns) != 3 {
			t.Fatalf("unexpected profile: %+v", profile)
		}
		if profile.Columns[1].Unique != 2 || !contains(profile.Columns[1].TopValues, "ele disse \"ok\"") {
			t.Errorf("escaped quotes were not decoded in profile: %+v", profile.Columns[1])
		}
		if profile.Columns[2].Type != "integer" {
			t.Errorf("valor should profile as integer, got %q", profile.Columns[2].Type)
		}
	})

	t.Run("auto delimiter ignores quoted semicolons and commas", func(t *testing.T) {
		path := writeTemp(t, "quoted.csv", "\"nome;completo\",valor\n\"Silva; Ana, Bia\",10\n")
		schema := &Schema{Columns: []Column{
			{Name: "nome;completo", Type: "string"},
			{Name: "valor", Type: "integer"},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 1 || result.Columns != 2 || len(result.Issues) != 0 {
			t.Fatalf("expected a clean 1x2 result, got %+v", result)
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(profile.Columns) != 2 || profile.Columns[0].Name != "nome;completo" || profile.Columns[1].Name != "valor" {
			t.Errorf("unexpected profile columns: %+v", profile.Columns)
		}
	})

	t.Run("newlines inside quoted values", func(t *testing.T) {
		for _, lineEnding := range []struct{ name, sep string }{
			{"LF", "\n"},
			{"CRLF", "\r\n"},
		} {
			t.Run(lineEnding.name, func(t *testing.T) {
				content := "id;nota;valor" + lineEnding.sep +
					"1;\"linha1" + lineEnding.sep + "linha2\";abc" + lineEnding.sep +
					"2;ok;30" + lineEnding.sep
				path := writeTemp(t, "multiline.csv", content)
				schema := &Schema{Delimiter: ";", Columns: []Column{
					{Name: "id", Type: "string"},
					{Name: "nota", Type: "string"},
					{Name: "valor", Type: "number"},
				}}

				result, err := CheckFile(path, schema)
				if err != nil {
					t.Fatal(err)
				}
				if result.Rows != 2 || result.Columns != 3 {
					t.Fatalf("unexpected summary: %+v", result)
				}
				assertIssueFields(t, result, []Issue{
					{Severity: "error", Rule: "invalid_number", Line: 2, Column: "valor", Value: "abc"},
				})

				numeric := "id;valor" + lineEnding.sep +
					"1;\"10" + lineEnding.sep + "20\"" + lineEnding.sep
				numericPath := writeTemp(t, "multiline_number.csv", numeric)
				numericSchema := &Schema{Delimiter: ";", Columns: []Column{
					{Name: "id", Type: "string"},
					{Name: "valor", Type: "number"},
				}}
				numericResult, err := CheckFile(numericPath, numericSchema)
				if err != nil {
					t.Fatal(err)
				}
				assertIssueFields(t, numericResult, []Issue{
					{Severity: "error", Rule: "invalid_number", Line: 2, Column: "valor", Value: "10\n20"},
				})
			})
		}
	})
}

func TestEdgeUTF8AndBOM(t *testing.T) {
	t.Run("accents and combining characters are preserved", func(t *testing.T) {
		path := writeTemp(t, "utf8.csv", "id;nome;valor\n"+
			"1;João;10\n"+
			"2;Jose\u0301;20\n"+
			"3;José;30\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "nome", Type: "string", Unique: true},
			{Name: "valor", Type: "number"},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 3 || len(result.Issues) != 0 {
			t.Fatalf("expected a clean result, got %+v", result.Issues)
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		nome := profile.Columns[1]
		if nome.Unique != 3 {
			t.Errorf("expected three distinct raw values, got %d", nome.Unique)
		}
		for _, want := range []string{"João", "Jose\u0301", "José"} {
			if !contains(nome.TopValues, want) {
				t.Errorf("profile lost value %q: %+v", want, nome.TopValues)
			}
		}

		invalidPath := writeTemp(t, "combining.csv", "id;nome\n1;Jose\u0301\n")
		invalidSchema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "number"},
		}}
		invalid, err := CheckFile(invalidPath, invalidSchema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, invalid, []Issue{
			{Severity: "error", Rule: "invalid_number", Line: 2, Column: "nome", Value: "Jose\u0301"},
		})
	})

	t.Run("BOM is ignored regardless of line endings", func(t *testing.T) {
		withBOM := append([]byte{0xEF, 0xBB, 0xBF}, []byte("id;nome;valor\r\n1;João;10\r\n2;José;20\r\n")...)
		withoutBOM := []byte("id;nome;valor\n1;João;10\n2;José;20\n")
		bomPath := writeTempBytes(t, "bom.csv", withBOM)
		plainPath := writeTempBytes(t, "plain.csv", withoutBOM)
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string", Required: true, Unique: true},
			{Name: "nome", Type: "string", Required: true},
			{Name: "valor", Type: "number", Required: true},
		}}

		for _, path := range []string{bomPath, plainPath} {
			result, err := CheckFile(path, schema)
			if err != nil {
				t.Fatal(err)
			}
			if result.Rows != 2 || result.Columns != 3 || len(result.Issues) != 0 {
				t.Errorf("%s: expected a clean result, got %+v", path, result)
			}
			profile, err := ProfileFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(profile.Columns) != 3 || profile.Columns[0].Name != "id" || profile.Columns[1].Name != "nome" {
				t.Errorf("%s: unexpected profile columns: %+v", path, profile.Columns)
			}
		}

		comparison, err := CompareFiles(bomPath, plainPath, schema, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if comparison.HasChanges() || comparison.Unchanged != 2 {
			t.Errorf("BOM and CRLF should not create differences: %+v", comparison)
		}
	})

	t.Run("non-UTF-8 is rejected on first and last line", func(t *testing.T) {
		cases := []struct {
			name    string
			content []byte
			line    int
		}{
			{"first line", []byte("id;nome\xff\n1;Ana\n"), 1},
			{"last line without newline", []byte("id;nome\n1;Ana\n2;Jos\xe9"), 3},
			{"last line CRLF", []byte("id;nome\r\n1;Ana\r\n2;Jos\xe9\r\n"), 3},
			{"after multiline record", []byte("id;nota\n1;\"a\nb\"\n2;Jos\xe9\n"), 4},
		}
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "string"},
			{Name: "nota", Type: "string"},
		}}
		goodPath := writeTemp(t, "good.csv", "id;nome\n1;Ana\n")

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				path := writeTempBytes(t, "bad.csv", tc.content)
				lineText := "line " + strconv.Itoa(tc.line)

				check := func(label string, err error) {
					t.Helper()
					if err == nil {
						t.Fatalf("%s: expected a non-UTF-8 error", label)
					}
					msg := err.Error()
					if !strings.Contains(msg, "not valid UTF-8") || !strings.Contains(msg, lineText) || !strings.Contains(msg, "CSV UTF-8") {
						t.Errorf("%s: unexpected error: %v", label, err)
					}
				}

				_, err := CheckFile(path, schema)
				check("check", err)
				_, err = ProfileFile(path)
				check("profile", err)
				_, err = CompareFiles(goodPath, path, schema, []string{"id"}, "")
				check("compare new", err)
				_, err = CompareFiles(path, goodPath, schema, []string{"id"}, "")
				check("compare old", err)
			})
		}
	})
}

func TestEdgeBrazilianNumbers(t *testing.T) {
	t.Run("check accepts decimal commas, thousands grouping, negatives and spaces", func(t *testing.T) {
		path := writeTemp(t, "numeros.csv", "id;valor\n"+
			"1;24,5\n"+
			"2;1.234,56\n"+
			"3;-1.234,56\n"+
			"4;-0,75\n"+
			"5;\" 24,5 \"\n"+
			"6;12.5\n"+
			"7;1.23,4\n")
		schema := &Schema{Delimiter: ";", Decimal: ",", Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "valor", Type: "number", Min: floatPtr(-2000), Max: floatPtr(2000)},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "warning", Rule: "surrounding_spaces", Line: 6, Column: "valor", Value: " 24,5 "},
			{Severity: "error", Rule: "invalid_number", Line: 7, Column: "valor", Value: "12.5"},
			{Severity: "error", Rule: "invalid_number", Line: 8, Column: "valor", Value: "1.23,4"},
		})
		if result.Errors != 2 || result.Warnings != 1 || result.Rows != 7 {
			t.Errorf("unexpected counts: errors=%d warnings=%d rows=%d", result.Errors, result.Warnings, result.Rows)
		}

		autoSchema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "integer"},
			{Name: "valor", Type: "number"},
		}}
		autoPath := writeTemp(t, "auto.csv", "id;valor\n1;1.234,56\n2;24,5\n")
		autoResult, err := CheckFile(autoPath, autoSchema)
		if err != nil {
			t.Fatal(err)
		}
		if len(autoResult.Issues) != 0 {
			t.Errorf("automatic decimal detection should accept Brazilian numbers, got %+v", autoResult.Issues)
		}
	})

	t.Run("profile infers Brazilian number statistics", func(t *testing.T) {
		path := writeTemp(t, "perfil.csv", "id;valor\n"+
			"1;24,5\n"+
			"2;1.234,56\n"+
			"3;-0,75\n"+
			"4;\" 10,0 \"\n")
		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 4 || len(profile.Columns) != 2 {
			t.Fatalf("unexpected profile: %+v", profile)
		}
		if profile.Columns[0].Type != "integer" {
			t.Errorf("id should profile as integer, got %q", profile.Columns[0].Type)
		}
		valor := profile.Columns[1]
		if valor.Type != "number" || valor.Unique != 4 {
			t.Errorf("unexpected valor profile: %+v", valor)
		}
		if valor.Min == nil || math.Abs(*valor.Min-(-0.75)) > 1e-9 {
			t.Errorf("unexpected min: %+v", valor.Min)
		}
		if valor.Max == nil || math.Abs(*valor.Max-1234.56) > 1e-9 {
			t.Errorf("unexpected max: %+v", valor.Max)
		}
		if valor.Mean == nil || math.Abs(*valor.Mean-317.0775) > 1e-9 {
			t.Errorf("unexpected mean: %+v", valor.Mean)
		}
	})
}

func TestEdgeDates(t *testing.T) {
	t.Run("default layouts and invalid dates", func(t *testing.T) {
		cases := []struct {
			name    string
			value   string
			formats []string
			want    string
			wantErr bool
		}{
			{"iso date", "2026-12-01", nil, "2026-12-01 00:00:00", false},
			{"brazilian date", "01/12/2026", nil, "2026-12-01 00:00:00", false},
			{"brazilian datetime", "01/12/2026 14:30:45", nil, "2026-12-01 14:30:45", false},
			{"iso datetime", "2026-12-01 14:30:45", nil, "2026-12-01 14:30:45", false},
			{"rfc3339", "2026-12-01T14:30:45Z", nil, "2026-12-01 14:30:45", false},
			{"surrounding spaces", " 01/12/2026 ", nil, "2026-12-01 00:00:00", false},
			{"leap day valid", "29/02/2024", nil, "2024-02-29 00:00:00", false},
			{"leap day invalid", "29/02/2026", nil, "", true},
			{"invalid february", "31/02/2026", nil, "", true},
			{"invalid iso", "2026-02-30", nil, "", true},
			{"impossible time", "01/12/2026 25:00:00", nil, "", true},
			{"ambiguous dmy first", "01/02/2026", []string{"02/01/2006", "01/02/2006"}, "2026-02-01 00:00:00", false},
			{"ambiguous mdy first", "01/02/2026", []string{"01/02/2006", "02/01/2006"}, "2026-01-02 00:00:00", false},
			{"ambiguous default order", "01/02/2026", nil, "2026-02-01 00:00:00", false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				got, err := parseDateValue(tc.value, tc.formats)
				if tc.wantErr {
					if err == nil {
						t.Fatalf("parseDateValue(%q) = %v, want error", tc.value, got)
					}
					return
				}
				if err != nil {
					t.Fatalf("parseDateValue(%q): %v", tc.value, err)
				}
				if formatted := got.Format("2006-01-02 15:04:05"); formatted != tc.want {
					t.Errorf("parseDateValue(%q) = %s, want %s", tc.value, formatted, tc.want)
				}
			})
		}
	})

	t.Run("check validates default Brazilian and ISO dates", func(t *testing.T) {
		path := writeTemp(t, "datas.csv", "id;iso;br;br_dt\n"+
			"1;2026-12-01;01/12/2026;01/12/2026 14:30:45\n"+
			"2;2026-02-30;31/02/2026;01/12/2026 25:00:00\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "iso", Type: "date"},
			{Name: "br", Type: "date"},
			{Name: "br_dt", Type: "date"},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "invalid_date", Line: 3, Column: "br", Value: "31/02/2026"},
			{Severity: "error", Rule: "invalid_date", Line: 3, Column: "br_dt", Value: "01/12/2026 25:00:00"},
			{Severity: "error", Rule: "invalid_date", Line: 3, Column: "iso", Value: "2026-02-30"},
		})
	})

	t.Run("ambiguous dates follow layout order in cross-field rules", func(t *testing.T) {
		path := writeTemp(t, "ambiguo.csv", "id;data;ref\n1;01/02/2026;2026-02-01\n")
		makeSchema := func(formats []string) *Schema {
			return &Schema{
				Delimiter: ";",
				Columns: []Column{
					{Name: "id", Type: "string"},
					{Name: "data", Type: "date", Formats: formats},
					{Name: "ref", Type: "date", Formats: []string{"2006-01-02"}},
				},
				CrossFieldRules: []CrossFieldRule{{Name: "same_day", Left: "data", Operator: "==", Right: "ref"}},
			}
		}

		dmy, err := CheckFile(path, makeSchema([]string{"02/01/2006", "01/02/2006"}))
		if err != nil {
			t.Fatal(err)
		}
		if len(dmy.Issues) != 0 {
			t.Errorf("DMY layout should interpret 01/02/2026 as 1 February, got %+v", dmy.Issues)
		}

		mdy, err := CheckFile(path, makeSchema([]string{"01/02/2006", "02/01/2006"}))
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, mdy, []Issue{
			{Severity: "error", Rule: "cross_field_violation", Line: 2, Column: "data", Value: "01/02/2026"},
		})
		if len(mdy.Issues) == 1 {
			msg := mdy.Issues[0].Message
			if !strings.Contains(msg, "rule same_day failed") || !strings.Contains(msg, "ref=2026-02-01") {
				t.Errorf("unexpected cross-field message: %q", msg)
			}
		}
	})

	t.Run("profile infers dates from mixed default layouts", func(t *testing.T) {
		path := writeTemp(t, "datas_perfil.csv", "id;data\n"+
			"1;2026-12-01\n"+
			"2;01/12/2026\n"+
			"3;01/12/2026 14:30:45\n")
		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Columns[1].Type != "date" {
			t.Errorf("mixed Brazilian and ISO dates should profile as date, got %q", profile.Columns[1].Type)
		}
	})
}

func TestEdgeMissingMarkers(t *testing.T) {
	schema := &Schema{MissingValues: []string{"ND", "sem dado"}}
	t.Run("markers are case-insensitive and trimmed", func(t *testing.T) {
		cases := []struct {
			value string
			want  bool
		}{
			{"", true},
			{" ", true},
			{"NA", true},
			{"na", true},
			{"Na", true},
			{"N/A", true},
			{"n/a", true},
			{"null", true},
			{"NULL", true},
			{"nil", true},
			{"Nil", true},
			{"-", true},
			{" - ", true},
			{" ND ", true},
			{"sem dado", true},
			{"SEM DADO", true},
			{"NADA", false},
			{"nullify", false},
			{"--", false},
			{"n/d", false},
			{"0", false},
		}
		for _, tc := range cases {
			if got := schema.isMissing(tc.value); got != tc.want {
				t.Errorf("isMissing(%q) = %v, want %v", tc.value, got, tc.want)
			}
		}
	})

	t.Run("check reports missing markers with exact lines and values", func(t *testing.T) {
		path := writeTemp(t, "faltantes.csv", "id;valor;opcional\n"+
			"1;NA;NA\n"+
			"2;n/a;n/a\n"+
			"3;NULL;null\n"+
			"4;nil;nil\n"+
			"5;-;-\n"+
			"6;\" ND \";6\n"+
			"7;nd;7\n"+
			"8;\" SEM DADO \";8\n"+
			"9;10;9\n"+
			"10;NADA;10\n"+
			"11;--;11\n")
		checkSchema := &Schema{Delimiter: ";", MissingValues: []string{"ND", "sem dado"}, Columns: []Column{
			{Name: "id", Type: "string", Required: true, Unique: true},
			{Name: "valor", Type: "number", Required: true},
			{Name: "opcional", Type: "number"},
		}}

		result, err := CheckFile(path, checkSchema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "missing_required", Line: 2, Column: "valor", Value: "NA"},
			{Severity: "error", Rule: "missing_required", Line: 3, Column: "valor", Value: "n/a"},
			{Severity: "error", Rule: "missing_required", Line: 4, Column: "valor", Value: "NULL"},
			{Severity: "error", Rule: "missing_required", Line: 5, Column: "valor", Value: "nil"},
			{Severity: "error", Rule: "missing_required", Line: 6, Column: "valor", Value: "-"},
			{Severity: "error", Rule: "missing_required", Line: 7, Column: "valor", Value: " ND "},
			{Severity: "warning", Rule: "surrounding_spaces", Line: 7, Column: "valor", Value: " ND "},
			{Severity: "error", Rule: "missing_required", Line: 8, Column: "valor", Value: "nd"},
			{Severity: "error", Rule: "missing_required", Line: 9, Column: "valor", Value: " SEM DADO "},
			{Severity: "warning", Rule: "surrounding_spaces", Line: 9, Column: "valor", Value: " SEM DADO "},
			{Severity: "error", Rule: "invalid_number", Line: 11, Column: "valor", Value: "NADA"},
			{Severity: "error", Rule: "invalid_number", Line: 12, Column: "valor", Value: "--"},
		})
		if result.Rows != 11 || result.Errors != 10 || result.Warnings != 2 {
			t.Errorf("unexpected summary: rows=%d errors=%d warnings=%d", result.Rows, result.Errors, result.Warnings)
		}
	})

	t.Run("missing values are skipped by unique checks", func(t *testing.T) {
		path := writeTemp(t, "unicos.csv", "id;valor\n1;NA\n2;NA\n")
		checkSchema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string", Unique: true},
			{Name: "valor", Type: "number", Required: true, Unique: true},
		}}
		result, err := CheckFile(path, checkSchema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "missing_required", Line: 2, Column: "valor", Value: "NA"},
			{Severity: "error", Rule: "missing_required", Line: 3, Column: "valor", Value: "NA"},
		})
	})

	t.Run("profile counts missing markers", func(t *testing.T) {
		path := writeTemp(t, "perfil_faltantes.csv", "id;valor\n"+
			"1;NA\n2;N/A\n3;null\n4;nil\n5;-\n"+
			"6;10\n7;20\n8;30\n9;40\n10;50\n")
		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		valor := profile.Columns[1]
		if valor.Missing != 5 || valor.MissingPct != 50 || valor.Unique != 5 {
			t.Errorf("unexpected missing statistics: %+v", valor)
		}
		if valor.Type != "integer" || valor.Min == nil || *valor.Min != 10 ||
			valor.Max == nil || *valor.Max != 50 || valor.Mean == nil || *valor.Mean != 30 {
			t.Errorf("unexpected numeric statistics: %+v", valor)
		}
	})
}

func TestEdgeTableStructure(t *testing.T) {
	t.Run("empty files", func(t *testing.T) {
		cases := []struct {
			name    string
			content []byte
		}{
			{"zero bytes", nil},
			{"one newline", []byte("\n")},
			{"blank lines", []byte("\r\n\r\n")},
			{"bom only", []byte{0xEF, 0xBB, 0xBF}},
		}
		schema := &Schema{Columns: []Column{{Name: "id", Type: "string"}}}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				path := writeTempBytes(t, "empty.csv", tc.content)
				if _, err := CheckFile(path, schema); err == nil || !strings.Contains(err.Error(), "file is empty") {
					t.Errorf("check: expected empty file error, got %v", err)
				}
				if _, err := ProfileFile(path); err == nil || !strings.Contains(err.Error(), "file is empty") {
					t.Errorf("profile: expected empty file error, got %v", err)
				}
				if _, err := CompareFiles(path, path, schema, []string{"id"}, ""); err == nil || !strings.Contains(err.Error(), "file is empty") {
					t.Errorf("compare: expected empty file error, got %v", err)
				}
			})
		}
	})

	t.Run("header-only file", func(t *testing.T) {
		path := writeTemp(t, "header.csv", "id;valor\n")
		dataPath := writeTemp(t, "data.csv", "id;valor\n1;10\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string", Required: true, Unique: true},
			{Name: "valor", Type: "number", Required: true},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 0 || result.Columns != 2 || result.Errors != 0 || result.Warnings != 0 ||
			result.Conformance != 100 || len(result.Issues) != 0 {
			t.Errorf("unexpected header-only result: %+v", result)
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if profile.Rows != 0 || len(profile.Columns) != 2 || profile.Columns[0].Name != "id" || profile.Columns[1].Name != "valor" {
			t.Errorf("unexpected header-only profile: %+v", profile)
		}
		if profile.Columns[0].Type != "string" || profile.Columns[0].Missing != 0 || profile.Columns[0].MissingPct != 0 {
			t.Errorf("unexpected header-only column profile: %+v", profile.Columns[0])
		}

		same, err := CompareFiles(path, path, schema, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if same.HasChanges() || same.OldRows != 0 || same.NewRows != 0 || len(same.Key) != 1 || same.Key[0] != "id" {
			t.Errorf("unexpected header-only comparison: %+v", same)
		}

		added, err := CompareFiles(path, dataPath, schema, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(added.Added) != 1 || added.Added[0].Line != 2 || added.Added[0].Key["id"] != "1" || !added.HasChanges() {
			t.Errorf("unexpected header-only vs data comparison: %+v", added)
		}
	})

	t.Run("header-only file still reports header issues on line 1", func(t *testing.T) {
		path := writeTemp(t, "header_issues.csv", "id;id;extra\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "ausente", Type: "string"},
		}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "missing_column", Line: 1, Column: "ausente"},
			{Severity: "warning", Rule: "unexpected_column", Line: 1, Column: "extra"},
			{Severity: "error", Rule: "duplicate_header", Line: 1, Column: "id"},
		})
		if result.Rows != 0 || result.Errors != 2 || result.Warnings != 1 || result.Conformance != 100 {
			t.Errorf("unexpected header-only result: %+v", result)
		}
	})

	t.Run("single-column file", func(t *testing.T) {
		path := writeTemp(t, "single.csv", "valor\n10\n20\n")
		bigger := writeTemp(t, "single2.csv", "valor\n10\n20\n30\n")
		schema := &Schema{Columns: []Column{
			{Name: "valor", Type: "integer", Required: true, Unique: true},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		if result.Rows != 2 || result.Columns != 1 || len(result.Issues) != 0 {
			t.Errorf("expected a clean 2x1 result, got %+v", result)
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(profile.Columns) != 1 || profile.Columns[0].Type != "integer" ||
			*profile.Columns[0].Min != 10 || *profile.Columns[0].Max != 20 || *profile.Columns[0].Mean != 15 {
			t.Errorf("unexpected single-column profile: %+v", profile)
		}

		comparison, err := CompareFiles(path, bigger, schema, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(comparison.Added) != 1 || comparison.Added[0].Line != 4 || comparison.Added[0].Key["valor"] != "30" {
			t.Errorf("unexpected single-column comparison: %+v", comparison)
		}
	})

	t.Run("single-column quoted and unquoted commas", func(t *testing.T) {
		quotedPath := writeTemp(t, "quoted_single.csv", "nome\n\"Silva, Ana\"\n\"Oliveira, Bia\"\n")
		schema := &Schema{Columns: []Column{{Name: "nome", Type: "string"}}}
		quoted, err := CheckFile(quotedPath, schema)
		if err != nil {
			t.Fatal(err)
		}
		if quoted.Rows != 2 || quoted.Columns != 1 || len(quoted.Issues) != 0 {
			t.Errorf("quoted single-column file should be clean, got %+v", quoted)
		}

		unquotedPath := writeTemp(t, "unquoted_single.csv", "nome\nSilva, Ana\n")
		unquoted, err := CheckFile(unquotedPath, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, unquoted, []Issue{
			{Severity: "error", Rule: "ragged_row", Line: 2},
		})
		if len(unquoted.Issues) == 1 && !strings.Contains(unquoted.Issues[0].Message, "row has 2 fields, header has 1") {
			t.Errorf("unexpected ragged message: %q", unquoted.Issues[0].Message)
		}
	})

	t.Run("ragged rows", func(t *testing.T) {
		path := writeTemp(t, "ragged.csv", "id;valor;grupo\n"+
			"1;10;ok\n"+
			"2;20\n"+
			"3;30;ok;extra\n"+
			"4;40;ok\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "valor", Type: "number"},
			{Name: "grupo", Type: "string"},
		}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "ragged_row", Line: 3},
			{Severity: "error", Rule: "ragged_row", Line: 4},
		})
		if result.Errors != 2 || result.Warnings != 0 || result.Conformance != 50 {
			t.Errorf("unexpected ragged summary: %+v", result)
		}
	})

	t.Run("duplicate headers", func(t *testing.T) {
		path := writeTemp(t, "dup_header.csv", "id;id;id\n1;2;3\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{{Name: "id", Type: "string"}}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "duplicate_header", Line: 1, Column: "id"},
			{Severity: "error", Rule: "duplicate_header", Line: 1, Column: "id"},
		})
		if result.Rows != 1 || result.Columns != 3 || result.Errors != 2 || result.Conformance != 100 {
			t.Errorf("unexpected duplicate-header summary: %+v", result)
		}
	})

	t.Run("unexpected columns", func(t *testing.T) {
		path := writeTemp(t, "extra_columns.csv", "id;extra;outro\n1;2;3\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{{Name: "id", Type: "string"}}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "warning", Rule: "unexpected_column", Line: 1, Column: "extra"},
			{Severity: "warning", Rule: "unexpected_column", Line: 1, Column: "outro"},
		})
		if result.Errors != 0 || result.Warnings != 2 || result.Conformance != 100 {
			t.Errorf("unexpected unexpected-column summary: %+v", result)
		}
	})

	t.Run("duplicate rows report physical start lines", func(t *testing.T) {
		path := writeTemp(t, "dup_rows.csv", "id;nota\n"+
			"1;\"a\nb\"\n"+
			"1;\"a\nb\"\n"+
			"2;ok\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nota", Type: "string"},
		}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "warning", Rule: "duplicate_row", Line: 4},
		})
		if len(result.Issues) == 1 && !strings.Contains(result.Issues[0].Message, "line 2") {
			t.Errorf("duplicate_row should reference line 2, got %q", result.Issues[0].Message)
		}
		if result.Rows != 3 || result.Errors != 0 || result.Warnings != 1 {
			t.Errorf("unexpected duplicate-row summary: %+v", result)
		}
	})
}

func TestEdgePhysicalLineNumbers(t *testing.T) {
	numberSchema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string"},
		{Name: "valor", Type: "number"},
	}}
	cases := []struct {
		name    string
		content string
		schema  *Schema
		want    []Issue
	}{
		{
			name: "blank lines between records",
			content: "id;valor\n" + // line 1
				"\n" + // line 2
				"1;abc\n" + // line 3
				"\n\n" + // lines 4-5
				"2;def\n", // line 6
			schema: numberSchema,
			want: []Issue{
				{Severity: "error", Rule: "invalid_number", Line: 3, Column: "valor", Value: "abc"},
				{Severity: "error", Rule: "invalid_number", Line: 6, Column: "valor", Value: "def"},
			},
		},
		{
			name: "multiline header issues and first data record",
			content: "\"a\nb\";id;id\n" + // header lines 1-2
				"x;2;3\n", // line 3
			schema: &Schema{Delimiter: ";", Columns: []Column{
				{Name: "a\nb", Type: "number"},
				{Name: "id", Type: "number"},
			}},
			want: []Issue{
				{Severity: "error", Rule: "duplicate_header", Line: 1, Column: "id"},
				{Severity: "error", Rule: "invalid_number", Line: 3, Column: "a\nb", Value: "x"},
			},
		},
		{
			name: "CRLF multiline records",
			content: "id;nota;valor\r\n" + // line 1
				"1;\"a\r\nb\";abc\r\n" + // lines 2-3
				"2;ok;def\r\n", // line 4
			schema: &Schema{Delimiter: ";", Columns: []Column{
				{Name: "id", Type: "string"},
				{Name: "nota", Type: "string"},
				{Name: "valor", Type: "number"},
			}},
			want: []Issue{
				{Severity: "error", Rule: "invalid_number", Line: 2, Column: "valor", Value: "abc"},
				{Severity: "error", Rule: "invalid_number", Line: 4, Column: "valor", Value: "def"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "lines.csv", tc.content)
			result, err := CheckFile(path, tc.schema)
			if err != nil {
				t.Fatal(err)
			}
			assertIssueFields(t, result, tc.want)
		})
	}
}

func TestEdgeControlAndMarkdownCharacters(t *testing.T) {
	t.Run("check keeps control characters and escapes reports", func(t *testing.T) {
		path := writeTemp(t, "especiais.csv", "id;nota;valor\n"+
			"\"x\x1fy\";z;10\n"+
			"x;\"y\x1fz\";20\n"+
			"A-3;`alt`;\"a|b\"\n"+
			"A-4;ok;\"x\x1fy\"\n"+
			"A-5;ok;\"linha1\nlinha2\"\n")
		schema := &Schema{
			Delimiter: ";",
			Columns: []Column{
				{Name: "id", Type: "string", Required: true, Unique: true},
				{Name: "nota", Type: "string"},
				{Name: "valor", Type: "number"},
			},
			UniqueKeys: [][]string{{"id", "nota"}},
		}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "invalid_number", Line: 4, Column: "valor", Value: "a|b"},
			{Severity: "error", Rule: "invalid_number", Line: 5, Column: "valor", Value: "x\x1fy"},
			{Severity: "error", Rule: "invalid_number", Line: 6, Column: "valor", Value: "linha1\nlinha2"},
		})
		if result.Errors != 3 || result.Warnings != 0 || result.Rows != 5 {
			t.Errorf("unexpected summary: rows=%d errors=%d warnings=%d", result.Rows, result.Errors, result.Warnings)
		}

		jsonReport, err := Render(result, "json")
		if err != nil {
			t.Fatal(err)
		}
		var decoded Result
		if err := json.Unmarshal([]byte(jsonReport), &decoded); err != nil {
			t.Fatal(err)
		}
		if len(decoded.Issues) != 3 || decoded.Issues[1].Value != "x\x1fy" || decoded.Issues[2].Value != "linha1\nlinha2" {
			t.Errorf("JSON report changed values: %+v", decoded.Issues)
		}

		text, err := Render(result, "text")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`ERROR   line 4, column valor [invalid_number] value is not a number (value: "a|b")`,
			`ERROR   line 5, column valor [invalid_number] value is not a number (value: "x\x1fy")`,
			`ERROR   line 6, column valor [invalid_number] value is not a number (value: "linha1\nlinha2")`,
		} {
			if !strings.Contains(text, want) {
				t.Errorf("text report missing %q:\n%s", want, text)
			}
		}

		markdown, err := Render(result, "markdown")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			`| error | 4 | valor | invalid_number | a\|b | value is not a number |`,
			"| error | 5 | valor | invalid_number | x\x1fy | value is not a number |",
			`| error | 6 | valor | invalid_number | linha1 linha2 | value is not a number |`,
		} {
			if !strings.Contains(markdown, want) {
				t.Errorf("markdown report missing %q:\n%s", want, markdown)
			}
		}
		shapes := markdownTableShapes(markdown)
		if len(shapes) != 1 {
			t.Fatalf("expected 1 markdown table, got %d:\n%s", len(shapes), markdown)
		}
		assertMarkdownTableShape(t, markdown, shapes[0], 5, 6)

		htmlReport, err := Render(result, "html")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"a|b", "x\x1fy", "linha1\nlinha2"} {
			if !strings.Contains(htmlReport, want) {
				t.Errorf("html report missing %q", want)
			}
		}

		profile, err := ProfileFile(path)
		if err != nil {
			t.Fatal(err)
		}
		id := profile.Columns[0]
		if id.Unique != 5 || !contains(id.TopValues, "x\x1fy") || !contains(id.TopValues, "x") {
			t.Errorf("profile changed control characters: %+v", id)
		}
		if nota := profile.Columns[1]; !contains(nota.TopValues, "`alt`") {
			t.Errorf("profile changed backtick value: %+v", nota.TopValues)
		}
		profileJSON, err := RenderProfile(profile, "json")
		if err != nil {
			t.Fatal(err)
		}
		var decodedProfile Profile
		if err := json.Unmarshal([]byte(profileJSON), &decodedProfile); err != nil {
			t.Fatal(err)
		}
		if !contains(decodedProfile.Columns[0].TopValues, "x\x1fy") {
			t.Errorf("profile JSON changed control characters: %+v", decodedProfile.Columns[0].TopValues)
		}
	})

	t.Run("multiline and special column names stay renderable", func(t *testing.T) {
		path := writeTemp(t, "colunas.csv", "\"co|l`una\";\"va\nlor\"\n"+
			"dup;abc\n"+
			"dup;20\n")
		schema := &Schema{Delimiter: ";", Columns: []Column{
			{Name: "co|l`una", Type: "string", Required: true, Unique: true},
			{Name: "va\nlor", Type: "number"},
		}}

		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "invalid_number", Line: 3, Column: "va\nlor", Value: "abc"},
			{Severity: "error", Rule: "duplicate_value", Line: 4, Column: "co|l`una", Value: "dup"},
		})

		markdown, err := Render(result, "markdown")
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"| error | 3 | va lor | invalid_number | abc | value is not a number |",
			"| error | 4 | co\\|l`una | duplicate_value | dup | value already appears on line 3 |",
		} {
			if !strings.Contains(markdown, want) {
				t.Errorf("markdown report missing %q:\n%s", want, markdown)
			}
		}
		shapes := markdownTableShapes(markdown)
		if len(shapes) != 1 {
			t.Fatalf("expected 1 markdown table, got %d:\n%s", len(shapes), markdown)
		}
		assertMarkdownTableShape(t, markdown, shapes[0], 4, 6)
	})
}

func TestEdgeCompareComplexCSV(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;nota;valor\n"+ // line 1
		"1;\"a|b\";10\n"+ // line 2
		"2;\"linha1\nlinha2\";20\n"+ // lines 3-4
		"3;\"x\x1fy\";30\n") // line 5
	newPath := writeTemp(t, "v2.csv", "id;nota;valor\n"+ // line 1
		"1;\"a|c\";12\n"+ // line 2
		"2;\"linha1\nlinha2\";20\n"+ // lines 3-4
		"4;\"novo `x`\";40\n") // line 5
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "nota", Type: "string"},
		{Name: "valor", Type: "number"},
	}}

	comparison, err := CompareFiles(oldPath, newPath, schema, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(comparison.Key) != 1 || comparison.Key[0] != "id" {
		t.Errorf("unexpected key: %v", comparison.Key)
	}
	if comparison.Unchanged != 1 || len(comparison.Changed) != 1 ||
		len(comparison.Added) != 1 || len(comparison.Removed) != 1 {
		t.Fatalf("unexpected comparison: %+v", comparison)
	}

	changed := comparison.Changed[0]
	if changed.OldLine != 2 || changed.NewLine != 2 || changed.Key["id"] != "1" {
		t.Errorf("unexpected changed row: %+v", changed)
	}
	wantChanges := []CellChange{
		{Column: "nota", Old: "a|b", New: "a|c"},
		{Column: "valor", Old: "10", New: "12"},
	}
	if len(changed.Changes) != len(wantChanges) {
		t.Fatalf("unexpected changes: %+v", changed.Changes)
	}
	for i, want := range wantChanges {
		if changed.Changes[i] != want {
			t.Errorf("change %d = %+v, want %+v", i, changed.Changes[i], want)
		}
	}
	if added := comparison.Added[0]; added.Line != 5 || added.Key["id"] != "4" || added.Values["nota"] != "novo `x`" {
		t.Errorf("unexpected added row: %+v", added)
	}
	if removed := comparison.Removed[0]; removed.Line != 5 || removed.Key["id"] != "3" || removed.Values["nota"] != "x\x1fy" {
		t.Errorf("unexpected removed row: %+v", removed)
	}

	markdown, err := RenderComparison(comparison, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| id=1 | 2 | 2 | nota | a\\|b | a\\|c |",
		"| id=1 | 2 | 2 | valor | 10 | 12 |",
		"| 5 | id=3 | x\x1fy | 30 |",
		"| 5 | id=4 | novo `x` | 40 |",
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("comparison markdown missing %q:\n%s", want, markdown)
		}
	}
	shapes := markdownTableShapes(markdown)
	if len(shapes) != 3 {
		t.Fatalf("expected 3 markdown tables, got %d:\n%s", len(shapes), markdown)
	}
	assertMarkdownTableShape(t, markdown, shapes[0], 4, 6)
	assertMarkdownTableShape(t, markdown, shapes[1], 3, 4)
	assertMarkdownTableShape(t, markdown, shapes[2], 3, 4)

	jsonReport, err := RenderComparison(comparison, "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded Comparison
	if err := json.Unmarshal([]byte(jsonReport), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Changed) != 1 || decoded.Changed[0].Changes[0].Old != "a|b" ||
		decoded.Removed[0].Values["nota"] != "x\x1fy" || decoded.Added[0].Values["nota"] != "novo `x`" {
		t.Errorf("JSON comparison changed values: %+v", decoded)
	}

	text, err := RenderComparison(comparison, "text")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CHANGED line 2 -> line 2 (id=1)",
		`nota: "a|b" -> "a|c"`,
		"ADDED   line 5 (id=4)",
		"REMOVED line 5 (id=3)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("comparison text missing %q:\n%s", want, text)
		}
	}
}

func TestEdgeDelimiterDetection(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		schema      *Schema
		wantRows    int
		wantColumns int
		wantIssues  []Issue
		profileType []string
	}{
		{
			name:    "semicolon brazilian file",
			content: "id;temperatura;grupo\n1;24,5;controle\n2;1.234,56;tratamento\n",
			schema: &Schema{Decimal: ",", Columns: []Column{
				{Name: "id", Type: "integer"},
				{Name: "temperatura", Type: "number"},
				{Name: "grupo", Type: "string", Allowed: []string{"controle", "tratamento"}},
			}},
			wantRows:    2,
			wantColumns: 3,
			profileType: []string{"integer", "number", "string"},
		},
		{
			name:    "comma with quoted semicolon header",
			content: "\"nome;completo\",valor\n\"Ana; Bia\",10\n",
			schema: &Schema{Columns: []Column{
				{Name: "nome;completo", Type: "string"},
				{Name: "valor", Type: "integer"},
			}},
			wantRows:    1,
			wantColumns: 2,
			profileType: []string{"string", "integer"},
		},
		{
			name:    "semicolon with quoted comma header",
			content: "\"nome, completo\";valor\n\"Ana, Bia\";10\n",
			schema: &Schema{Columns: []Column{
				{Name: "nome, completo", Type: "string"},
				{Name: "valor", Type: "integer"},
			}},
			wantRows:    1,
			wantColumns: 2,
			profileType: []string{"string", "integer"},
		},
		{
			name:    "tab with quoted tab header",
			content: "\"nome\tcompleto\"\tvalor\n\"Ana\tBia\"\t10\n",
			schema: &Schema{Columns: []Column{
				{Name: "nome\tcompleto", Type: "string"},
				{Name: "valor", Type: "integer"},
			}},
			wantRows:    1,
			wantColumns: 2,
			profileType: []string{"string", "integer"},
		},
		{
			name:    "header only semicolon",
			content: "a;b;c\n",
			schema: &Schema{Columns: []Column{
				{Name: "a", Type: "string"},
				{Name: "b", Type: "string"},
				{Name: "c", Type: "string"},
			}},
			wantRows:    0,
			wantColumns: 3,
			profileType: []string{"string", "string", "string"},
		},
		{
			name:    "ragged row does not win over semicolon",
			content: "a;b;c\n1;2\n3;4;5\n",
			schema: &Schema{Columns: []Column{
				{Name: "a", Type: "string"},
				{Name: "b", Type: "string"},
				{Name: "c", Type: "string"},
			}},
			wantRows:    2,
			wantColumns: 3,
			wantIssues: []Issue{
				{Severity: "error", Rule: "ragged_row", Line: 2},
			},
			profileType: []string{"integer", "integer", "integer"},
		},
		{
			name:    "tie favors comma",
			content: "a,b;c\nx,y;z\n",
			schema: &Schema{Columns: []Column{
				{Name: "a", Type: "string"},
				{Name: "b;c", Type: "string"},
			}},
			wantRows:    1,
			wantColumns: 2,
			profileType: []string{"string", "string"},
		},
		{
			name:    "single column defaults to comma",
			content: "nome\nAna\n",
			schema: &Schema{Columns: []Column{
				{Name: "nome", Type: "string"},
			}},
			wantRows:    1,
			wantColumns: 1,
			profileType: []string{"string"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "delimiter.csv", tc.content)
			result, err := CheckFile(path, tc.schema)
			if err != nil {
				t.Fatal(err)
			}
			if result.Rows != tc.wantRows || result.Columns != tc.wantColumns {
				t.Errorf("rows=%d columns=%d, want rows=%d columns=%d",
					result.Rows, result.Columns, tc.wantRows, tc.wantColumns)
			}
			assertIssueFields(t, result, tc.wantIssues)

			profile, err := ProfileFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if profile.Rows != tc.wantRows || len(profile.Columns) != tc.wantColumns {
				t.Errorf("profile rows=%d columns=%d, want rows=%d columns=%d",
					profile.Rows, len(profile.Columns), tc.wantRows, tc.wantColumns)
			}
			for i, wantType := range tc.profileType {
				if i >= len(profile.Columns) {
					break
				}
				if profile.Columns[i].Type != wantType {
					t.Errorf("profile column %d type = %q, want %q", i, profile.Columns[i].Type, wantType)
				}
			}
		})
	}

	t.Run("explicit delimiter skips detection", func(t *testing.T) {
		path := writeTemp(t, "explicit.csv", "a;b\n1;2\n")
		schema := &Schema{Delimiter: ",", Columns: []Column{
			{Name: "a;b", Type: "string"},
			{Name: "b", Type: "string"},
		}}
		result, err := CheckFile(path, schema)
		if err != nil {
			t.Fatal(err)
		}
		assertIssueFields(t, result, []Issue{
			{Severity: "error", Rule: "missing_column", Line: 1, Column: "b"},
		})
		if result.Columns != 1 || result.Rows != 1 {
			t.Errorf("unexpected explicit delimiter summary: %+v", result)
		}
	})
}
