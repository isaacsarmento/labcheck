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
