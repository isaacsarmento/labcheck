package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMainTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunCompareExitCodes(t *testing.T) {
	oldPath := writeMainTemp(t, "v1.csv", "id,valor\n1,10\n2,20\n")
	samePath := writeMainTemp(t, "same.csv", "id,valor\n1,10\n2,20\n")
	newPath := writeMainTemp(t, "v2.csv", "id,valor\n1,12\n2,20\n")
	schemaPath := writeMainTemp(t, "schema.json",
		`{"columns":[{"name":"id","type":"string","unique":true},{"name":"valor","type":"number"}]}`)
	noKeySchemaPath := writeMainTemp(t, "dry.json",
		`{"columns":[{"name":"id","type":"string"},{"name":"valor","type":"number"}]}`)

	if code := run([]string{"compare", oldPath, samePath, "--schema", schemaPath}); code != 0 {
		t.Errorf("expected exit 0 for identical files, got %d", code)
	}
	if code := run([]string{"compare", oldPath, newPath, "--schema", schemaPath}); code != 1 {
		t.Errorf("expected exit 1 for changed files, got %d", code)
	}
	if code := run([]string{"compare", oldPath, newPath, "--schema", schemaPath, "--format", "json", "--key", "id"}); code != 1 {
		t.Errorf("expected exit 1 for changed files with flags, got %d", code)
	}
	if code := run([]string{"compare", oldPath, newPath, "--schema", noKeySchemaPath}); code != 2 {
		t.Errorf("expected exit 2 when no key can be inferred, got %d", code)
	}
	if code := run([]string{"compare", oldPath, newPath}); code != 2 {
		t.Errorf("expected exit 2 without schema, got %d", code)
	}
}

func TestRunCheckWritesHTMLReport(t *testing.T) {
	csvPath := writeMainTemp(t, "ok.csv", "id,valor\n1,10\n2,20\n")
	schemaPath := writeMainTemp(t, "schema.json",
		`{"columns":[{"name":"id","type":"integer","required":true,"unique":true},{"name":"valor","type":"number","required":true}]}`)
	outPath := filepath.Join(t.TempDir(), "report.html")

	code := run([]string{"check", csvPath, "--schema", schemaPath, "--format", "html", "--out", outPath})
	if code != 0 {
		t.Errorf("expected exit 0 for clean file, got %d", code)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<!DOCTYPE html>") || !strings.Contains(string(data), "No issues found.") {
		t.Errorf("unexpected html report:\n%s", data)
	}
}

func TestRunCheckExitCodesAndStrict(t *testing.T) {
	cleanPath := writeMainTemp(t, "clean.csv", "id;peso\n1;10\n")
	warnPath := writeMainTemp(t, "warn.csv", "id;peso\n1;10\n2;10\n3;1000\n")
	badPath := writeMainTemp(t, "bad.csv", "id;peso\n1;abc\n")
	schemaPath := writeMainTemp(t, "schema.json",
		`{"columns":[{"name":"id","type":"integer"},{"name":"peso","type":"number"}]}`)

	if code := run([]string{"check", cleanPath, "--schema", schemaPath}); code != 0 {
		t.Errorf("expected exit 0 for clean file, got %d", code)
	}
	if code := run([]string{"check", badPath, "--schema", schemaPath}); code != 1 {
		t.Errorf("expected exit 1 for invalid value, got %d", code)
	}
	if code := run([]string{"check", warnPath, "--schema", schemaPath}); code != 0 {
		t.Errorf("expected exit 0 for warnings without --strict, got %d", code)
	}
	if code := run([]string{"check", warnPath, "--schema", schemaPath, "--strict"}); code != 1 {
		t.Errorf("expected exit 1 for warnings with --strict, got %d", code)
	}
	if code := run([]string{"check", cleanPath}); code != 2 {
		t.Errorf("expected exit 2 without --schema, got %d", code)
	}
}

func TestRunRejectsUnknownSchemaFields(t *testing.T) {
	csvPath := writeMainTemp(t, "dados.csv", "id\n1\n")
	jsonSchemaPath := writeMainTemp(t, "schema.json",
		`{"columns":[{"name":"id","type":"string","unique":true,"requird":true}]}`)
	yamlSchemaPath := writeMainTemp(t, "schema.yaml",
		"columns:\n  - name: id\n    type: string\n    unique: true\n    requird: true\n")

	for _, schemaPath := range []string{jsonSchemaPath, yamlSchemaPath} {
		if code := run([]string{"check", csvPath, "--schema", schemaPath}); code != 2 {
			t.Errorf("check with %s: expected exit 2 for unknown field, got %d", schemaPath, code)
		}
		if code := run([]string{"compare", csvPath, csvPath, "--schema", schemaPath}); code != 2 {
			t.Errorf("compare with %s: expected exit 2 for unknown field, got %d", schemaPath, code)
		}
	}
}

func captureRunStderr(t *testing.T, fn func() int) (int, string) {
	t.Helper()
	old := os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stderr = w
	code := fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	os.Stderr = old
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return code, string(data)
}

func TestRunRejectsNonUTF8CSV(t *testing.T) {
	badPath := writeMainTemp(t, "bad.csv", "id;nome\n1;Jo\xe3o\n")
	schemaPath := writeMainTemp(t, "schema.json",
		`{"delimiter":";","columns":[{"name":"id","type":"string","unique":true},{"name":"nome","type":"string"}]}`)

	code, stderr := captureRunStderr(t, func() int {
		return run([]string{"check", badPath, "--schema", schemaPath})
	})
	if code != 2 {
		t.Errorf("expected exit 2 for non-UTF-8 CSV, got %d", code)
	}
	if !strings.Contains(stderr, "line 2") || !strings.Contains(stderr, "CSV UTF-8") {
		t.Errorf("expected error to cite line 2 and suggest CSV UTF-8, got %q", stderr)
	}
	if code := run([]string{"profile", badPath}); code != 2 {
		t.Errorf("profile: expected exit 2 for non-UTF-8 CSV, got %d", code)
	}
	if code := run([]string{"compare", badPath, badPath, "--schema", schemaPath, "--key", "id"}); code != 2 {
		t.Errorf("compare: expected exit 2 for non-UTF-8 CSV, got %d", code)
	}
}

func TestRunUsageExitCodes(t *testing.T) {
	if code := run([]string{"version"}); code != 0 {
		t.Errorf("expected exit 0 for version, got %d", code)
	}
	if code := run([]string{"help"}); code != 0 {
		t.Errorf("expected exit 0 for help, got %d", code)
	}
	if code := run([]string{"unknown"}); code != 2 {
		t.Errorf("expected exit 2 for unknown command, got %d", code)
	}
	if code := run(nil); code != 2 {
		t.Errorf("expected exit 2 for missing command, got %d", code)
	}
	if code := run([]string{"profile", "missing.csv"}); code != 2 {
		t.Errorf("expected exit 2 for missing file, got %d", code)
	}
}
