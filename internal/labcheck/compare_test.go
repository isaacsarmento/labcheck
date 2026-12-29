package labcheck

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestCompareReportsAddedRemovedAndChangedRows(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;valor;grupo\n"+
		"1;10,0;controle\n"+
		"2;20,0;controle\n"+
		"3;30,0;tratamento\n")
	newPath := writeTemp(t, "v2.csv", "id;valor;grupo\n"+
		"1;10,0;controle\n"+
		"2;25,5;controle\n"+
		"4;40,0;tratamento\n")
	schema := &Schema{
		Delimiter: ";",
		Decimal:   ",",
		Columns: []Column{
			{Name: "id", Type: "string", Unique: true},
			{Name: "valor", Type: "number"},
			{Name: "grupo", Type: "string"},
		},
	}

	cmp, err := CompareFiles(oldPath, newPath, schema, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cmp.Key, []string{"id"}) {
		t.Errorf("expected inferred key [id], got %v", cmp.Key)
	}
	if cmp.OldRows != 3 || cmp.NewRows != 3 || cmp.Unchanged != 1 {
		t.Errorf("unexpected counts: %+v", cmp)
	}
	if len(cmp.Changed) != 1 || len(cmp.Added) != 1 || len(cmp.Removed) != 1 {
		t.Fatalf("expected 1 changed, 1 added, 1 removed, got %+v", cmp)
	}
	changed := cmp.Changed[0]
	if changed.OldLine != 3 || changed.NewLine != 3 || changed.Key["id"] != "2" {
		t.Errorf("unexpected changed row: %+v", changed)
	}
	wantChange := CellChange{Column: "valor", Old: "20,0", New: "25,5"}
	if len(changed.Changes) != 1 || changed.Changes[0] != wantChange {
		t.Errorf("unexpected cell changes: %+v", changed.Changes)
	}
	if cmp.Added[0].Line != 4 || cmp.Added[0].Key["id"] != "4" || cmp.Added[0].Values["valor"] != "40,0" {
		t.Errorf("unexpected added row: %+v", cmp.Added[0])
	}
	if cmp.Removed[0].Line != 4 || cmp.Removed[0].Key["id"] != "3" {
		t.Errorf("unexpected removed row: %+v", cmp.Removed[0])
	}
	if !cmp.HasChanges() {
		t.Error("expected HasChanges to be true")
	}
}

func TestCompareInfersCompositeUniqueKey(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;coleta;valor\n"+
		"1;2026-01-01;10\n"+
		"1;2026-01-02;20\n")
	newPath := writeTemp(t, "v2.csv", "id;coleta;valor\n"+
		"1;2026-01-02;20\n"+
		"1;2026-01-01;10\n")
	schema := &Schema{
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "coleta", Type: "date"},
			{Name: "valor", Type: "number"},
		},
		UniqueKeys: [][]string{{"id", "coleta"}},
	}

	cmp, err := CompareFiles(oldPath, newPath, schema, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cmp.Key, []string{"id", "coleta"}) {
		t.Errorf("expected composite key, got %v", cmp.Key)
	}
	if cmp.Unchanged != 2 || cmp.HasChanges() {
		t.Errorf("expected reordered rows to match with no changes: %+v", cmp)
	}
}

