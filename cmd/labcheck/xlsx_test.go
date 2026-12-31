package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

type mainXLSXSheet struct {
	name string
	rows [][]string
}

func writeMainXLSX(t *testing.T, name string, sheets []mainXLSXSheet) string {
	t.Helper()
	file := excelize.NewFile()
	t.Cleanup(func() { _ = file.Close() })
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
				axis, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					t.Fatal(err)
				}
				if err := file.SetCellValue(sheet.name, axis, value); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	path := filepath.Join(t.TempDir(), name)
	if err := file.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func captureRunStdout(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stdout = old
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return code, string(data)
}

func TestRunXLSXSheetSelection(t *testing.T) {
	schemaPath := writeMainTemp(t, "schema.json", `{
		"decimal": ",",
		"columns": [
			{"name": "id", "type": "string", "required": true, "unique": true},
			{"name": "valor", "type": "number", "required": true}
		]
	}`)
	book := writeMainXLSX(t, "dados.xlsx", []mainXLSXSheet{
		{"primeira", [][]string{
			{"id", "valor"},
			{"A-001", "10,5"},
			{"A-002", "11,0"},
		}},
		{"segunda", [][]string{
			{"id", "valor"},
			{"A-001", "20,0"},
			{"A-002", "abc"},
		}},
	})
	updated := writeMainXLSX(t, "dados_v2.xlsx", []mainXLSXSheet{
		{"primeira", [][]string{
			{"id", "valor"},
			{"A-001", "10,5"},
			{"A-002", "11,0"},
		}},
		{"segunda", [][]string{
			{"id", "valor"},
			{"A-001", "21,5"},
			{"A-002", "abc"},
		}},
	})

	t.Run("check defaults to the first sheet and honours --sheet", func(t *testing.T) {
		if code := run([]string{"check", book, "--schema", schemaPath}); code != 0 {
			t.Errorf("check default sheet: expected exit 0, got %d", code)
		}
		if code := run([]string{"check", book, "--schema", schemaPath, "--sheet", "primeira"}); code != 0 {
			t.Errorf("check primeira: expected exit 0, got %d", code)
		}
		if code := run([]string{"check", book, "--schema", schemaPath, "--sheet", "segunda"}); code != 1 {
			t.Errorf("check segunda: expected exit 1 for invalid value, got %d", code)
		}
	})

	t.Run("profile defaults to the first sheet and honours --sheet", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			args []string
			want string
		}{
			{"default", []string{"profile", book, "--format", "json"}, "number"},
			{"selected", []string{"profile", book, "--format", "json", "--sheet", "segunda"}, "string"},
		} {
			code, out := captureRunStdout(t, func() int { return run(tc.args) })
			if code != 0 {
				t.Errorf("%s: expected exit 0, got %d", tc.name, code)
				continue
			}
			var profile struct {
				Rows    int `json:"rows"`
				Columns []struct {
					Name string `json:"name"`
					Type string `json:"inferred_type"`
				} `json:"columns"`
			}
			if err := json.Unmarshal([]byte(out), &profile); err != nil {
				t.Errorf("%s: invalid profile JSON: %v\n%s", tc.name, err, out)
				continue
			}
			if profile.Rows != 2 || len(profile.Columns) != 2 || profile.Columns[1].Type != tc.want {
				t.Errorf("%s: unexpected profile: %+v", tc.name, profile)
			}
		}
	})

	t.Run("compare defaults to the first sheet and honours --sheet", func(t *testing.T) {
		if code := run([]string{"compare", book, updated, "--schema", schemaPath}); code != 0 {
			t.Errorf("compare default sheet: expected exit 0, got %d", code)
		}
		if code := run([]string{"compare", book, updated, "--schema", schemaPath, "--sheet", "primeira"}); code != 0 {
			t.Errorf("compare primeira: expected exit 0, got %d", code)
		}
		if code := run([]string{"compare", book, updated, "--schema", schemaPath, "--sheet", "segunda"}); code != 1 {
			t.Errorf("compare segunda: expected exit 1 for changed row, got %d", code)
		}
	})
}

func TestRunXLSXMalformedAndMissingSheetErrors(t *testing.T) {
	schemaPath := writeMainTemp(t, "schema.json", `{
		"decimal": ",",
		"columns": [
			{"name": "id", "type": "string", "required": true},
			{"name": "valor", "type": "number", "required": true}
		]
	}`)
	book := writeMainXLSX(t, "dados.xlsx", []mainXLSXSheet{
		{"primeira", [][]string{
			{"id", "valor"},
			{"A-001", "10,5"},
		}},
		{"vazia", nil},
	})
	malformed := writeMainTemp(t, "corrompido.xlsx", "isto nao e um zip")

	cases := []struct {
		name string
		args []string
		want string
	}{
		{"check malformed", []string{"check", malformed, "--schema", schemaPath}, "zip"},
		{"profile malformed", []string{"profile", malformed}, "zip"},
		{"compare malformed", []string{"compare", malformed, malformed, "--schema", schemaPath}, "zip"},
		{"check missing sheet", []string{"check", book, "--schema", schemaPath, "--sheet", "ausente"}, `sheet "ausente" not found`},
		{"profile missing sheet", []string{"profile", book, "--sheet", "ausente"}, `sheet "ausente" not found`},
		{"compare missing sheet", []string{"compare", book, book, "--schema", schemaPath, "--sheet", "ausente"}, `sheet "ausente" not found`},
		{"check empty sheet", []string{"check", book, "--schema", schemaPath, "--sheet", "vazia"}, `sheet "vazia" is empty`},
		{"profile empty sheet", []string{"profile", book, "--sheet", "vazia"}, `sheet "vazia" is empty`},
		{"compare empty sheet", []string{"compare", book, book, "--schema", schemaPath, "--sheet", "vazia"}, `sheet "vazia" is empty`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, stderr := captureRunStderr(t, func() int { return run(tc.args) })
			if code != 2 {
				t.Errorf("expected exit 2, got %d", code)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr %q does not contain %q", stderr, tc.want)
			}
		})
	}
}
