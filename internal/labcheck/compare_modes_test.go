package labcheck

import (
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestCompareNormalizedTypesAndOriginalValues(t *testing.T) {
	const header = "visit;run;volume;count;tag;collected;done;missing;invalid;large;undeclared\n"
	old := writeTemp(t, "old.csv", header+"2026-12-01;\" 0007 \";10,0;001;001;2026-12-01T14:30:00-03:00;SIM;not collected;2.3,4;9007199254740992;001\n")
	new := writeTemp(t, "new.csv", header+"01/12/2026;7;10,00;1;1;2026-12-01T17:30:00Z;true;NA;2.30,4;9007199254740993;1\n")
	schema := &Schema{Delimiter: ";", Decimal: ",", MissingValues: []string{"not collected"}, Columns: []Column{
		{Name: "visit", Type: "date", Formats: []string{"2006-01-02", "02/01/2006"}},
		{Name: "run", Type: "integer"}, {Name: "volume", Type: "number"},
		{Name: "count", Type: "integer"}, {Name: "tag", Type: "string"},
		{Name: "collected", Type: "date"}, {Name: "done", Type: "boolean"},
		{Name: "missing", Type: "number"}, {Name: "invalid", Type: "number"}, {Name: "large", Type: "integer"},
	}, UniqueKeys: [][]string{{"visit", "run"}}}
	cmp, err := CompareFilesWithMode(old, new, schema, nil, "", CompareNormalized)
	if err != nil {
		t.Fatal(err)
	}
	want := []ChangedRow{{OldLine: 2, NewLine: 2, Key: map[string]string{"visit": "2026-12-01", "run": " 0007 "}, Changes: []CellChange{
		{Column: "tag", Old: "001", New: "1"},
		{Column: "invalid", Old: "2.3,4", New: "2.30,4"},
		{Column: "large", Old: "9007199254740992", New: "9007199254740993"},
		{Column: "undeclared", Old: "001", New: "1"},
	}}}
	if cmp.Mode != CompareNormalized || cmp.Unchanged != 0 || len(cmp.Added)+len(cmp.Removed) != 0 || !reflect.DeepEqual(cmp.Changed, want) {
		t.Fatalf("normalized comparison = %+v, want one changed row %+v", cmp, want)
	}

	legacy, err := CompareFiles(old, new, schema, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := CompareFilesWithMode(old, new, schema, nil, "", CompareRaw)
	if err != nil || raw.Mode != CompareRaw {
		t.Fatalf("explicit raw = (%+v, %v)", raw, err)
	}
	raw.Mode = ""
	if !reflect.DeepEqual(legacy, raw) || len(legacy.Added) != 1 || len(legacy.Removed) != 1 {
		t.Fatalf("explicit and legacy raw comparisons differ: %+v / %+v", raw, legacy)
	}
}

func TestCompareNormalizedDateLayoutOrder(t *testing.T) {
	old := writeTemp(t, "old.csv", "id\n01/02/2026\n")
	new := writeTemp(t, "new.csv", "id\n2026-02-01\n")
	for _, tc := range []struct {
		name, first, second string
		changed             bool
	}{
		{"day first", "02/01/2006", "01/02/2006", false},
		{"month first", "01/02/2006", "02/01/2006", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := &Schema{Columns: []Column{{Name: "id", Type: "date", Unique: true, Formats: []string{tc.first, tc.second, "2006-01-02"}}}}
			cmp, err := CompareFilesWithMode(old, new, schema, nil, "", CompareNormalized)
			if err != nil || cmp.HasChanges() != tc.changed {
				t.Fatalf("compare = (%+v, %v), want changes: %v", cmp, err, tc.changed)
			}
		})
	}
}

func TestCompareNormalizedKeyValidation(t *testing.T) {
	good := writeTemp(t, "good.csv", "id\n0007\n")
	dup := writeTemp(t, "dup.csv", "id\n07\n7\n")
	missing := writeTemp(t, "missing.csv", "id\nsem valor\n")
	schema := &Schema{MissingValues: []string{"sem valor"}, Columns: []Column{{Name: "id", Type: "integer", Unique: true}}}
	for _, tc := range []struct{ name, old, new, want string }{
		{"indexed duplicate", dup, good, "key id=7 appears more than once (lines 2 and 3)"},
		{"streamed duplicate", good, dup, "key id=7 appears more than once (lines 2 and 3)"},
		{"missing key", good, missing, `line 2 has a missing key value in column "id"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if cmp, err := CompareFilesWithMode(tc.old, tc.new, schema, nil, "", CompareNormalized); cmp != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("compare = (%+v, %v), want %q", cmp, err, tc.want)
			}
		})
	}
}

func TestCompareNormalizedTextAndInvalidKeysStayExact(t *testing.T) {
	old := writeTemp(t, "old.csv", "id\n\" not a number \"\n")
	new := writeTemp(t, "new.csv", "id\nnot a number\n")
	for _, kind := range []string{"string", "integer", ""} {
		t.Run(kind+" key", func(t *testing.T) {
			schema := &Schema{}
			if kind != "" {
				schema.Columns = []Column{{Name: "id", Type: kind}}
			}
			raw, err := CompareFiles(old, new, schema, []string{"id"}, "")
			if err != nil || len(raw.Changed) != 1 {
				t.Fatalf("raw = (%+v, %v), want matching, trimmed keys", raw, err)
			}
			cmp, err := CompareFilesWithMode(old, new, schema, []string{"id"}, "", CompareNormalized)
			if err != nil || len(cmp.Added) != 1 || len(cmp.Removed) != 1 || cmp.Removed[0].Key["id"] != " not a number " {
				t.Fatalf("normalized = (%+v, %v), want different, untrimmed keys", cmp, err)
			}
			identical, err := CompareFilesWithMode(old, old, schema, []string{"id"}, "", CompareNormalized)
			if err != nil || identical.HasChanges() {
				t.Fatalf("identical fallback = (%+v, %v), want no changes", identical, err)
			}
		})
	}
}

func TestCompareNormalizedXLSXUsesStoredNumberPrecision(t *testing.T) {
	writeWorkbook := func(name string, value int64, dateStyle bool) string {
		t.Helper()
		path, workbook := newStyledXLSX(t, name)
		setXLSXCell(t, workbook, "dados", "A1", "id", 0)
		setXLSXCell(t, workbook, "dados", "B1", "reading", 0)
		setXLSXCell(t, workbook, "dados", "A2", "sample", 0)
		if err := workbook.SetCellInt("dados", "B2", value); err != nil {
			t.Fatal(err)
		}
		if dateStyle {
			style := newXLSXStyle(t, workbook, &excelize.Style{NumFmt: 14})
			if err := workbook.SetCellStyle("dados", "B2", "B2", style); err != nil {
				t.Fatal(err)
			}
		}
		saveXLSX(t, path, workbook)
		return path
	}
	old := writeWorkbook("old.xlsx", 9007199254740992, false)
	// The new cell has a date style, but the serial is out of range, so it
	// still needs to retain its stored number for the declared integer column.
	new := writeWorkbook("new.xlsx", 9007199254740993, true)
	csvPath := writeTemp(t, "reading.csv", "id;reading\nsample;9.007.199.254.740.993,0\n")
	schema := &Schema{Delimiter: ";", Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Unique: true}, {Name: "reading", Type: "integer"},
	}}
	want := []CellChange{{Column: "reading", Old: "9007199254740992", New: "9007199254740993"}}
	cmp, err := CompareFilesWithMode(old, new, schema, nil, "dados", CompareNormalized)
	if err != nil || len(cmp.Changed) != 1 || !reflect.DeepEqual(cmp.Changed[0].Changes, want) {
		t.Fatalf("compare = (%+v, %v), want distinct exact stored integers", cmp, err)
	}
	cmp, err = CompareFilesWithMode(csvPath, new, schema, nil, "dados", CompareNormalized)
	if err != nil || cmp.HasChanges() || cmp.Unchanged != 1 {
		t.Fatalf("mixed compare = (%+v, %v), want one unchanged exact integer", cmp, err)
	}
}

func TestCompareNormalizedXLSXDateKeys(t *testing.T) {
	xlsxPath, workbook := newStyledXLSX(t, "dates.xlsx")
	style := newXLSXStyle(t, workbook, &excelize.Style{NumFmt: 14})
	setXLSXCell(t, workbook, "dados", "A1", "id", 0)
	setXLSXCell(t, workbook, "dados", "A2", 46357, style) // 2026-12-01
	saveXLSX(t, xlsxPath, workbook)
	csvPath := writeTemp(t, "dates.csv", "id\n01/12/2026\n")
	schema := &Schema{Columns: []Column{{Name: "id", Type: "date", Unique: true, Formats: []string{"02/01/2006"}}}}
	for _, paths := range [][2]string{{csvPath, xlsxPath}, {xlsxPath, csvPath}} {
		cmp, err := CompareFilesWithMode(paths[0], paths[1], schema, nil, "dados", CompareNormalized)
		if err != nil || cmp.HasChanges() || cmp.Unchanged != 1 {
			t.Fatalf("compare = (%+v, %v), want one unchanged date key", cmp, err)
		}
	}
}
