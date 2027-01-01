package labcheck

import (
	"encoding/csv"
	"reflect"
	"strings"
	"testing"
)

func TestCompareStreamingPreservesPayloadAndOrder(t *testing.T) {
	old := [][]string{
		{" id ", "value", "retired", "value"},
		{" b ", "10,0\norig ", "b-old", "ignored"},
		{"remove-2 ", "20,0", "r2", "ignored"},
		{"a", "30,0", "", "ignored"},
		{"steady", "40,0", "", "ignored"},
		{"remove-1", "50,0"},
		{"remove-3"},
	}
	new := [][]string{
		{"added", "value", "id", "value"},
		{"flag", "60,0\nfresh ", "add-2 ", "ignored"},
		{"", "31,5", "a", "different"},
		{"", "40,0", "steady", "different"},
		{"", "70,0 ", "add-1", "ignored"},
		{"fresh", "11,5", "b", "different"},
	}
	writeCSV := func(name string, rows [][]string) string {
		t.Helper()
		var text strings.Builder
		writer := csv.NewWriter(&text)
		writer.Comma = ';'
		if err := writer.WriteAll(rows); err != nil {
			t.Fatal(err)
		}
		return writeTemp(t, name, text.String())
	}
	oldCSV, newCSV := writeCSV("old.csv", old), writeCSV("new.csv", new)
	oldXLSX := writeXLSX(t, "old.xlsx", []xlsxSheet{{name: "ignore"}, {name: "data", rows: old}})
	newXLSX := writeXLSX(t, "new.xlsx", []xlsxSheet{{name: "ignore"}, {name: "data", rows: new}})
	schema := &Schema{Delimiter: ";", Decimal: ","}

	for _, tc := range []struct {
		name, oldPath, newPath, sheet string
		oldExtraLines, newExtraLines  int
	}{
		{"CSV to CSV", oldCSV, newCSV, "", 1, 1},
		{"CSV to XLSX", oldCSV, newXLSX, "data", 1, 0},
		{"XLSX to CSV", oldXLSX, newCSV, "data", 0, 1},
		{"XLSX to XLSX", oldXLSX, newXLSX, "data", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CompareFiles(tc.oldPath, tc.newPath, schema, []string{" id "}, tc.sheet)
			if err != nil {
				t.Fatal(err)
			}
			want := &Comparison{
				OldFile: tc.oldPath, NewFile: tc.newPath, Key: []string{"id"},
				Columns: []string{"id", "value", "retired", "added"}, AddedColumns: []string{"added"}, RemovedColumns: []string{"retired"},
				OldRows: 6, NewRows: 5, Unchanged: 1,
				Changed: []ChangedRow{
					{OldLine: 2, NewLine: 6 + tc.newExtraLines, Key: map[string]string{"id": "b"}, Changes: []CellChange{
						{Column: "id", Old: " b ", New: "b"},
						{Column: "value", Old: "10,0\norig ", New: "11,5"},
						{Column: "retired", Old: "b-old", New: ""},
						{Column: "added", Old: "", New: "fresh"},
					}},
					{OldLine: 4 + tc.oldExtraLines, NewLine: 3 + tc.newExtraLines, Key: map[string]string{"id": "a"}, Changes: []CellChange{
						{Column: "value", Old: "30,0", New: "31,5"},
					}},
				},
				Removed: []RowDiff{
					{Line: 3 + tc.oldExtraLines, Key: map[string]string{"id": "remove-2"}, Values: map[string]string{"id": "remove-2 ", "value": "20,0", "retired": "r2", "added": ""}},
					{Line: 6 + tc.oldExtraLines, Key: map[string]string{"id": "remove-1"}, Values: map[string]string{"id": "remove-1", "value": "50,0", "retired": "", "added": ""}},
					{Line: 7 + tc.oldExtraLines, Key: map[string]string{"id": "remove-3"}, Values: map[string]string{"id": "remove-3", "value": "", "retired": "", "added": ""}},
				},
				Added: []RowDiff{
					{Line: 2, Key: map[string]string{"id": "add-2"}, Values: map[string]string{"id": "add-2 ", "value": "60,0\nfresh ", "retired": "", "added": "flag"}},
					{Line: 5 + tc.newExtraLines, Key: map[string]string{"id": "add-1"}, Values: map[string]string{"id": "add-1", "value": "70,0 ", "retired": "", "added": ""}},
				},
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("comparison mismatch\ngot:  %+v\nwant: %+v", got, want)
			}
		})
	}
}

func TestCompareStreamingReadAndKeyErrorPrecedence(t *testing.T) {
	schema := &Schema{Delimiter: ";", MissingValues: []string{"not collected"}}
	good := writeTemp(t, "good.csv", "id;value\n1;one\n")
	missing := writeTemp(t, "missing.csv", "id;value\n\" NOT COLLECTED \";one\n")
	oldLateParse := writeTemp(t, "old-bad.csv", "id;value\n;missing\n2;bare\"quote\n")
	duplicate := "id;value\n\" 2 \";\"a\nb\"\n2;two\n"
	newDuplicate := writeTemp(t, "duplicate.csv", duplicate)
	newLateParse := writeTemp(t, "new-bad.csv", duplicate+"3;\"unterminated\n")
	noKey := writeXLSX(t, "no-key.xlsx", []xlsxSheet{{name: "data", rows: [][]string{{"value"}, {"one"}}}})

	for _, tc := range []struct {
		name, oldPath, newPath, sheet string
		key                           []string
		want                          string
	}{
		{"old parse before new parse", oldLateParse, newLateParse, "", []string{"id"}, "cannot parse CSV: parse error on line 3"},
		{"old streamed parse before new sheet error", oldLateParse, noKey, "absent", []string{"id"}, "cannot parse CSV: parse error on line 3"},
		{"new sheet error before old streamed key", missing, noKey, "absent", []string{"id"}, `sheet "absent" not found`},
		{"old streamed parse before new XLSX key", oldLateParse, noKey, "data", []string{"id"}, "cannot parse CSV: parse error on line 3"},
		{"old streamed key before new XLSX key", missing, noKey, "data", []string{"id"}, missing + `: line 2 has a missing key value in column "id"`},
		{"new XLSX key after valid old CSV", good, noKey, "data", []string{"id"}, noKey + `: key column "id" is not in the file`},
		{"old XLSX key before new streamed key", noKey, newDuplicate, "data", []string{"id"}, noKey + `: key column "id" is not in the file`},
		{"new parse before old XLSX key", noKey, newLateParse, "data", []string{"id"}, "cannot parse CSV: parse error on line 5"},
		{"new parse before streamed duplicate", good, newLateParse, "", []string{"id"}, "cannot parse CSV: parse error on line 5"},
		{"new parse before key resolution", good, newLateParse, "", nil, "cannot parse CSV: parse error on line 5"},
		{"streamed duplicate key", good, newDuplicate, "", []string{"id"}, newDuplicate + ": key id=2 appears more than once (lines 2 and 4)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := CompareFiles(tc.oldPath, tc.newPath, schema, tc.key, tc.sheet)
			if got != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got comparison %+v and error %v; want nil comparison and %q", got, err, tc.want)
			}
		})
	}
}
