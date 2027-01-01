package labcheck

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadSchemaReadFailures(t *testing.T) {
	dir := t.TempDir()
	directoryPath := filepath.Join(dir, "directory.json")
	if err := os.Mkdir(directoryPath, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		path    string
		wantErr error
	}{
		{name: "missing file", path: filepath.Join(dir, "missing.json"), wantErr: os.ErrNotExist},
		{name: "directory instead of file", path: directoryPath},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema, err := LoadSchema(tc.path)
			var pathErr *os.PathError
			if schema != nil || !errors.As(err, &pathErr) || pathErr.Path != tc.path {
				t.Fatalf("LoadSchema(%q) = (%+v, %v), want nil schema and an error for that path", tc.path, schema, err)
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("LoadSchema(%q) error = %v, want %v", tc.path, err, tc.wantErr)
			}
		})
	}
}

func TestLoadSchemaRejectsTrailingData(t *testing.T) {
	const jsonSchema = `{"columns":[{"name":"id","type":"string"}]}`
	const yamlSchema = "columns:\n  - name: id\n    type: string\n"
	for _, tc := range []struct {
		name, filename, content, diagnostic string
	}{
		{"second JSON value", "schema.json", jsonSchema + "\n" + jsonSchema, "multiple values are not supported"},
		{"malformed JSON suffix", "schema.json", jsonSchema + "\n!", "invalid JSON:"},
		{"second YAML document", "schema.yaml", yamlSchema + "---\n" + yamlSchema, "multiple documents are not supported"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, tc.filename, tc.content)
			schema, err := LoadSchema(path)
			if schema != nil || err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("LoadSchema(%q) = (%+v, %v), want nil schema and an error containing %q", tc.filename, schema, err, tc.diagnostic)
			}
		})
	}
}

func TestCheckFileCrossFieldDateComparison(t *testing.T) {
	const reference = "2026-01-01T12:00:00Z"
	const earlier = "2026-01-01T13:00:00+02:00"
	const later = "2026-01-01T11:00:00-02:00"
	const invalidDate = "2026-02-30"
	for _, tc := range []struct {
		name, left, operator, right string
		want                        []Issue
	}{
		{"earlier instant violates greater than", earlier, ">", reference, []Issue{
			{Severity: "error", Rule: "cross_field_violation", Line: 2, Column: "left", Value: earlier},
		}},
		{"later instant satisfies greater than", later, ">", reference, nil},
		{"same instant with different offsets", "2026-01-01T14:00:00+02:00", "==", reference, nil},
		{"invalid left date", invalidDate, ">", reference, []Issue{
			{Severity: "error", Rule: "invalid_date", Line: 2, Column: "left", Value: invalidDate},
		}},
		{"invalid right date", reference, "<", invalidDate, []Issue{
			{Severity: "error", Rule: "invalid_date", Line: 2, Column: "right", Value: invalidDate},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeTemp(t, "dates.csv", "left;right\n"+tc.left+";"+tc.right+"\n")
			schema := &Schema{
				Delimiter: ";",
				Columns: []Column{
					{Name: "left", Type: "date"},
					{Name: "right", Type: "date"},
				},
				CrossFieldRules: []CrossFieldRule{{Left: "left", Operator: tc.operator, Right: "right"}},
			}
			result, err := CheckFile(path, schema)
			if err != nil {
				t.Fatal(err)
			}
			assertIssueFields(t, result, tc.want)
		})
	}
}

func TestFormatRatioPrecision(t *testing.T) {
	// Unit-mixup warnings require a much larger ratio than the decimal branch accepts.
	for _, tc := range []struct {
		ratio float64
		want  string
	}{
		{9.875, "9.9"},
		{10, "10"},
	} {
		if got := formatRatio(tc.ratio); got != tc.want {
			t.Errorf("formatRatio(%g) = %q, want %q", tc.ratio, got, tc.want)
		}
	}
}
