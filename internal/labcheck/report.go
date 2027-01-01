package labcheck

import (
	"encoding/json"
	"fmt"
	"html"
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
	case "html":
		return renderHTML(result), nil
	default:
		return "", fmt.Errorf("unknown format %q, use text, json, markdown or html", format)
	}
}

func renderText(r *Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "labcheck: %s\n", r.File)
	fmt.Fprintf(&b, "%d %s, %d %s, %d %s, %d %s, %.1f%% of rows conform\n\n",
		r.Rows, plural(r.Rows, "row"), r.Columns, plural(r.Columns, "column"),
		r.Errors, plural(r.Errors, "error"), r.Warnings, plural(r.Warnings, "warning"), r.Conformance)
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
	fmt.Fprintf(&b, "- File: %s\n- Rows: %d\n- Columns: %d\n- Errors: %d\n- Warnings: %d\n- Conformance: %.1f%% of rows\n\n",
		mdCode(r.File), r.Rows, r.Columns, r.Errors, r.Warnings, r.Conformance)
	if len(r.Issues) == 0 {
		b.WriteString("No issues found.\n")
		return b.String()
	}
	b.WriteString("| Severity | Line | Column | Rule | Value | Message |\n")
	b.WriteString("| --- | ---: | --- | --- | --- | --- |\n")
	for _, issue := range r.Issues {
		fmt.Fprintf(&b, "| %s | %d | %s | %s | %s | %s |\n",
			mdCell(issue.Severity), issue.Line, mdCell(issue.Column), mdCell(issue.Rule),
			mdCell(issue.Value), mdCell(issue.Message))
	}
	return b.String()
}

func renderHTML(r *Result) string {
	esc := html.EscapeString
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n")
	b.WriteString("<meta charset=\"utf-8\">\n")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n")
	fmt.Fprintf(&b, "<title>labcheck report: %s</title>\n", esc(r.File))
	b.WriteString(`<style>
body { font-family: system-ui, -apple-system, "Segoe UI", Roboto, sans-serif; color: #1f2328; background: #ffffff; margin: 2rem auto; max-width: 960px; padding: 0 1rem; line-height: 1.5; }
h1 { font-size: 1.5rem; margin: 0; }
.subtitle { color: #57606a; margin: .25rem 0 1.5rem; word-break: break-all; }
.summary { display: flex; flex-wrap: wrap; gap: .75rem; margin: 0 0 1.5rem; padding: 0; list-style: none; }
.summary li { border: 1px solid #d0d7de; border-radius: .5rem; padding: .6rem .9rem; min-width: 6.5rem; }
.summary strong { display: block; font-size: 1.35rem; line-height: 1.2; }
table { width: 100%; border-collapse: collapse; font-size: .9rem; }
th, td { text-align: left; padding: .5rem .6rem; border-bottom: 1px solid #d8dee4; vertical-align: top; }
th { background: #f6f8fa; }
td.num { text-align: right; white-space: nowrap; }
code { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.error { color: #b42318; font-weight: 600; }
.warning { color: #9a6700; font-weight: 600; }
.ok { color: #1a7f37; font-weight: 600; }
@media print { body { margin: 0; max-width: none; } }
</style>
</head>
<body>
`)
	b.WriteString("<h1>labcheck report</h1>\n")
	fmt.Fprintf(&b, "<p class=\"subtitle\">%s</p>\n", esc(r.File))
	b.WriteString("<ul class=\"summary\">\n")
	fmt.Fprintf(&b, "<li><strong>%d</strong>%s</li>\n", r.Rows, plural(r.Rows, "row"))
	fmt.Fprintf(&b, "<li><strong>%d</strong>%s</li>\n", r.Columns, plural(r.Columns, "column"))
	fmt.Fprintf(&b, "<li><strong>%d</strong>%s</li>\n", r.Errors, plural(r.Errors, "error"))
	fmt.Fprintf(&b, "<li><strong>%d</strong>%s</li>\n", r.Warnings, plural(r.Warnings, "warning"))
	fmt.Fprintf(&b, "<li><strong>%.1f%%</strong>rows conform</li>\n", r.Conformance)
	b.WriteString("</ul>\n")
	if len(r.Issues) == 0 {
		b.WriteString("<p class=\"ok\">No issues found.</p>\n")
	} else {
		b.WriteString("<table>\n<thead>\n<tr><th>Severity</th><th>Line</th><th>Column</th><th>Rule</th><th>Value</th><th>Message</th></tr>\n</thead>\n<tbody>\n")
		for _, issue := range r.Issues {
			severityClass := "error"
			if issue.Severity != "error" {
				severityClass = "warning"
			}
			fmt.Fprintf(&b, "<tr><td class=\"%s\">%s</td><td class=\"num\">%d</td><td>%s</td><td><code>%s</code></td><td><code>%s</code></td><td>%s</td></tr>\n",
				severityClass, esc(issue.Severity), issue.Line, esc(issue.Column), esc(issue.Rule), esc(issue.Value), esc(issue.Message))
		}
		b.WriteString("</tbody>\n</table>\n")
	}
	b.WriteString("</body>\n</html>\n")
	return b.String()
}

