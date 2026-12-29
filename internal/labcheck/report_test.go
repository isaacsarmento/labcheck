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
