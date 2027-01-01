package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type compareModeJSONCell struct {
	Column string `json:"column"`
	Old    string `json:"old"`
	New    string `json:"new"`
}

type compareModeJSONReport struct {
	Mode      string `json:"mode"`
	Unchanged int    `json:"unchanged"`
	Changed   []struct {
		Changes []compareModeJSONCell `json:"changes"`
	} `json:"changed"`
	Added   []json.RawMessage `json:"added"`
	Removed []json.RawMessage `json:"removed"`
}

func readCompareModeJSON(t *testing.T, stdout string) compareModeJSONReport {
	t.Helper()
	var report compareModeJSONReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("invalid comparison JSON: %v\n%s", err, stdout)
	}
	return report
}

func TestRunCompareModeRawDefaultParity(t *testing.T) {
	oldPath := writeMainTemp(t, "before.csv", "id;volume\n\"01 \";10,50\n")
	newPath := writeMainTemp(t, "after.csv", "id;volume\n01;10,5\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"delimiter":";","decimal":",","columns":[{"name":"id","type":"integer","unique":true},{"name":"volume","type":"number"}]}`)

	for _, format := range []string{"text", "markdown", "json"} {
		t.Run(format, func(t *testing.T) {
			defaultCode, defaultOut, defaultErr := captureCLIRun(t, []string{
				"compare", oldPath, newPath, "--schema", schemaPath, "--format", format,
			})
			rawCode, rawOut, rawErr := captureCLIRun(t, []string{
				"compare", oldPath, "--compare-mode", "raw", newPath, "--schema", schemaPath, "--format", format,
			})
			if defaultCode != 1 || rawCode != 1 || defaultErr != "" || rawErr != "" || defaultOut == "" || defaultOut != rawOut {
				t.Fatalf("default: exit %d, stdout %q, stderr %q; explicit raw: exit %d, stdout %q, stderr %q; want identical reports with exit 1", defaultCode, defaultOut, defaultErr, rawCode, rawOut, rawErr)
			}
			if format == "json" {
				report := readCompareModeJSON(t, defaultOut)
				if report.Mode != "raw" || len(report.Changed) != 1 || len(report.Added) != 0 || len(report.Removed) != 0 {
					t.Fatalf("want raw mode and a changed matched row; got %s", defaultOut)
				}
				want := []compareModeJSONCell{{Column: "id", Old: "01 ", New: "01"}, {Column: "volume", Old: "10,50", New: "10,5"}}
				if changes := report.Changed[0].Changes; !slices.Equal(changes, want) {
					t.Errorf("changes = %+v, want %+v", changes, want)
				}
			}
		})
	}
}

func TestRunCompareModeNormalized(t *testing.T) {
	oldPath := writeMainTemp(t, "before.csv", "id;volume;day;passed\n001;10,50;2026-06-01;true\n002;20,50;2026-06-02;false\n")
	samePath := writeMainTemp(t, "same.csv", "id;volume;day;passed\n1;10,5;01/06/2026;TRUE\n2;20,5;02/06/2026;FALSE\n")
	changedPath := writeMainTemp(t, "after.csv", "id;volume;day;passed\n1;10,5;01/06/2026;TRUE\n2;21,50;02/06/2026;FALSE\n")
	duplicatePath := writeMainTemp(t, "duplicate.csv", "id;volume;day;passed\n1;10,5;01/06/2026;TRUE\n01;20,5;02/06/2026;FALSE\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"delimiter":";","decimal":",","columns":[
		{"name":"id","type":"integer","unique":true},{"name":"volume","type":"number"},
		{"name":"day","type":"date"},{"name":"passed","type":"boolean"}]}`)

	args := []string{"compare", "--compare-mode=normalized", oldPath, "--schema", schemaPath, "--format", "json"}
	for _, tc := range []struct {
		name          string
		path          string
		wantExit      int
		wantUnchanged int
		wantChanges   []compareModeJSONCell
	}{
		{name: "equivalent spellings", path: samePath, wantExit: 0, wantUnchanged: 2},
		{name: "changed value", path: changedPath, wantExit: 1, wantUnchanged: 1,
			wantChanges: []compareModeJSONCell{{Column: "volume", Old: "20,50", New: "21,50"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, stdout, stderr := captureCLIRun(t, append(args, tc.path))
			if code != tc.wantExit || stderr != "" {
				t.Fatalf("exit = %d, stdout = %q, stderr = %q; want exit %d and empty stderr", code, stdout, stderr, tc.wantExit)
			}
			report := readCompareModeJSON(t, stdout)
			wantChangedRows := 0
			if len(tc.wantChanges) > 0 {
				wantChangedRows = 1
			}
			if report.Mode != "normalized" || report.Unchanged != tc.wantUnchanged || len(report.Changed) != wantChangedRows || len(report.Added) != 0 || len(report.Removed) != 0 {
				t.Fatalf("unexpected normalized comparison: %s", stdout)
			}
			if wantChangedRows == 1 && !slices.Equal(report.Changed[0].Changes, tc.wantChanges) {
				t.Errorf("changes = %+v, want %+v", report.Changed[0].Changes, tc.wantChanges)
			}
		})
	}
	t.Run("duplicate normalized key", func(t *testing.T) {
		assertCLIRunError(t, append(args, duplicatePath), "compare:", "appears more than once")
	})
}

func TestRunCompareModeRejectedBeforeSchemaLoad(t *testing.T) {
	missingSchema := filepath.Join(t.TempDir(), "missing.json")
	code, stdout, stderr := captureCLIRun(t, []string{"compare", "before.csv", "after.csv", "--schema", missingSchema, "--compare-mode", "unknown"})
	if code != 2 || stdout != "" || !strings.Contains(stderr, "--compare-mode:") || !strings.Contains(stderr, "unknown") || strings.Contains(stderr, "schema:") {
		t.Errorf("exit = %d, stdout = %q, stderr = %q; want exit 2 and an invalid mode diagnostic instead of a schema error", code, stdout, stderr)
	}
}

func TestRunCompareModeHelp(t *testing.T) {
	for _, tc := range []struct {
		args []string
		code int
	}{
		{[]string{"help"}, 0},
		{[]string{"compare", "--help"}, 2},
	} {
		code, _, stderr := captureCLIRun(t, tc.args)
		if code != tc.code {
			t.Errorf("%v: exit = %d, want %d", tc.args, code, tc.code)
		}
		for _, want := range []string{"compare-mode", "raw", "normalized", "whitespace for key matching"} {
			if !strings.Contains(stderr, want) {
				t.Errorf("%v: help = %q, want it to contain %q", tc.args, stderr, want)
			}
		}
	}
}