func RenderComparison(c *Comparison, format string) (string, error) {
	switch format {
	case "json":
		data, err := json.MarshalIndent(c, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data) + "\n", nil
	case "text":
		return renderComparisonText(c), nil
	case "markdown", "md":
		return renderComparisonMarkdown(c), nil
	default:
		return "", fmt.Errorf("unknown format %q, use text, json or markdown", format)
	}
}

func renderComparisonText(c *Comparison) string {
	var b strings.Builder
	fmt.Fprintf(&b, "labcheck compare: %s -> %s\n", c.OldFile, c.NewFile)
	fmt.Fprintf(&b, "key: %s\n", strings.Join(c.Key, ", "))
	fmt.Fprintf(&b, "old: %d %s, new: %d %s, %d unchanged, %d changed, %d added, %d removed\n",
		c.OldRows, plural(c.OldRows, "row"), c.NewRows, plural(c.NewRows, "row"),
		c.Unchanged, len(c.Changed), len(c.Added), len(c.Removed))
	if len(c.AddedColumns) > 0 {
		fmt.Fprintf(&b, "columns added: %s\n", strings.Join(c.AddedColumns, ", "))
	}
	if len(c.RemovedColumns) > 0 {
		fmt.Fprintf(&b, "columns removed: %s\n", strings.Join(c.RemovedColumns, ", "))
	}
	if !c.HasChanges() {
		b.WriteString("\nNo changes found.\n")
		return b.String()
	}
	b.WriteString("\n")
	for _, row := range c.Changed {
		fmt.Fprintf(&b, "CHANGED line %d -> line %d (%s)\n", row.OldLine, row.NewLine, comparisonKeyString(c.Key, row.Key))
		for _, change := range row.Changes {
			fmt.Fprintf(&b, "  %s: %q -> %q\n", change.Column, change.Old, change.New)
		}
	}
	for _, row := range c.Added {
		fmt.Fprintf(&b, "ADDED   line %d (%s)\n", row.Line, comparisonKeyString(c.Key, row.Key))
		if summary := rowSummary(c, row.Values); summary != "" {
			fmt.Fprintf(&b, "  %s\n", summary)
		}
	}
	for _, row := range c.Removed {
		fmt.Fprintf(&b, "REMOVED line %d (%s)\n", row.Line, comparisonKeyString(c.Key, row.Key))
		if summary := rowSummary(c, row.Values); summary != "" {
			fmt.Fprintf(&b, "  %s\n", summary)
		}
	}
	return b.String()
}

func renderComparisonMarkdown(c *Comparison) string {
	var b strings.Builder
	b.WriteString("# labcheck comparison\n\n")
	fmt.Fprintf(&b, "- Old file: %s (%d %s)\n", mdCode(c.OldFile), c.OldRows, plural(c.OldRows, "row"))
	fmt.Fprintf(&b, "- New file: %s (%d %s)\n", mdCode(c.NewFile), c.NewRows, plural(c.NewRows, "row"))
	fmt.Fprintf(&b, "- Key: %s\n", mdCode(strings.Join(c.Key, ", ")))
	fmt.Fprintf(&b, "- Unchanged: %d\n- Changed: %d\n- Added: %d\n- Removed: %d\n\n",
		c.Unchanged, len(c.Changed), len(c.Added), len(c.Removed))
	if len(c.AddedColumns) > 0 {
		fmt.Fprintf(&b, "Columns added: %s\n\n", mdCodeList(c.AddedColumns))
	}
	if len(c.RemovedColumns) > 0 {
		fmt.Fprintf(&b, "Columns removed: %s\n\n", mdCodeList(c.RemovedColumns))
	}
	if !c.HasChanges() {
		b.WriteString("No changes found.\n")
		return b.String()
	}
	if len(c.Changed) > 0 {
		b.WriteString("## Changed\n\n| Key | Old line | New line | Column | Old value | New value |\n")
		b.WriteString("| --- | ---: | ---: | --- | --- | --- |\n")
		for _, row := range c.Changed {
			key := mdCell(comparisonKeyString(c.Key, row.Key))
			for _, change := range row.Changes {
				fmt.Fprintf(&b, "| %s | %d | %d | %s | %s | %s |\n",
					key, row.OldLine, row.NewLine, mdCell(change.Column), mdCell(change.Old), mdCell(change.New))
			}
		}
		b.WriteString("\n")
	}
	if len(c.Added) > 0 {
		writeComparisonRowsMarkdown(&b, "Added", c, c.Added)
	}
	if len(c.Removed) > 0 {
		writeComparisonRowsMarkdown(&b, "Removed", c, c.Removed)
	}
	return b.String()
}

