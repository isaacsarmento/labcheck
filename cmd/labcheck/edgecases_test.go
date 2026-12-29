package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunEdgeCaseExitCodes(t *testing.T) {
	schemaBrazil := writeMainTemp(t, "brazil.json", `{
		"decimal": ",",
		"columns": [
			{"name": "id", "type": "string", "required": true, "unique": true},
			{"name": "valor", "type": "number", "required": true},
			{"name": "grupo", "type": "string", "allowed": ["controle", "tratamento"]}
		]
	}`)
	schemaPlain := writeMainTemp(t, "plain.json", `{
		"decimal": ",",
		"columns": [
			{"name": "id", "type": "string", "required": true},
			{"name": "valor", "type": "number", "required": true},
			{"name": "grupo", "type": "string"}
		]
	}`)
	schemaIDOnly := writeMainTemp(t, "id.json",
		`{"delimiter":";","columns":[{"name":"id","type":"string"}]}`)

	cleanBOM := writeMainTemp(t, "clean_bom.csv", "\ufeffid;valor;grupo\r\n1;1.234,56;controle\r\n2;24,5;tratamento\r\n")
	cleanLF := writeMainTemp(t, "clean_lf.csv", "id;valor;grupo\n1;1.234,56;controle\n2;24,5;tratamento\n")
	changed := writeMainTemp(t, "changed.csv", "id;valor;grupo\n1;1.234,56;controle\n2;25,0;tratamento\n")
	headerOnly := writeMainTemp(t, "header_only.csv", "id;valor;grupo\n")
	headerWithData := writeMainTemp(t, "header_data.csv", "id;valor;grupo\n1;10,0;controle\n")
	invalidNumber := writeMainTemp(t, "invalid.csv", "id;valor;grupo\n1;abc;controle\n")
	ragged := writeMainTemp(t, "ragged.csv", "id;valor;grupo\n1;10,0\n")
	empty := writeMainTemp(t, "empty.csv", "")
	nonUTF8Last := writeMainTemp(t, "nonutf8.csv", "id;valor;grupo\n1;10,0;controle\n2;20,0;Jo\xe3o")
	malformed := writeMainTemp(t, "malformed.csv", "id;valor;grupo\n1;\"10,0;controle\n")
	duplicateHeader := writeMainTemp(t, "duplicate_header.csv", "id;id;extra\n1;2;3\n")
	warningColumn := writeMainTemp(t, "warning_column.csv", "id;extra\n1;2\n")
	duplicateRow := writeMainTemp(t, "duplicate_row.csv", "id;valor;grupo\n1;10,0;controle\n1;10,0;controle\n")
	spaces := writeMainTemp(t, "spaces.csv", "id;valor;grupo\n1;10,0;controle\n2;\" 20,0 \";tratamento\n")

	cases := []struct {
		name string
		args []string
		want int
	}{
		{"check BOM CRLF Brazilian", []string{"check", cleanBOM, "--schema", schemaBrazil}, 0},
		{"check header only", []string{"check", headerOnly, "--schema", schemaBrazil}, 0},
		{"check duplicate header", []string{"check", duplicateHeader, "--schema", schemaIDOnly}, 1},
		{"check invalid number", []string{"check", invalidNumber, "--schema", schemaBrazil}, 1},
		{"check ragged row", []string{"check", ragged, "--schema", schemaBrazil}, 1},
		{"check empty file", []string{"check", empty, "--schema", schemaBrazil}, 2},
		{"check non-UTF-8 last line", []string{"check", nonUTF8Last, "--schema", schemaBrazil}, 2},
		{"check malformed CSV", []string{"check", malformed, "--schema", schemaBrazil}, 2},
		{"check unexpected column warning", []string{"check", warningColumn, "--schema", schemaIDOnly}, 0},
		{"check unexpected column strict", []string{"check", warningColumn, "--schema", schemaIDOnly, "--strict"}, 1},
		{"check duplicate row warning", []string{"check", duplicateRow, "--schema", schemaPlain}, 0},
		{"check duplicate row strict", []string{"check", duplicateRow, "--schema", schemaPlain, "--strict"}, 1},
		{"check surrounding spaces warning", []string{"check", spaces, "--schema", schemaPlain}, 0},
		{"check surrounding spaces strict", []string{"check", spaces, "--schema", schemaPlain, "--strict"}, 1},
		{"check json format", []string{"check", cleanLF, "--schema", schemaBrazil, "--format", "json"}, 0},
		{"profile BOM CRLF", []string{"profile", cleanBOM}, 0},
		{"profile header only", []string{"profile", headerOnly}, 0},
		{"profile empty file", []string{"profile", empty}, 2},
		{"profile non-UTF-8", []string{"profile", nonUTF8Last}, 2},
		{"compare BOM CRLF and LF match", []string{"compare", cleanBOM, cleanLF, "--schema", schemaBrazil}, 0},
		{"compare changed", []string{"compare", cleanLF, changed, "--schema", schemaBrazil}, 1},
		{"compare header only identical", []string{"compare", headerOnly, headerOnly, "--schema", schemaBrazil}, 0},
		{"compare header only vs data", []string{"compare", headerOnly, headerWithData, "--schema", schemaBrazil}, 1},
		{"compare empty file", []string{"compare", empty, cleanLF, "--schema", schemaBrazil}, 2},
		{"compare non-UTF-8", []string{"compare", cleanLF, nonUTF8Last, "--schema", schemaBrazil}, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := run(tc.args); code != tc.want {
				t.Errorf("run(%v) = %d, want %d", tc.args, code, tc.want)
			}
		})
	}

	t.Run("non-UTF-8 error cites the last physical line", func(t *testing.T) {
		code, stderr := captureRunStderr(t, func() int {
			return run([]string{"check", nonUTF8Last, "--schema", schemaBrazil})
		})
		if code != 2 {
			t.Errorf("expected exit 2, got %d", code)
		}
		if !strings.Contains(stderr, "line 3") || !strings.Contains(stderr, "CSV UTF-8") {
			t.Errorf("unexpected stderr: %q", stderr)
		}
	})

	t.Run("malformed CSV reports parse error", func(t *testing.T) {
		code, stderr := captureRunStderr(t, func() int {
			return run([]string{"check", malformed, "--schema", schemaBrazil})
		})
		if code != 2 {
			t.Errorf("expected exit 2, got %d", code)
		}
		if !strings.Contains(stderr, "cannot parse CSV") {
			t.Errorf("unexpected stderr: %q", stderr)
		}
	})
}

func TestRunCheckMarkdownEscapesComplexValues(t *testing.T) {
	csvPath := writeMainTemp(t, "especiais.csv", "id;nota;valor\n"+
		"1;ok;\"a|b\"\n"+
		"2;ok;\"linha1\nlinha2\"\n")
	schemaPath := writeMainTemp(t, "schema.json", `{
		"delimiter": ";",
		"columns": [
			{"name": "id", "type": "string"},
			{"name": "nota", "type": "string"},
			{"name": "valor", "type": "number"}
		]
	}`)
	outPath := filepath.Join(t.TempDir(), "report.md")

	code := run([]string{"check", csvPath, "--schema", schemaPath, "--format", "markdown", "--out", outPath})
	if code != 1 {
		t.Errorf("expected exit 1 for invalid numbers, got %d", code)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	report := string(data)
	for _, want := range []string{
		`| error | 2 | valor | invalid_number | a\|b | value is not a number |`,
		"| error | 3 | valor | invalid_number | linha1 linha2 | value is not a number |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("markdown report missing %q:\n%s", want, report)
		}
	}
}
