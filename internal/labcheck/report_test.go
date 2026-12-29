package labcheck

import (
	"strings"
	"testing"
)

func TestRenderHTMLReportEscapesContent(t *testing.T) {
	result := &Result{
		File:        "dados<script>.csv",
		Rows:        4,
		Columns:     2,
		Errors:      1,
		Warnings:    1,
		Conformance: 75,
		Issues: []Issue{
			{Severity: "error", Rule: "bad_value", Line: 2, Column: "x", Value: "<b>1</b>", Message: "has <script>alert(1)</script>"},
			{Severity: "warning", Rule: "possible_outlier", Line: 3, Column: "y", Value: "999", Message: "far away"},
		},
	}

	report, err := Render(result, "html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<!DOCTYPE html>",
		"<title>labcheck report: dados&lt;script&gt;.csv</title>",
		"bad_value",
		"&lt;b&gt;1&lt;/b&gt;",
		"has &lt;script&gt;alert(1)&lt;/script&gt;",
		"75.0%",
		"<strong>4</strong>rows",
		"<strong>2</strong>columns",
		"<strong>1</strong>error",
		"<strong>1</strong>warning",
		`class="error"`,
		`class="warning"`,
		"<style>",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("html report missing %q", want)
		}
	}
	for _, unwanted := range []string{"<script>", "<b>1</b>"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("html report contains unescaped %q", unwanted)
		}
	}

	if _, err := Render(result, "pdf"); err == nil || !strings.Contains(err.Error(), "html") {
		t.Errorf("expected unknown format error mentioning html, got %v", err)
	}
}

func TestRenderHTMLCleanResult(t *testing.T) {
	report, err := Render(&Result{
		File:        "ok.csv",
		Rows:        2,
		Columns:     1,
		Conformance: 100,
		Issues:      []Issue{},
	}, "html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report, "No issues found.") {
		t.Error("expected clean html report to say no issues were found")
	}
}

func TestRenderReportFormats(t *testing.T) {
	result := &Result{
		File:        "dados.csv",
		Rows:        3,
		Columns:     2,
		Errors:      1,
		Warnings:    1,
		Conformance: 66.7,
		Issues: []Issue{
			{Severity: "error", Rule: "invalid_number", Line: 2, Column: "valor", Value: "a|b", Message: "value is not a number"},
			{Severity: "warning", Rule: "possible_outlier", Line: 3, Column: "valor", Value: "999", Message: "value is far away"},
		},
	}

	text, err := Render(result, "text")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"labcheck: dados.csv",
		"3 rows, 2 columns, 1 error, 1 warning, 66.7% of rows conform",
		`ERROR   line 2, column valor [invalid_number] value is not a number (value: "a|b")`,
		`WARNING line 3, column valor [possible_outlier] value is far away (value: "999")`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text report missing %q:\n%s", want, text)
		}
	}

	markdown, err := Render(result, "markdown")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# labcheck report",
		"- Conformance: 66.7% of rows",
		`| error | 2 | valor | invalid_number | a\|b | value is not a number |`,
		`| warning | 3 | valor | possible_outlier | 999 | value is far away |`,
	} {
		if !strings.Contains(markdown, want) {
			t.Errorf("markdown report missing %q:\n%s", want, markdown)
		}
	}

	jsonReport, err := Render(result, "json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"file": "dados.csv"`,
		`"rule": "invalid_number"`,
		`"value": "a|b"`,
		`"conformance_percent": 66.7`,
	} {
		if !strings.Contains(jsonReport, want) {
			t.Errorf("json report missing %q:\n%s", want, jsonReport)
		}
	}
}

func TestRenderMarkdownReportEscapesDynamicValues(t *testing.T) {
	result := &Result{
		File:        "dados`<script>\r\n.csv",
		Rows:        3,
		Columns:     2,
		Errors:      2,
		Warnings:    1,
		Conformance: 33.3,
		Issues: []Issue{
			{
				Severity: "error",
				Rule:     "value_not_allowed",
				Line:     2,
				Column:   "co|l`una",
				Value:    `a\|b`,
				Message:  "value | `x` <b>html</b>\r\nsecond line",
			},
			{
				Severity: "error",
				Rule:     "cross_field_violation",
				Line:     3,
				Column:   "valor\ncol",
				Value:    "linha1\nlinha2",
				Message:  "left > right does not hold (left=linha1\nlinha2, right=a|b)",
			},
			{
				Severity: "warning",
				Rule:     "possible_outlier",
				Line:     4,
				Column:   "valor",
				Value:    "999",
				Message:  "value is far from the rest of the column, check for a unit mix-up",
			},
		},
	}

	report, err := Render(result, "markdown")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"- File: ``dados`<script> .csv``\n",
		"| error | 2 | co\\|l`una | value_not_allowed | a\\\\\\|b | value \\| `x` <b>html</b> second line |",
		"| error | 3 | valor col | cross_field_violation | linha1 linha2 | left > right does not hold (left=linha1 linha2, right=a\\|b) |",
		"| warning | 4 | valor | possible_outlier | 999 | value is far from the rest of the column, check for a unit mix-up |",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("markdown report missing %q:\n%s", want, report)
		}
	}
	for _, unwanted := range []string{"&lt;", "&gt;", "&amp;", "\r"} {
		if strings.Contains(report, unwanted) {
			t.Errorf("markdown report contains %q:\n%s", unwanted, report)
		}
	}

	shapes := markdownTableShapes(report)
	if len(shapes) != 1 {
		t.Fatalf("expected 1 markdown table, got %d:\n%s", len(shapes), report)
	}
	assertMarkdownTableShape(t, report, shapes[0], 5, 6)
}

func TestMarkdownCodeSpanEscapesBackticksAndNewlines(t *testing.T) {
	cases := map[string]string{
		"plain":          "`plain`",
		"a|b":            "`a|b`",
		"`x`":            "`` `x` ``",
		"a\r\nb":         "`a b`",
		" x ":            "`  x  `",
		"id`x, grupo\nx": "``id`x, grupo x``",
	}
	for input, want := range cases {
		if got := mdCode(input); got != want {
			t.Errorf("mdCode(%q) = %q, want %q", input, got, want)
		}
	}
}

func markdownTableShapes(markdown string) [][]int {
	var shapes [][]int
	inTable := false
	for _, line := range strings.Split(markdown, "\n") {
		if strings.HasPrefix(line, "|") {
			if !inTable {
				shapes = append(shapes, nil)
				inTable = true
			}
			shapes[len(shapes)-1] = append(shapes[len(shapes)-1], len(markdownTableCells(line)))
		} else {
			inTable = false
		}
	}
	return shapes
}

func markdownTableCells(line string) []string {
	var cells []string
	var cell strings.Builder
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '\\':
			cell.WriteByte(line[i])
			if i+1 < len(line) {
				i++
				cell.WriteByte(line[i])
			}
		case '|':
			cells = append(cells, cell.String())
			cell.Reset()
		default:
			cell.WriteByte(line[i])
		}
	}
	cells = append(cells, cell.String())
	if len(cells) > 0 && cells[0] == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

func assertMarkdownTableShape(t *testing.T, markdown string, shape []int, rows, columns int) {
	t.Helper()
	if len(shape) != rows {
		t.Errorf("markdown table has %d rows, want %d:\n%s", len(shape), rows, markdown)
	}
	for i, got := range shape {
		if got != columns {
			t.Errorf("markdown table row %d has %d columns, want %d:\n%s", i+1, got, columns, markdown)
		}
	}
}