func writeComparisonRowsMarkdown(b *strings.Builder, title string, c *Comparison, rows []RowDiff) {
	var other []string
	for _, column := range c.Columns {
		if !isKeyColumn(c.Key, column) {
			other = append(other, column)
		}
	}
	fmt.Fprintf(b, "## %s\n\n| Line | Key |", title)
	for _, column := range other {
		fmt.Fprintf(b, " %s |", mdCell(column))
	}
	b.WriteString("\n| ---: | --- |")
	for range other {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, row := range rows {
		fmt.Fprintf(b, "| %d | %s |", row.Line, mdCell(comparisonKeyString(c.Key, row.Key)))
		for _, column := range other {
			fmt.Fprintf(b, " %s |", mdCell(row.Values[column]))
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

func comparisonKeyString(key []string, values map[string]string) string {
	parts := make([]string, len(key))
	for i, name := range key {
		parts[i] = name + "=" + values[name]
	}
	return strings.Join(parts, ", ")
}

func rowSummary(c *Comparison, values map[string]string) string {
	var parts []string
	for _, column := range c.Columns {
		if isKeyColumn(c.Key, column) {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%q", column, values[column]))
	}
	return strings.Join(parts, ", ")
}

func isKeyColumn(key []string, column string) bool {
	return contains(key, column)
}

func mdCell(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			b.WriteString(`\\`)
		case '|':
			b.WriteString(`\|`)
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				i++
			}
			b.WriteByte(' ')
		case '\n':
			b.WriteByte(' ')
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func mdCode(s string) string {
	s = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ").Replace(s)
	longest := 0
	run := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '`' {
			run++
			if run > longest {
				longest = run
			}
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	needsPad := s != "" && strings.Trim(s, " ") != "" &&
		(s[0] == '`' || s[len(s)-1] == '`' || s[0] == ' ' || s[len(s)-1] == ' ')
	if needsPad {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}

func mdCodeList(items []string) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = mdCode(item)
	}
	return strings.Join(parts, ", ")
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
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
		fmt.Fprintf(&b, "labcheck profile: %s\n%d %s\n\n", p.File, p.Rows, plural(p.Rows, "row"))
		if p.Suggestions != nil {
			b.WriteString("Observed characteristics:\n")
		}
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
		if suggestions := p.Suggestions; suggestions != nil {
			fmt.Fprintf(&b, "\nSuggested schema rules (%s):\n", suggestions.Status)
			fmt.Fprintf(&b, "Sample size: %d %s\n", suggestions.SampleSize, plural(suggestions.SampleSize, "row"))
			fmt.Fprintf(&b, "Caveat: %s\n", suggestions.Caveat)
			if len(suggestions.Rules) == 0 {
				b.WriteString("No rule suggestions.\n")
			}
			for _, rule := range suggestions.Rules {
				fmt.Fprintf(&b, "- %q: %s\n", rule.Column, rule.Rule)
				fmt.Fprintf(&b, "  Sample size: %d %s\n", rule.SampleSize, plural(rule.SampleSize, "row"))
				fmt.Fprintf(&b, "  Evidence: %s\n  Rationale: %s\n  Caveat: %s\n", rule.Evidence, rule.Rationale, rule.Caveat)
			}
			b.WriteString("\nRun with --format json to get the suggested schema. Review it and decide which rules to keep before using it with labcheck check.\n")
		} else {
			b.WriteString("\nRun with --format json to get a suggested schema you can save and edit.\n")
		}
		return b.String(), nil
	default:
		return "", fmt.Errorf("unknown format %q, use text or json", format)
	}
}