func TestCompareCompositeKeyWithSeparatorsDoesNotCollide(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;nome;valor\n"+
		"\"x\x1fy\";z;1\n"+
		"\"a\nb\x1fc\";d;3\n")
	newPath := writeTemp(t, "v2.csv", "id;nome;valor\n"+
		"x;\"y\x1fz\";2\n"+
		"\"a\nb\";\"c\x1fd\";4\n")
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "nome", Type: "string"},
			{Name: "valor", Type: "number"},
		},
	}

	cmp, err := CompareFiles(oldPath, newPath, schema, []string{"id", "nome"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if cmp.Unchanged != 0 || len(cmp.Changed) != 0 || len(cmp.Removed) != 2 || len(cmp.Added) != 2 {
		t.Fatalf("expected two removed and two added rows with no matches, got %+v", cmp)
	}
	if cmp.Removed[0].Key["id"] != "x\x1fy" || cmp.Removed[0].Key["nome"] != "z" {
		t.Errorf("unexpected removed key: %+v", cmp.Removed[0].Key)
	}
	if cmp.Removed[1].Key["id"] != "a\nb\x1fc" || cmp.Removed[1].Key["nome"] != "d" {
		t.Errorf("unexpected removed key: %+v", cmp.Removed[1].Key)
	}
	if cmp.Added[0].Key["id"] != "x" || cmp.Added[0].Key["nome"] != "y\x1fz" {
		t.Errorf("unexpected added key: %+v", cmp.Added[0].Key)
	}
	if cmp.Added[1].Key["id"] != "a\nb" || cmp.Added[1].Key["nome"] != "c\x1fd" {
		t.Errorf("unexpected added key: %+v", cmp.Added[1].Key)
	}

	encoded := compositeKey([]string{"x\x1fy", "z"})
	text, err := RenderComparison(cmp, "text")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "id=x\x1fy, nome=z") || !strings.Contains(text, "id=x, nome=y\x1fz") {
		t.Errorf("text report should show original key values:\n%s", text)
	}
	if strings.Contains(text, encoded) {
		t.Errorf("text report leaked internal key encoding %q:\n%s", encoded, text)
	}

	markdown, err := RenderComparison(cmp, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(markdown, "id=x\x1fy, nome=z") || !strings.Contains(markdown, "id=x, nome=y\x1fz") {
		t.Errorf("markdown report should show original key values:\n%s", markdown)
	}
	if strings.Contains(markdown, encoded) {
		t.Errorf("markdown report leaked internal key encoding %q:\n%s", encoded, markdown)
	}

	jsonReport, err := RenderComparison(cmp, "json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded Comparison
	if err := json.Unmarshal([]byte(jsonReport), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Removed) != 2 || decoded.Removed[0].Key["id"] != "x\x1fy" || decoded.Added[0].Key["nome"] != "y\x1fz" {
		t.Errorf("json report should show original key values: %+v", decoded)
	}
	if strings.Contains(jsonReport, `3:x\u001fy`) || strings.Contains(jsonReport, `5:a\nb\u001fc`) {
		t.Errorf("json report leaked internal key encoding:\n%s", jsonReport)
	}

	dupPath := writeTemp(t, "dup.csv", "id;nome;valor\n"+
		"\"x\x1fy\";z;1\n"+
		"\"x\x1fy\";z;2\n")
	if _, err := CompareFiles(dupPath, newPath, schema, []string{"id", "nome"}, ""); err == nil ||
		!strings.Contains(err.Error(), "id=x\x1fy, nome=z") || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("expected duplicate key error with original values, got %v", err)
	}
}

func TestCompareKeyHandling(t *testing.T) {
	schema := &Schema{
		Delimiter: ";",
		Columns: []Column{
			{Name: "id", Type: "string"},
			{Name: "valor", Type: "number"},
		},
	}
	oldPath := writeTemp(t, "v1.csv", "id;valor\n1;10\n2;20\n")
	newPath := writeTemp(t, "v2.csv", "id;valor\n1;10\n2;25\n")
	goodPath := writeTemp(t, "good.csv", "id;valor\n1;10\n")

	if _, err := CompareFiles(oldPath, newPath, schema, nil, ""); err == nil || !strings.Contains(err.Error(), "cannot infer") {
		t.Errorf("expected key inference error, got %v", err)
	}
	cmp, err := CompareFiles(oldPath, newPath, schema, []string{"id"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmp.Changed) != 1 || cmp.Changed[0].Key["id"] != "2" {
		t.Errorf("expected explicit key to detect the change, got %+v", cmp)
	}
	if _, err := CompareFiles(oldPath, newPath, schema, []string{"ausente"}, ""); err == nil || !strings.Contains(err.Error(), "not in the file") {
		t.Errorf("expected missing key column error, got %v", err)
	}
	if _, err := CompareFiles(oldPath, newPath, schema, []string{"id"}, "Sheet1"); err == nil || !strings.Contains(err.Error(), "XLSX") {
		t.Errorf("expected sheet error for CSV files, got %v", err)
	}

	dupPath := writeTemp(t, "dup.csv", "id;valor\n1;10\n1;20\n")
	if _, err := CompareFiles(dupPath, goodPath, schema, []string{"id"}, ""); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Errorf("expected duplicate key error, got %v", err)
	}
	missingPath := writeTemp(t, "missing.csv", "id;valor\n;10\n")
	if _, err := CompareFiles(missingPath, goodPath, schema, []string{"id"}, ""); err == nil || !strings.Contains(err.Error(), "missing key value") {
		t.Errorf("expected missing key value error, got %v", err)
	}
}

func TestCompareDetectsColumnChanges(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id,grupo\n1,controle\n2,tratamento\n")
	newPath := writeTemp(t, "v2.csv", "id,grupo,peso\n1,controle,12\n2,tratamento,\n")
	schema := &Schema{Columns: []Column{
		{Name: "id", Type: "string"},
		{Name: "grupo", Type: "string"},
	}}

	cmp, err := CompareFiles(oldPath, newPath, schema, []string{"id"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cmp.AddedColumns, []string{"peso"}) {
		t.Errorf("expected added column peso, got %v", cmp.AddedColumns)
	}
	if len(cmp.RemovedColumns) != 0 {
		t.Errorf("did not expect removed columns, got %v", cmp.RemovedColumns)
	}
	if len(cmp.Changed) != 1 || cmp.Unchanged != 1 {
		t.Fatalf("expected one changed and one unchanged row, got %+v", cmp)
	}
	want := CellChange{Column: "peso", Old: "", New: "12"}
	if len(cmp.Changed[0].Changes) != 1 || cmp.Changed[0].Changes[0] != want {
		t.Errorf("unexpected changes: %+v", cmp.Changed[0].Changes)
	}
}

func TestCompareXLSXSheets(t *testing.T) {
	makeBook := func(name string, rows [][]string) string {
		return writeXLSX(t, name, []xlsxSheet{{"dados", rows}})
	}
	oldPath := makeBook("v1.xlsx", [][]string{
		{"id", "valor"},
		{"1", "10,0"},
		{"2", "20,0"},
	})
	newPath := makeBook("v2.xlsx", [][]string{
		{"id", "valor"},
		{"1", "12,5"},
		{"2", "20,0"},
	})
	schema := &Schema{
		Decimal: ",",
		Columns: []Column{
			{Name: "id", Type: "string", Unique: true},
			{Name: "valor", Type: "number"},
		},
	}

	cmp, err := CompareFiles(oldPath, newPath, schema, nil, "dados")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmp.Changed) != 1 || cmp.Unchanged != 1 {
		t.Fatalf("expected one changed and one unchanged XLSX row, got %+v", cmp)
	}
	if cmp.Changed[0].Changes[0].New != "12,5" {
		t.Errorf("unexpected XLSX numeric change: %+v", cmp.Changed[0].Changes)
	}
}

func TestRenderComparisonFormats(t *testing.T) {
	cmp := &Comparison{
		OldFile: "v1.csv",
		NewFile: "v2.csv",
		Key:     []string{"id"},
		Columns: []string{"id", "valor"},
		OldRows: 2,
		NewRows: 2,
		Changed: []ChangedRow{{
			OldLine: 2,
			NewLine: 2,
			Key:     map[string]string{"id": "1"},
			Changes: []CellChange{{Column: "valor", Old: "10", New: "12"}},
		}},
		Added: []RowDiff{{
			Line:   3,
			Key:    map[string]string{"id": "2"},
			Values: map[string]string{"id": "2", "valor": "20"},
		}},
		Removed: []RowDiff{},
	}

	text, err := RenderComparison(cmp, "text")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"CHANGED line 2 -> line 2 (id=1)",
		`valor: "10" -> "12"`,
		"ADDED   line 3 (id=2)",
		`valor="20"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text report missing %q:\n%s", want, text)
		}
	}

	markdown, err := RenderComparison(cmp, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"| id=1 | 2 | 2 | valor | 10 | 12 |",
		"## Added",
		"| 3 | id=2 | 20 |",
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("markdown report missing %q:\n%s", want, markdown)
		}
	}

	jsonReport, err := RenderComparison(cmp, "json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonReport, `"new_file": "v2.csv"`) || !strings.Contains(jsonReport, `"column": "valor"`) {
		t.Errorf("unexpected json report:\n%s", jsonReport)
	}

	if _, err := RenderComparison(cmp, "pdf"); err == nil || !strings.Contains(err.Error(), "markdown") {
		t.Errorf("expected unknown format error, got %v", err)
	}
}

func TestRenderComparisonMarkdownEscapesDynamicValues(t *testing.T) {
	cmp := &Comparison{
		OldFile: "v1`old\r\n.csv",
		NewFile: "v2|new.csv",
		Key:     []string{"id`x", "grupo\nx"},
		Columns: []string{"id`x", "grupo\nx", "va|l`or", "nota\\x"},
		OldRows: 2,
		NewRows: 3,
		Changed: []ChangedRow{{
			OldLine: 2,
			NewLine: 2,
			Key:     map[string]string{"id`x": "a|b", "grupo\nx": "g\\|x"},
			Changes: []CellChange{
				{Column: "va|l`or", Old: "1\r\n2", New: "3|4"},
				{Column: "nota\\x", Old: "<b>old</b>", New: "novo `ok`"},
			},
		}},
		Added: []RowDiff{{
			Line: 3,
			Key:  map[string]string{"id`x": "c|d", "grupo\nx": "linha1\nlinha2"},
			Values: map[string]string{
				"id`x":     "c|d",
				"grupo\nx": "linha1\nlinha2",
				"va|l`or":  "5\\|6",
				"nota\\x":  "<script>alert(1)</script>",
			},
		}},
		Removed: []RowDiff{{
			Line: 4,
			Key:  map[string]string{"id`x": "e`f", "grupo\nx": "g|h"},
			Values: map[string]string{
				"id`x":     "e`f",
				"grupo\nx": "g|h",
				"va|l`or":  "7\r\n8",
				"nota\\x":  "texto\\|fim",
			},
		}},
		AddedColumns:   []string{"peso|`x", "obs\n2"},
		RemovedColumns: []string{"antigo`x"},
	}

	markdown, err := RenderComparison(cmp, "markdown")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"- Old file: ``v1`old .csv`` (2 rows)\n",
		"- New file: `v2|new.csv` (3 rows)\n",
		"- Key: ``id`x, grupo x``\n",
		"Columns added: ``peso|`x``, `obs 2`\n\n",
		"Columns removed: ``antigo`x``\n\n",
		"| id`x=a\\|b, grupo x=g\\\\\\|x | 2 | 2 | va\\|l`or | 1 2 | 3\\|4 |",
		"| id`x=a\\|b, grupo x=g\\\\\\|x | 2 | 2 | nota\\\\x | <b>old</b> | novo `ok` |",
		"| 3 | id`x=c\\|d, grupo x=linha1 linha2 | 5\\\\\\|6 | <script>alert(1)</script> |",
		"| 4 | id`x=e`f, grupo x=g\\|h | 7 8 | texto\\\\\\|fim |",
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("comparison markdown missing %q:\n%s", want, markdown)
		}
	}
	for _, unwanted := range []string{"&lt;", "&gt;", "&amp;", "\r"} {
		if strings.Contains(markdown, unwanted) {
			t.Errorf("comparison markdown contains %q:\n%s", unwanted, markdown)
		}
	}

	shapes := markdownTableShapes(markdown)
	if len(shapes) != 3 {
		t.Fatalf("expected 3 markdown tables, got %d:\n%s", len(shapes), markdown)
	}
	assertMarkdownTableShape(t, markdown, shapes[0], 4, 6)
	assertMarkdownTableShape(t, markdown, shapes[1], 3, 4)
	assertMarkdownTableShape(t, markdown, shapes[2], 3, 4)
}

