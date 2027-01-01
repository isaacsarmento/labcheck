package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/isaacsarmento/labcheck/internal/labcheck"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}

	switch args[0] {
	case "check":
		return runCheck(args[1:])
	case "compare":
		return runCompare(args[1:])
	case "profile":
		return runProfile(args[1:])
	case "version", "--version", "-version":
		fmt.Println("labcheck", version)
		return 0
	case "help", "--help", "-help", "-h":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `labcheck audits research spreadsheets before they break your analysis.

Usage:
  labcheck profile <file.csv|file.xlsx> [--sheet <name>] [--format text|json]
  labcheck check <file.csv|file.xlsx> --schema <schema.json|schema.yaml> [--sheet <name>] [--format text|json|markdown|html] [--strict] [--out report.md]
  labcheck compare <old> <new> --schema <schema.json|schema.yaml> [--key col1,col2] [--compare-mode raw|normalized] [--sheet <name>] [--format text|json|markdown] [--out diff.md]
  labcheck version

Compare modes:
  raw (default)  Compare original cell text; trim surrounding whitespace for key matching.
  normalized     Compare values and match keys using schema types.

Exit codes:
  0  no validation errors (no differences for compare)
  1  validation errors found (differences for compare, or warnings with --strict)
  2  usage, file or schema error
`)
}

func runCheck(args []string) int {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	schemaPath := fs.String("schema", "", "path to the JSON or YAML schema")
	format := fs.String("format", "text", "output format: text, json, markdown or html")
	strict := fs.Bool("strict", false, "treat warnings as failures")
	out := fs.String("out", "", "write the report to this file instead of stdout")
	sheet := fs.String("sheet", "", "worksheet name for XLSX files (default: first sheet)")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 || *schemaPath == "" {
		fmt.Fprintln(os.Stderr, "usage: labcheck check <file.csv|file.xlsx> --schema <schema.json> [--sheet <name>]")
		return 2
	}

	schema, err := labcheck.LoadSchema(*schemaPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema:", err)
		return 2
	}

	result, err := labcheck.CheckFileSheet(positional[0], schema, *sheet)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check:", err)
		return 2
	}

	report, err := labcheck.Render(result, *format)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	if *out != "" {
		if err := os.WriteFile(*out, []byte(report), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			return 2
		}
	} else {
		fmt.Print(report)
	}

	if result.Errors > 0 || (*strict && result.Warnings > 0) {
		return 1
	}
	return 0
}

func runCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	schemaPath := fs.String("schema", "", "path to the JSON or YAML schema")
	compareMode := fs.String("compare-mode", string(labcheck.CompareRaw), "raw compares original cell text and trims surrounding whitespace for key matching; normalized compares values and matches keys using schema types")
	format := fs.String("format", "text", "output format: text, json or markdown")
	key := fs.String("key", "", "comma-separated key columns (default: inferred from the schema)")
	out := fs.String("out", "", "write the report to this file instead of stdout")
	sheet := fs.String("sheet", "", "worksheet name for XLSX files (default: first sheet)")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	mode, err := labcheck.ParseCompareMode(*compareMode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "--compare-mode:", err)
		return 2
	}
	if len(positional) != 2 || *schemaPath == "" {
		fmt.Fprintln(os.Stderr, "usage: labcheck compare <old> <new> --schema <schema.json|schema.yaml> [--key col1,col2] [--compare-mode raw|normalized] [--sheet <name>]")
		return 2
	}

	schema, err := labcheck.LoadSchema(*schemaPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema:", err)
		return 2
	}

	var keyColumns []string
	if *key != "" {
		for _, part := range strings.Split(*key, ",") {
			if part = strings.TrimSpace(part); part != "" {
				keyColumns = append(keyColumns, part)
			}
		}
		if len(keyColumns) == 0 {
			fmt.Fprintln(os.Stderr, "--key must name at least one column")
			return 2
		}
	}

	comparison, err := labcheck.CompareFilesWithMode(positional[0], positional[1], schema, keyColumns, *sheet, mode)
	if err != nil {
		fmt.Fprintln(os.Stderr, "compare:", err)
		return 2
	}

	report, err := labcheck.RenderComparison(comparison, *format)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}

	if *out != "" {
		if err := os.WriteFile(*out, []byte(report), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			return 2
		}
	} else {
		fmt.Print(report)
	}

	if comparison.HasChanges() {
		return 1
	}
	return 0
}

func runProfile(args []string) int {
	fs := flag.NewFlagSet("profile", flag.ContinueOnError)
	format := fs.String("format", "text", "output format: text or json")
	sheet := fs.String("sheet", "", "worksheet name for XLSX files (default: first sheet)")
	positional, err := parseInterspersed(fs, args)
	if err != nil {
		return 2
	}
	if len(positional) != 1 {
		fmt.Fprintln(os.Stderr, "usage: labcheck profile <file.csv|file.xlsx> [--sheet <name>] [--format text|json]")
		return 2
	}

	profile, err := labcheck.ProfileFileSheet(positional[0], *sheet)
	if err != nil {
		fmt.Fprintln(os.Stderr, "profile:", err)
		return 2
	}

	report, err := labcheck.RenderProfile(profile, *format)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Print(report)
	return 0
}

// parseInterspersed lets flags come before or after the file name.
// The standard flag package stops at the first positional argument,
// so we parse in rounds and collect positionals as they appear.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	return positional, nil
}
