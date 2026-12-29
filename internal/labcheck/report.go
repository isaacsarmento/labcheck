package labcheck

import (
	"encoding/json"
	"fmt"
	"strings"
)

func Render(result *Result, format string) (string, error) {
	switch format {
	case "json":
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data) + "\n", nil
	case "text":
		return renderText(result), nil
	case "markdown", "md":
		return renderMarkdown(result), nil
	default:
		return "", fmt.Errorf("unknown format %q, use text, json or markdown", format)
	}
}

func renderText(r *Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "labcheck: %s\n", r.File)
	fmt.Fprintf(&b, "%d rows, %d columns, %d errors, %d warnings, %.1f%% of rows conform\n\n",
		r.Rows, r.Columns, r.Errors, r.Warnings, r.Conformance)
	if len(r.Issues) == 0 {
		b.WriteString("No issues found.\n")
		return b.String()
	}
	for _, issue := range r.Issues {
		where := fmt.Sprintf("line %d", issue.Line)
		if issue.Column != "" {
			where += ", column " + issue.Column
		}
		fmt.Fprintf(&b, "%-7s %s [%s] %s", strings.ToUpper(issue.Severity), where, issue.Rule, issue.Message)
		if issue.Value != "" {
			fmt.Fprintf(&b, " (value: %q)", issue.Value)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func renderMarkdown(r *Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# labcheck report\n\n")
	fmt.Fprintf(&b, "- File: `%s`\n- Rows: %d\n- Columns: %d\n- Errors: %d\n- Warnings: %d\n- Conformance: %.1f%% of rows\n\n",
		r.File, r.Rows, r.Columns, r.Errors, r.Warnings, r.Conformance)
	if len(r.Issues) == 0 {
		b.WriteString("No issues found.\n")
		return b.String()
	}
	b.WriteString("| Severity | Line | Column | Rule | Value | Message |\n")
	b.WriteString("| --- | ---: | --- | --- | --- | --- |\n")
	for _, issue := range r.Issues {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %s |\n",
			issue.Severity, issue.Line, issue.Column, issue.Rule,
			strings.ReplaceAll(issue.Value, "|", "\\|"), issue.Message)
	}
	return b.String()
}

func RenderProfile(p *Profile, format string) (string, error) {
	switch format {
	case "json":
		data, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data) + "\n", nil
	case "text":
		var b strings.Builder
		fmt.Fprintf(&b, "labcheck profile: %s\n%d rows\n\n", p.File, p.Rows)
		for _, col := range p.Columns {
			fmt.Fprintf(&b, "%s (%s): %d unique, %.1f%% missing",
				col.Name, col.Type, col.Unique, col.MissingPct)
			if col.Min != nil {
				fmt.Fprintf(&b, ", min %g, max %g, mean %.2f", *col.Min, *col.Max, *col.Mean)
			}
			if len(col.TopValues) > 0 && col.Type == "string" {
				fmt.Fprintf(&b, ", top: %s", strings.Join(col.TopValues, ", "))
			}
			b.WriteString("\n")
		}
		b.WriteString("\nRun with --format json to get a suggested schema you can save and edit.\n")
		return b.String(), nil
	default:
		return "", fmt.Errorf("unknown format %q, use text or json", format)
	}
}
