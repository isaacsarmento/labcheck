package labcheck

import (
	"encoding/csv"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

func TestProfileFileSheetRaggedCSV(t *testing.T) {
	path := writeTemp(t, "dados.csv", "valor;misto;grupo\n"+
		"24,5;1; zeta \n"+
		"12,5;true;gama\n"+
		"NA;2026-01-02;alfa\n"+
		"10,0;7\n"+
		"-1,0;4;beta;ignorado\n"+
		"24,5;foo;delta\n"+
		"-;2;alfa\n"+
		"0,5;3;zeta\n"+
		"1,0;5;epsilon\n"+
		"2,0;6;gama\n")

	profile, err := ProfileFileSheet(path, "")
	if err != nil {
		t.Fatal(err)
	}
	if profile.File != path || profile.Rows != 10 {
		t.Errorf("profile file and rows = (%q, %d), want (%q, 10)", profile.File, profile.Rows, path)
	}
	wantColumns := []ColumnProfile{
		{
			Name: "valor", Type: "number", Missing: 2, MissingPct: 20, Unique: 7,
			Min: floatPtr(-1), Max: floatPtr(24.5), Mean: floatPtr(9.25),
			TopValues: []string{"24,5", "-1,0", "0,5", "1,0", "10,0"},
		},
		{
			Name: "misto", Type: "string", Unique: 10,
			TopValues: []string{"1", "2", "2026-01-02", "3", "4"},
		},
		{
			Name: "grupo", Type: "string", Missing: 1, MissingPct: 10, Unique: 6,
			TopValues: []string{"alfa", "gama", "zeta", "beta", "delta"},
		},
	}
	if !reflect.DeepEqual(profile.Columns, wantColumns) {
		t.Errorf("columns = %+v, want %+v", profile.Columns, wantColumns)
	}
	wantSchema := &Schema{Columns: []Column{
		{Name: "valor", Type: "number"},
		{Name: "misto", Type: "string", Required: true, Unique: true},
		{Name: "grupo", Type: "string"},
	}}
	if !reflect.DeepEqual(profile.Schema, wantSchema) {
		t.Errorf("suggested schema = %+v, want %+v", profile.Schema, wantSchema)
	}
}

func TestProfileFileSheetNumericAccumulation(t *testing.T) {
	path := writeTemp(t, "numeros.csv", "ordem;zero_negativo;zeros\n"+
		"1e16;-0;+0\n"+
		"-1e16;-0;-0\n"+
		"1;-0;+0\n")
	profile, err := ProfileFileSheet(path, "")
	if err != nil {
		t.Fatal(err)
	}
	negZero := math.Copysign(0, -1)
	want := [][3]float64{{-1e16, 1e16, 1.0 / 3}, {negZero, negZero, 0}, {negZero, 0, 0}}
	if len(profile.Columns) != len(want) {
		t.Fatalf("profile has %d columns, want %d", len(profile.Columns), len(want))
	}
	for i, col := range profile.Columns {
		for j, got := range []*float64{col.Min, col.Max, col.Mean} {
			stat := [3]string{"min", "max", "mean"}[j]
			if got == nil {
				t.Errorf("%s: missing %s", col.Name, stat)
			} else if math.Float64bits(*got) != math.Float64bits(want[i][j]) {
				t.Errorf("%s: %s = %v, want %v", col.Name, stat, *got, want[i][j])
			}
		}
	}
}

func TestProfileFileSheetLateCSVError(t *testing.T) {
	path := writeTemp(t, "invalid.csv", "id;grupo\n"+strings.Repeat("1;ok\n", 12)+"2;\"unterminated")
	profile, err := ProfileFileSheet(path, "")
	var parseErr *csv.ParseError
	if profile != nil || !errors.As(err, &parseErr) || !errors.Is(err, csv.ErrQuote) || parseErr.Line != 14 {
		t.Fatalf("ProfileFileSheet() = (%+v, %v), want no profile and a CSV quote error on line 14", profile, err)
	}
}
