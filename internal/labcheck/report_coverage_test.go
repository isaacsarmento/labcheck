package labcheck

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
)

func TestRenderProfileText(t *testing.T) {
	min, max, mean := 1.25, 5.5, 3.375
	profile := &Profile{
		File: "dados.csv",
		Rows: 3,
		Columns: []ColumnProfile{
			{Name: "peso", Type: "number", Unique: 2, MissingPct: 100.0 / 3, Min: &min, Max: &max, Mean: &mean, TopValues: []string{"1,25", "5,5"}},
			{Name: "grupo", Type: "string", Unique: 2, TopValues: []string{"controle", "tratamento"}},
			{Name: "nota", Type: "string", MissingPct: 100},
		},
	}

	got, err := RenderProfile(profile, "text")
	if err != nil {
		t.Fatal(err)
	}
	want := `labcheck profile: dados.csv
3 rows

peso (number): 2 unique, 33.3% missing, min 1.25, max 5.5, mean 3.38
grupo (string): 2 unique, 0.0% missing, top: controle, tratamento
nota (string): 0 unique, 100.0% missing

Run with --format json to get a suggested schema you can save and edit.
`
	if got != want {
		t.Errorf("profile text =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderProfileErrors(t *testing.T) {
	t.Run("unsupported format", func(t *testing.T) {
		got, err := RenderProfile(&Profile{}, "csv")
		if got != "" || err == nil || !strings.Contains(err.Error(), `unknown format "csv", use text or json`) {
			t.Fatalf("RenderProfile(csv) = (%q, %v), want no output and an error naming the supported formats", got, err)
		}
	})

	t.Run("nonfinite JSON statistic", func(t *testing.T) {
		profile := &Profile{Columns: []ColumnProfile{{Name: "peso", Type: "number", MissingPct: math.NaN()}}}
		got, err := RenderProfile(profile, "json")
		var marshalErr *json.UnsupportedValueError
		if got != "" || !errors.As(err, &marshalErr) || marshalErr.Str != "NaN" {
			t.Fatalf("RenderProfile(json) = (%q, %v), want no output and a JSON unsupported value error for NaN", got, err)
		}
	})
}

func TestRenderComparisonNoChanges(t *testing.T) {
	comparison := &Comparison{
		OldFile: "v1.csv", NewFile: "v2.csv", Key: []string{"id"}, Columns: []string{"id"},
		OldRows: 1, NewRows: 1, Unchanged: 1,
	}
	for _, tc := range []struct{ format, want string }{
		{"text", `labcheck compare: v1.csv -> v2.csv
key: id
old: 1 row, new: 1 row, 1 unchanged, 0 changed, 0 added, 0 removed

No changes found.
`},
		{"markdown", "# labcheck comparison\n\n" +
			"- Old file: `v1.csv` (1 row)\n- New file: `v2.csv` (1 row)\n- Key: `id`\n" +
			"- Unchanged: 1\n- Changed: 0\n- Added: 0\n- Removed: 0\n\nNo changes found.\n"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			got, err := RenderComparison(comparison, tc.format)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("comparison =\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestRenderComparisonTextColumnChanges(t *testing.T) {
	comparison := &Comparison{
		OldFile: "v1.csv", NewFile: "v2.csv", Key: []string{"id"},
		Columns:      []string{"id", "age", "group", "note"},
		AddedColumns: []string{"group", "note"}, RemovedColumns: []string{"age"},
		OldRows: 1, NewRows: 1, Unchanged: 1,
	}

	got, err := RenderComparison(comparison, "text")
	if err != nil {
		t.Fatal(err)
	}
	want := `labcheck compare: v1.csv -> v2.csv
key: id
old: 1 row, new: 1 row, 1 unchanged, 0 changed, 0 added, 0 removed
columns added: group, note
columns removed: age

`
	if got != want {
		t.Errorf("column-only comparison text =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderComparisonTextKeyOnlyRows(t *testing.T) {
	comparison := &Comparison{
		OldFile: "v1.csv", NewFile: "v2.csv", Key: []string{"id", "group"}, Columns: []string{"id", "group"},
		OldRows: 1, NewRows: 1,
		Added:   []RowDiff{{Line: 2, Key: map[string]string{"id": "2", "group": "b"}, Values: map[string]string{"id": "2", "group": "b"}}},
		Removed: []RowDiff{{Line: 2, Key: map[string]string{"id": "1", "group": "a"}, Values: map[string]string{"id": "1", "group": "a"}}},
	}

	got, err := RenderComparison(comparison, "text")
	if err != nil {
		t.Fatal(err)
	}
	want := `labcheck compare: v1.csv -> v2.csv
key: id, group
old: 1 row, new: 1 row, 0 unchanged, 0 changed, 1 added, 1 removed

ADDED   line 2 (id=2, group=b)
REMOVED line 2 (id=1, group=a)
`
	if got != want {
		t.Errorf("key-only comparison text =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderMarkdownCleanResult(t *testing.T) {
	result := &Result{File: "dados\r.csv``", Rows: 2, Columns: 1, Conformance: 100}

	got, err := Render(result, "md")
	if err != nil {
		t.Fatal(err)
	}
	want := "# labcheck report\n\n" +
		"- File: ``` dados .csv`` ```\n- Rows: 2\n- Columns: 1\n- Errors: 0\n- Warnings: 0\n" +
		"- Conformance: 100.0% of rows\n\nNo issues found.\n"
	if got != want {
		t.Errorf("clean markdown report =\n%s\nwant:\n%s", got, want)
	}
}

func TestRenderMarkdownRowIssue(t *testing.T) {
	result := &Result{
		File: "dados.csv", Rows: 2, Columns: 2, Errors: 1, Conformance: 50,
		Issues: []Issue{{Severity: "error", Line: 3, Rule: "ragged_row", Message: "row has 1 fields, header has 2"}},
	}

	got, err := Render(result, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	if want := "| error | 3 |  | ragged_row |  | row has 1 fields, header has 2 |\n"; !strings.Contains(got, want) {
		t.Errorf("markdown report missing row with empty column and value cells %q:\n%s", want, got)
	}
}