func TestCompareReportsPhysicalLinesForMultilineCSV(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;nota;valor\n"+ // line 1
		"1;\"a\nb\";10\n"+ // lines 2-3
		"2;\"c\nd\ne\";20\n"+ // lines 4-6
		"3;\"f\ng\";30\n") // lines 7-8
	newPath := writeTemp(t, "v2.csv", "id;nota;valor\n"+ // line 1
		"1;\"a\nb\";10\n"+ // lines 2-3
		"4;\"g\nh\";40\n"+ // lines 4-5
		"2;\"c\nd\ne\";25\n") // lines 6-8
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "nota", Type: "string"},
		{Name: "valor", Type: "number"},
	}}

	cmp, err := CompareFiles(oldPath, newPath, schema, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if cmp.Unchanged != 1 || len(cmp.Changed) != 1 || len(cmp.Added) != 1 || len(cmp.Removed) != 1 {
		t.Fatalf("unexpected comparison: %+v", cmp)
	}
	changed := cmp.Changed[0]
	if changed.OldLine != 4 || changed.NewLine != 6 || changed.Key["id"] != "2" {
		t.Errorf("unexpected changed row: %+v", changed)
	}
	if len(changed.Changes) != 1 || changed.Changes[0] != (CellChange{Column: "valor", Old: "20", New: "25"}) {
		t.Errorf("unexpected cell changes: %+v", changed.Changes)
	}
	if added := cmp.Added[0]; added.Line != 4 || added.Key["id"] != "4" {
		t.Errorf("unexpected added row: %+v", added)
	}
	if removed := cmp.Removed[0]; removed.Line != 7 || removed.Key["id"] != "3" {
		t.Errorf("unexpected removed row: %+v", removed)
	}

	data, err := json.Marshal(cmp)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Added []struct {
			Line int `json:"line"`
		} `json:"added"`
		Removed []struct {
			Line int `json:"line"`
		} `json:"removed"`
		Changed []struct {
			OldLine int `json:"old_line"`
			NewLine int `json:"new_line"`
		} `json:"changed"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Added) != 1 || decoded.Added[0].Line != 4 {
		t.Errorf("unexpected JSON added lines: %+v", decoded.Added)
	}
	if len(decoded.Removed) != 1 || decoded.Removed[0].Line != 7 {
		t.Errorf("unexpected JSON removed lines: %+v", decoded.Removed)
	}
	if len(decoded.Changed) != 1 || decoded.Changed[0].OldLine != 4 || decoded.Changed[0].NewLine != 6 {
		t.Errorf("unexpected JSON changed lines: %+v", decoded.Changed)
	}
}

func TestCompareDuplicateKeyErrorUsesPhysicalLines(t *testing.T) {
	oldPath := writeTemp(t, "v1.csv", "id;nota\n"+ // line 1
		"1;\"a\nb\"\n"+ // lines 2-3
		"1;\"c\nd\"\n") // lines 4-5
	newPath := writeTemp(t, "v2.csv", "id;nota\n1;ok\n")
	schema := &Schema{Delimiter: ";", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "nota", Type: "string"},
	}}

	_, err := CompareFiles(oldPath, newPath, schema, nil, "")
	if err == nil || !strings.Contains(err.Error(), "lines 2 and 4") {
		t.Errorf("expected duplicate key error citing lines 2 and 4, got %v", err)
	}
}
