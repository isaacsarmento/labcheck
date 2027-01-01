package labcheck

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// writeXLSXWorkbookMetadata omits worksheet parts so the sheet list and the
// actual worksheet data can be tested independently.
func writeXLSXWorkbookMetadata(t *testing.T, sheet, relationship string) string {
	t.Helper()
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	parts := []struct{ name, xml string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
			<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
			<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>
		</Types>`},
		{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
			<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/>
		</Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"
			xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
			<sheets>` + sheet + `</sheets>
		</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + relationship + `</Relationships>`},
	}
	for _, part := range parts {
		entry, err := archive.Create(part.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, part.xml); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "workbook.xlsx")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadXLSXWorkbookWithoutSheets(t *testing.T) {
	path := writeXLSXWorkbookMetadata(t, "", "")
	if profile, err := ProfileFile(path); profile != nil || err == nil || !strings.Contains(err.Error(), "workbook has no sheets") {
		t.Fatalf("ProfileFile() = (%+v, %v), want no profile and a workbook has no sheets error", profile, err)
	}
}

func TestReadXLSXMissingWorksheetPart(t *testing.T) {
	path := writeXLSXWorkbookMetadata(t,
		`<sheet name="dados" sheetId="1" r:id="rId1"/>`,
		`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>`,
	)
	profile, err := ProfileFileSheet(path, "dados")
	var missing excelize.ErrSheetNotExist
	if profile != nil || !errors.As(err, &missing) || missing.SheetName != "dados" {
		t.Fatalf("ProfileFileSheet() = (%+v, %v), want no profile and a read error for worksheet dados", profile, err)
	}
}

func TestXLSXThaiBuiltInNumFmt(t *testing.T) {
	cases := []struct {
		id       int
		want     string
		date     bool
		timeOnly bool
	}{
		{62, "46357,75", false, false},
		{70, "46357,75", false, false},
		{71, "2026-12-01 18:00:00", true, false},
		{75, "18:00:00", true, true},
	}
	path, file := newStyledXLSX(t, "thai-formats.xlsx")
	setXLSXCell(t, file, "dados", "A1", "value", 0)
	for i, tc := range cases {
		style := newXLSXStyle(t, file, &excelize.Style{NumFmt: tc.id})
		setXLSXCell(t, file, "dados", fmt.Sprintf("A%d", i+2), 46357.75, style)
	}
	saveXLSX(t, path, file)

	table, err := readXLSX(path, "dados", ",")
	if err != nil {
		t.Fatal(err)
	}
	if len(table.rows) != len(cases) {
		t.Fatalf("got %d rows, want %d", len(table.rows), len(cases))
	}
	for i, tc := range cases {
		if row := table.rows[i]; len(row) != 1 || row[0] != tc.want {
			t.Errorf("numFmt %d row = %q, want [%q]", tc.id, row, tc.want)
		}
		if date, ok := table.dateAt(i, 0); ok != tc.date || date.timeOnly != tc.timeOnly {
			t.Errorf("numFmt %d got date=%v timeOnly=%v, want date=%v timeOnly=%v", tc.id, ok, date.timeOnly, tc.date, tc.timeOnly)
		}
	}
}

func TestAnalyzeXLSXFormatEscapedQuotes(t *testing.T) {
	for _, tc := range []struct {
		format string
		want   xlsxFormatKind
	}{
		{`0.00 "elapsed \"days\""`, xlsxFormatKind{}},
		{`"elapsed \"days\"" hh:mm`, xlsxFormatKind{date: true, timeOnly: true}},
	} {
		if got := analyzeXLSXFormat(tc.format); got != tc.want {
			t.Errorf("analyzeXLSXFormat(%q) = %+v, want %+v", tc.format, got, tc.want)
		}
	}
}
