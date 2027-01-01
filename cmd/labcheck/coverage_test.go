package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func captureCLIRun(t *testing.T, args []string) (code int, stdout, stderr string) {
	t.Helper()
	code, stdout = captureRunStdout(t, func() int {
		code, stderr = captureRunStderr(t, func() int { return run(args) })
		return code
	})
	return code, stdout, stderr
}

func assertCLIRunError(t *testing.T, args []string, wantStderr ...string) {
	t.Helper()
	code, stdout, stderr := captureCLIRun(t, args)
	if code != 2 || stdout != "" {
		t.Errorf("exit = %d, stdout = %q, stderr = %q; want exit 2 and empty stdout", code, stdout, stderr)
	}
	for _, want := range wantStderr {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr = %q, want it to contain %q", stderr, want)
		}
	}
}

func TestRunProfileCSVJSON(t *testing.T) {
	csvPath := writeMainTemp(t, "medidas.csv", "amostra;volume\nA-01;10,5\nA-02;11,5\nA-03;\n")
	code, stdout, stderr := captureCLIRun(t, []string{"profile", csvPath, "--format", "json"})
	if code != 0 || stderr != "" {
		t.Fatalf("exit = %d, stderr = %q; want exit 0 and empty stderr", code, stderr)
	}
	var profile struct {
		File    string `json:"file"`
		Rows    int    `json:"rows"`
		Columns []struct {
			Name    string  `json:"name"`
			Type    string  `json:"inferred_type"`
			Missing int     `json:"missing"`
			Min     float64 `json:"min"`
			Max     float64 `json:"max"`
		} `json:"columns"`
		SuggestedSchema struct {
			Columns []struct {
				Name     string `json:"name"`
				Required bool   `json:"required"`
				Unique   bool   `json:"unique"`
			} `json:"columns"`
		} `json:"suggested_schema"`
	}
	if err := json.Unmarshal([]byte(stdout), &profile); err != nil {
		t.Fatalf("invalid profile JSON: %v\n%s", err, stdout)
	}
	if profile.File != csvPath || profile.Rows != 3 || len(profile.Columns) != 2 {
		t.Fatalf("unexpected profile: %+v", profile)
	}
	if volume := profile.Columns[1]; volume.Name != "volume" || volume.Type != "number" ||
		volume.Missing != 1 || volume.Min != 10.5 || volume.Max != 11.5 {
		t.Errorf("unexpected volume column: %+v", volume)
	}
	if cols := profile.SuggestedSchema.Columns; len(cols) != 2 || cols[0].Name != "amostra" ||
		!cols[0].Required || !cols[0].Unique || cols[1].Name != "volume" || cols[1].Required {
		t.Errorf("unexpected suggested schema columns: %+v", cols)
	}
}

func TestRunProfileErrors(t *testing.T) {
	csvPath := writeMainTemp(t, "medidas.csv", "id,volume\nA-01,10\n")
	missingPath := filepath.Join(t.TempDir(), "missing.csv")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"unknown flag", []string{csvPath, "--bogus"}, []string{"flag provided but not defined: -bogus"}},
		{"missing input", nil, []string{"usage: labcheck profile"}},
		{"extra input", []string{csvPath, csvPath}, []string{"usage: labcheck profile"}},
		{"missing file", []string{missingPath}, []string{"profile:", "missing.csv"}},
		{"unsupported format", []string{"--format", "markdown", csvPath}, []string{`unknown format "markdown"`, "use text or json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertCLIRunError(t, append([]string{"profile"}, tc.args...), tc.want...)
		})
	}
}

