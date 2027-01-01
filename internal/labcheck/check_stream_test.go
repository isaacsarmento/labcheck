package labcheck

import (
	"reflect"
	"strings"
	"testing"
)

func TestCheckCSVStreamPreservesIssueOrderAndPhysicalLines(t *testing.T) {
	path := writeTemp(t, "medidas.csv", "\ufeffid;valor;nota\r\nA;10,0;\"duas\r\nlinhas\"\r\n\r\nA;ruim;ok\r\nB;20,0\r\n")
	schema := &Schema{Delimiter: ";", Decimal: ",", Columns: []Column{
		{Name: "id", Type: "string", Unique: true},
		{Name: "valor", Type: "number"},
		{Name: "nota", Type: "string"},
	}}
	got, err := CheckFile(path, schema)
	if err != nil {
		t.Fatal(err)
	}
	want := &Result{File: path, Rows: 3, Columns: 3, Errors: 3, Conformance: 100.0 / 3, Issues: []Issue{
		{Severity: "error", Rule: "duplicate_value", Line: 5, Column: "id", Value: "A", Message: "value already appears on line 2"},
		{Severity: "error", Rule: "invalid_number", Line: 5, Column: "valor", Value: "ruim", Message: "value is not a number"},
		{Severity: "error", Rule: "ragged_row", Line: 6, Message: "row has 2 fields, header has 3"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("check result = %+v\nwant %+v", got, want)
	}
}

func TestCheckCSVStreamDiscardsPartialResultOnParseError(t *testing.T) {
	path := writeTemp(t, "bad.csv", "id;value\nA;bad\nB;3\nC;\"unterminated")
	schema := &Schema{Delimiter: ";", Columns: []Column{{Name: "id", Type: "string"}, {Name: "value", Type: "number"}}}
	if result, err := CheckFile(path, schema); result != nil || err == nil || !strings.Contains(err.Error(), "cannot parse CSV:") {
		t.Fatalf("CheckFile = (%+v, %v), want no report and a CSV syntax error", result, err)
	}
}