func TestRunCompareWritesJSONReport(t *testing.T) {
	oldPath := writeMainTemp(t, "before.csv", "site,id,volume\nnorth,A-01,10\nsouth,A-01,20\n")
	newPath := writeMainTemp(t, "after.csv", "site,id,volume\nsouth,A-01,20\nnorth,A-01,12\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"columns":[{"name":"id","type":"string","unique":true}]}`)
	outPath := filepath.Join(t.TempDir(), "diff.json")
	code, stdout, stderr := captureCLIRun(t, []string{"compare", "--schema", schemaPath, oldPath,
		"--key", " site, , id ", newPath, "--format", "json", "--out", outPath})
	if code != 1 || stdout != "" || stderr != "" {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want exit 1 and no console output", code, stdout, stderr)
	}
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Key       []string `json:"key"`
		Unchanged int      `json:"unchanged"`
		Changed   []struct {
			Key     map[string]string `json:"key"`
			Changes []struct {
				Column string `json:"column"`
				Old    string `json:"old"`
				New    string `json:"new"`
			} `json:"changes"`
		} `json:"changed"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatalf("invalid comparison JSON: %v\n%s", err, data)
	}
	if !slices.Equal(report.Key, []string{"site", "id"}) || report.Unchanged != 1 || len(report.Changed) != 1 {
		t.Fatalf("unexpected comparison: %+v", report)
	}
	row := report.Changed[0]
	if row.Key["site"] != "north" || row.Key["id"] != "A-01" || len(row.Changes) != 1 {
		t.Fatalf("unexpected changed row: %+v", row)
	}
	if cell := row.Changes[0]; cell.Column != "volume" || cell.Old != "10" || cell.New != "12" {
		t.Errorf("unexpected changed cell: %+v", cell)
	}
}

func TestRunCompareErrors(t *testing.T) {
	csvPath := writeMainTemp(t, "medidas.csv", "id,volume\nA-01,10\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"columns":[{"name":"id","type":"string","unique":true}]}`)
	missingSchema := filepath.Join(t.TempDir(), "missing.json")
	outPath := filepath.Join(t.TempDir(), "missing", "diff.txt")
	for _, tc := range []struct {
		name string
		args []string
		want []string
	}{
		{"missing flag value", []string{"--schema"}, []string{"flag needs an argument: -schema"}},
		{"missing schema file", []string{"--schema", missingSchema}, []string{"schema:", "missing.json"}},
		{"blank key", []string{"--schema", schemaPath, "--key", " , , "}, []string{"--key must name at least one column"}},
		{"unknown key column", []string{"--schema", schemaPath, "--key", "absent"}, []string{"compare:", `key column "absent" is not in the file`}},
		{"unsupported format", []string{"--schema", schemaPath, "--format", "html"}, []string{`unknown format "html"`, "use text, json or markdown"}},
		{"unwritable report", []string{"--schema", schemaPath, "--out", outPath}, []string{"write report:", "diff.txt"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertCLIRunError(t, append([]string{"compare", csvPath, csvPath}, tc.args...), tc.want...)
		})
	}
}

func TestRunCheckWriteReportError(t *testing.T) {
	csvPath := writeMainTemp(t, "medidas.csv", "id\nA-01\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"columns":[{"name":"id","type":"string"}]}`)
	outPath := filepath.Join(t.TempDir(), "missing", "report.txt")
	assertCLIRunError(t, []string{"check", csvPath, "--schema", schemaPath, "--out", outPath}, "write report:", "report.txt")
}

func TestMainEntryPoint(t *testing.T) {
	// Re-exec the test binary so main can exit normally and, under go test
	// -cover, its counters are written to the inherited GOCOVERDIR.
	const childMarker = "labcheck-entry-point"
	if len(os.Args) >= 4 && os.Args[2] == "--" && os.Args[3] == childMarker {
		os.Args = append(os.Args[:1], os.Args[4:]...)
		main()
		os.Exit(99) // main returned instead of exiting with a CLI status.
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	csvPath := writeMainTemp(t, "invalid.csv", "id,volume\nA-01,invalid\n")
	schemaPath := writeMainTemp(t, "schema.json", `{"columns":[{"name":"id","type":"string"},{"name":"volume","type":"number"}]}`)
	for _, tc := range []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"version", []string{"version"}, 0, "labcheck " + version + "\n", ""},
		{"validation error", []string{"check", csvPath, "--schema", schemaPath}, 1, "line 2, column volume [invalid_number]", ""},
		{"missing command", nil, 2, "", "Usage:\n  labcheck profile"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-test.run=^TestMainEntryPoint$", "--", childMarker}, tc.args...)
			cmd := exec.CommandContext(t.Context(), executable, args...)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			code := 0
			if err := cmd.Run(); err != nil {
				var exitErr *exec.ExitError
				if !errors.As(err, &exitErr) {
					t.Fatal(err)
				}
				code = exitErr.ExitCode()
			}
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d (stdout: %q, stderr: %q)", code, tc.wantCode, stdout.String(), stderr.String())
			}
			for _, stream := range []struct{ name, got, want string }{
				{"stdout", stdout.String(), tc.wantStdout},
				{"stderr", stderr.String(), tc.wantStderr},
			} {
				if stream.want == "" && stream.got != "" || !strings.Contains(stream.got, stream.want) {
					t.Errorf("%s = %q, want %q", stream.name, stream.got, stream.want)
				}
			}
		})
	}
}
