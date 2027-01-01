# labcheck

**English** · [Português (Brasil)](README.pt-BR.md)

Audit a research spreadsheet before it quietly breaks your analysis.

`labcheck` is a single-binary CLI written in Go. Point it at a CSV or
Excel (XLSX) file and it reports duplicate sample IDs, missing required
values, invalid dates, values outside the allowed range, unknown
categories and possible unit mix-ups, each one with the exact line and
column. It never modifies your file and it runs fully offline, which
matters when the data cannot leave the lab.

## Quick start

First look at a file you just received, with zero configuration:

```sh
labcheck profile data.csv
```

Then enforce the rules your study actually has:

```sh
labcheck check data.csv --schema schema.json
labcheck check data.csv --schema schema.yaml
labcheck check data.csv --schema schema.json --format markdown --out report.md
labcheck check data.csv --schema schema.json --format html --out report.html
labcheck check data.csv --schema schema.json --format json
```

Both `profile` and `check` also read `.xlsx` workbooks. The first worksheet
is used by default; pass `--sheet` to choose another one:

```sh
labcheck profile examples/data.xlsx --sheet clean
labcheck check examples/data.xlsx --schema examples/schema.json --sheet data
```

The sample workbook `examples/data.xlsx` has a `data` sheet with the same
planted errors as `examples/data.csv` and a `clean` sheet.

Example output:

```text
labcheck: data.csv
6 rows, 4 columns, 4 errors, 0 warnings, 33.3% of rows conform

ERROR   line 4, column sample_id [duplicate_value] value already appears on line 3 (value: "A-002")
ERROR   line 5, column temperature_c [missing_required] required value is empty
ERROR   line 6, column temperature_c [above_max] value 245 is above the maximum 60 (value: "245")
ERROR   line 7, column group [value_not_allowed] value is not in the allowed list: control, treatment (value: "placebo")
```

Exit codes are made for scripts and CI: `0` when the file conforms, `1`
when validation errors are found, `2` for usage, file or schema errors.
Warnings only fail the run with `--strict`.

## Schema

The schema is a small JSON or YAML file that lives next to your data, so
the rules are versioned with the study instead of living in someone's head.
Both formats accept the same fields: `.yaml` and `.yml` files are parsed as
YAML, and every other extension is parsed as JSON. The examples
`examples/schema.json` and `examples/schema.yaml` are equivalent. A date
column accepts any layout listed in `formats`; a value that matches none is
reported as `invalid_date`. Numeric `min` and `max` bounds must be finite
values. Unknown fields are rejected at every level in both JSON and YAML,
so a typo like `requird` stops with exit code 2 instead of silently
disabling a rule.

```yaml
delimiter: ";"
decimal: ","
columns:
  - name: sample_id
    type: string
    required: true
    unique: true
    pattern: "^A-[0-9]+$"
  - name: collection_date
    type: date
    required: true
    formats: ["2006-01-02", "02/01/2006"]
  - name: temperature_c
    type: number
    required: true
    min: -10
    max: 60
  - name: group
    type: string
    required: true
    allowed: [control, treatment]
unique_keys:
  - [sample_id, collection_date]
```

### Date layouts in `formats`

For text dates (including CSV and text cells in XLSX), write the reference
moment **January 2, 2006 at 15:04:05** in the same order and with the same
separators as your data. Go uses those reference digits as placeholders. For
example, layout `02/01/2006` means day/month/year. In `formats`, write the Go
layout, not `DD/MM/YYYY`: Go treats those letters as literal text, so they
won't match a date such as `17/02/2026`.

| Expected pattern | Go layout in `formats` | Example value |
| --- | --- | --- |
| YYYY-MM-DD | `2006-01-02` | `2026-02-17` |
| DD/MM/YYYY | `02/01/2006` | `17/02/2026` |
| MM/DD/YYYY | `01/02/2006` | `02/17/2026` |
| YYYY-MM-DD HH:mm:ss | `2006-01-02 15:04:05` | `2026-02-17 14:30:05` |
| DD/MM/YYYY HH:mm:ss | `02/01/2006 15:04:05` | `17/02/2026 14:30:05` |
| D/M/YYYY (padding optional) | `2/1/2006` | `7/2/2026` |
| RFC 3339 (with time zone) | `2006-01-02T15:04:05Z07:00` | `2026-02-17T14:30:05-03:00` |

Use `01` (month) and `02` (day) for two-digit fields. Use `1` and `2` to
also allow single digits. For a Brazilian lab export that always pads day and
month, the date column could be:

```yaml
columns:
  - name: collection_date
    type: date
    formats: ["02/01/2006"]
```

`17/02/2026` is valid with this schema. `7/2/2026` (missing padding),
`02/17/2026` (wrong order), and `31/02/2026` (no such date) are reported as
`invalid_date`.

If `formats` is omitted or empty (`[]`), `labcheck` tries these defaults in
order: `2006-01-02`, `02/01/2006`, `02/01/2006 15:04:05`,
`2006-01-02 15:04:05`, then RFC 3339 (`2006-01-02T15:04:05Z07:00`). A nonempty
list replaces these defaults. The first successful layout determines the date
used for cross-field rules. If you list both `02/01/2006` and `01/02/2006`,
`01/02/2026` means 1 February with the day-first layout first, or 2 January
with the month-first layout first. If you know the export's order, list only
that layout for slash-separated dates.

**Compatibility decision:** keep Go layouts as the only syntax for `formats`.
Human-friendly tokens like `YYYY-MM-DD` may be easier to read, but automatic
translation would reinterpret existing literal Go layouts. If a second syntax
is added later, it should be explicit and opt-in, leaving existing schemas
unchanged.

### Cross-field rules

Rules that compare two columns go in `cross_field_rules`. Both columns
must be dates or both numeric, and `operator` is one of `>=`, `>`, `<=`,
`<`, `==` or `!=`. Missing or invalid cells are skipped; invalid values
and missing required values are reported by the column checks. Violations
are errors with rule `cross_field_violation`.

```yaml
cross_field_rules:
  - name: end_date_after_start
    left: end_date
    operator: ">="
    right: start_date
  - name: final_weight_not_lower
    left: final_weight_g
    operator: ">="
    right: initial_weight_g
```

`examples/study.csv`, `examples/study.xlsx` (sheet `samples`) and
`examples/study.yaml` show both cross-field checks and the unit mix-up
warning:

```sh
labcheck check examples/study.csv --schema examples/study.yaml
labcheck check examples/study.xlsx --schema examples/study.yaml --sheet samples
```

CSV files must be UTF-8. A file in another encoding is not converted:
`labcheck` stops with exit code 2, points to the first invalid line and
suggests saving it as "CSV UTF-8". UTF-8 files with BOM are accepted.

If you omit `delimiter`, labcheck tries comma, semicolon and tab in that
order. It ignores separators inside quotes and considers only delimiters
that split the header. It prefers the one that gives the most rows with
the same column count as the header in the first ten data records. Ties
favour the wider header, then the order above. A single column defaults
to comma. Set `delimiter` explicitly to skip detection.

Brazilian Excel exports are first class: semicolon delimiters and decimal
commas are detected and parsed correctly. When `decimal` is `,` (or
detected automatically from comma-decimal values), dots are accepted as
thousands separators only in valid groups such as `1.234,56`; malformed
values like `12.5` or `1.23,4` are reported as `invalid_number` instead of
being silently reinterpreted. An explicit `decimal` of `.` rejects commas.

CSV records may span multiple physical lines when a quoted field contains
newlines. A record belongs to the physical line where it starts: every issue
in that record and references such as "already appears on line N" point to
that opening line, including after a multiline quoted header. In XLSX files,
lines are sheet row numbers and the header is row 1.

### XLSX cells

In XLSX files, `delimiter` is ignored. Values come from the stored cell
data, never from Excel's displayed strings, so validation does not depend
on the locale or display format of the machine that opens the file.

- Numeric cells keep the stored number and are formatted with the schema's
  `decimal` setting. A number with the General format stays a number: a
  date serial stored without a date format is not guessed to be a date.
- Date cells are identified from the cell type (`t="d"`), the stored serial
  and the number format (built-in date/time IDs or a custom format code).
  Serial dates use the workbook's 1900 or 1904 date system. A date-only
  value becomes `YYYY-MM-DD`; a value with a time fraction becomes
  `YYYY-MM-DD HH:MM:SS` (fractional seconds are kept when present); a
  time-only cell becomes `HH:MM:SS`. Values are interpreted in UTC.
- Typed date cells are valid `date` values regardless of the column's
  `formats`; `formats` validates only textual values such as CSV cells and
  XLSX text cells. A cell's display format (`12-01-26`, `12/01/2026`) is
  never parsed, so day and month cannot be swapped. Invalid serials
  (negative values, serial 60 from 1900's nonexistent 29 February, or
  values past 9999-12-31) are reported as `invalid_date` with the stored
  value. Allowed lists, patterns, unique checks and `compare` reports use
  the canonical string.
- Text cells keep their stored text, and boolean cells become `true` or
  `false`. Formula cells use the cached result: numeric cached results
  follow the number and date rules, string cached results stay text, and a
  formula without a cached result is empty. Error cells keep the stored
  error code (such as `#DIV/0!`) and fail number and date checks.

### From a profile to a schema

`profile` describes the file it reads: it reports observations such as
inferred types, missing values and distinct-value counts. It can suggest
candidate rules from those observations, but only a schema you review and
pass to `check` defines the rules for your study.

- `required` is suggested when the file has at least one data row and the
  column has no missing values. Its evidence counts all data rows.
- `unique` is suggested when the column has at least one nonmissing value
  and all its nonmissing values are distinct. Its evidence counts only rows
  with a nonmissing value in that column.
- A file with only a header yields neither `required` nor `unique`
  suggestions.

The text report shows the evidence, rationale and caveat for each candidate.
Treat suggestions from very small samples with caution: one observation
cannot show repetition, and two give only one pair to compare. Even larger
samples do not guarantee that a column must always be filled in or that
future values will be distinct.

The JSON profile report can include optional `schema_suggestions` metadata
with `status: unconfirmed`, `sample_size` (the number of data rows), `caveat`
and `rules`. Each entry in `rules` has `column`, `rule`, `sample_size` (the
number of rows counted for that rule), `evidence`, `rationale` and `caveat`.

To start from the existing `suggested_schema` draft, save the profile report:

```sh
labcheck profile data.csv --format json > profile.json
```

Extract only the object under `suggested_schema` into `schema.json`, then
review and edit it to keep only the rules your study needs. The JSON report
around that object is not a schema; do not pass `profile.json` to `--schema`.
Load the reviewed schema with:

```sh
labcheck check data.csv --schema schema.json
```

## Compare two versions

`compare` matches rows from two collections by a key and reports what was
added, removed or changed between them. The key is inferred from the
schema: the single column marked `unique`, otherwise the first entry in
`unique_keys`. Pass `--key` to choose one or more columns explicitly.

```sh
labcheck compare data_v1.csv data_v2.csv --schema schema.json
labcheck compare data_v1.csv data_v2.csv --schema schema.json --format markdown --out diff.md
labcheck compare data_v1.xlsx data_v2.xlsx --schema schema.yaml --sheet data --key sample_id
```

```text
labcheck compare: data_v1.csv -> data_v2.csv
key: sample_id
old: 4 rows, new: 4 rows, 2 unchanged, 1 changed, 1 added, 1 removed

CHANGED line 3 -> line 3 (sample_id=A-002)
  temperature_c: "25,1" -> "25,9"
ADDED   line 5 (sample_id=A-005)
  collection_date="2026-12-04", temperature_c="25,0", group="control"
REMOVED line 4 (sample_id=A-003)
  collection_date="2026-12-02", temperature_c="24,8", group="treatment"
```

Choose how values are compared with `--compare-mode raw|normalized`:

- **`raw` (default):** compares the exact strings returned by the reader,
  trimming surrounding whitespace only when matching keys. For XLSX, this
  still uses the reader's normalized strings, not Excel's display formatting.
- **`normalized`:** compares values and matches keys by their declared types.
  Numbers and integers use exact numeric equality under the schema's decimal
  rules, without rounding large or high-precision values. Typed XLSX numbers
  use their stored numeric text, with a dot decimal separator. Text dates use the
  first matching schema format; typed XLSX dates use cell metadata. Booleans
  use the same schema parser as `check`. Text and undeclared columns keep exact
  string equality, including for keys. In any non-key column, values the
  schema treats as missing (including `missing_values`) compare equal to one
  another. Invalid typed values fall back to their exact reader strings;
  an invalid typed key matches only identical fallback text.

For example, with `delimiter: ";"`, `decimal: ","`, an `integer` key column
`sample_id` and a `number` column `weight_g`, the rows `001;1.234,50` and
`1;1234,5` match in normalized mode. In raw mode they appear as a removed
row and an added row because the keys differ.

```sh
labcheck compare data_v1.csv data_v2.csv --schema schema.yaml --key sample_id --compare-mode normalized
```

Reports show the original input strings, not the normalized comparison keys
or values. For typed XLSX numbers in declared numeric columns, `normalized`
reports show the stored numeric text rather than a rounded display string.
`compare` never corrects or rewrites either file.
JSON reports have an optional `mode` field; the CLI includes it for both
`raw` and `normalized`.

Exit codes follow the `diff` convention: `0` when both files match, `1`
when differences are found, `2` for usage, file, key or schema errors.
Missing keys and duplicate keys (including keys that become duplicates after
normalization) stop the comparison instead of guessing which row is which.

## Checks

- CSV and XLSX input, with `--sheet` to select a worksheet
- JSON and YAML schemas
- Cross-field date and numeric comparisons declared in the schema (`cross_field_violation`)
- Missing, duplicated and unexpected columns
- Ragged rows and fully duplicated rows
- Empty required values, including `NA`, `N/A` and `null`
- Type checks for numbers, integers, dates and booleans
- Non-finite values (`NaN`, `Inf`, `Infinity`, in any case) are rejected as
  `invalid_number` and kept out of statistics, outliers and unit mix-up detection
- Minimum and maximum bounds
- Allowed value lists and regular expression patterns
- Unique columns and composite unique keys
- Possible outliers by the IQR rule, reported as warnings because an
  outlier can be real, but in lab data it is often a unit mix-up
- Possible unit mix-ups by magnitude clustering (`possible_unit_mixup`),
  reported as warnings and never as errors
- Conformance percentage, so a study can track data quality over time
- HTML report ready to attach to a research write-up
- Version comparison between two collections (`compare`)

The `possible_unit_mixup` rule groups numeric values by magnitude and
warns when a minority group sits at least 100x away from the dominant
cluster, for example milligrams mixed into a gram column. It is always a
warning; use `--strict` if warnings should fail a CI run.

## Testing and fuzzing

`labcheck` requires Go 1.26.0 or newer (the `go` directive in `go.mod`). CI
runs `go vet ./...` and `go test ./...` on Linux, Windows and macOS with both
the minimum supported Go version and the current stable release; `gofmt` is
checked once on Linux.

CI also runs `go test -race ./...` on Linux for every push and pull request,
in a job separate from the OS matrix. The race detector needs cgo, so running
it locally requires a C compiler: `gcc` or `clang` on Linux and macOS, and on
Windows `CGO_ENABLED=1` with a cgo-compatible compiler such as MinGW-w64 gcc
on `PATH`. For example:

```sh
CGO_ENABLED=1 go test -race ./...
```

In PowerShell, set `$env:CGO_ENABLED = "1"` before running the command.

`go test ./...` runs the unit tests and the seed corpus of every fuzz target,
including Brazilian CSV inputs with semicolon delimiters, decimal commas,
thousands separators, accented UTF-8, BOM, quoted fields, invalid UTF-8 and
malformed JSON/YAML schemas.

The fuzz targets live in `internal/labcheck/fuzz_test.go`. To run one for a
bounded time:

```sh
go test -fuzz=FuzzParseNumber -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzParseDateValue -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzLoadSchema -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzCheckFile -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzProfileFile -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzCompareFiles -fuzztime=30s ./internal/labcheck
```

Failing inputs are written under `internal/labcheck/testdata/fuzz` and are
replayed by `go test ./...`; commit them as seeds together with a regression
test. CI only runs the seed corpus, never an open-ended fuzz session.

### Coverage policy

Test behavior that users rely on: Brazilian CSV parsing and XLSX dates,
schema loading and validation, rule diagnostics with exact cell locations,
profile and comparison results, report formats, and CLI exit codes and output
failures. Use small, deterministic fixtures and test failures as well as success.

CI logs per-package statement coverage with `go test -cover ./...`. Use the
numbers to spot missing tests, not as a percentage gate. Small changes in
coverage do not fail CI; behavior regressions do.

## Benchmarks

Run the full suite locally to measure `check`, `profile`, and `compare`:

```sh
go test -bench=. -benchmem ./internal/labcheck
```

The benchmarks generate fixed-seed synthetic CSV and XLSX inputs in temporary
folders outside the timed section. The full suite includes CSV cases up to one
million rows and reports `ns/op`, `B/op`, and `allocs/op`; it is not a CI gate.
For before/after comparisons, keep the same Go version, machine, and benchmark
flags. To run just one case, use a filter such as `-bench='^BenchmarkCheckCSV$/^100k$/^clean_narrow$'`.

To capture and inspect allocation data for a comparison benchmark:

```sh
go test -run='^$' -bench='^BenchmarkCompareCSV$/^100k$/^few_changes$' -memprofile=compare.mem -o compare.test ./internal/labcheck
go tool pprof -top -alloc_space compare.test compare.mem
```

The memory profile covers the whole test process, including fixture setup;
unlike `B/op`, `alloc_space` isn't limited to the timed section. Remove the
local `compare.mem` and `compare.test` artifacts when finished.

### Memory use on large inputs

CSV is read from disk in bounded chunks to validate UTF-8, then parsed a row
at a time. The initial pass preserves encoding-error priority and the physical
line of invalid bytes. Delimiter detection still samples up to ten data records
per candidate. Memory can grow with the largest record and with the following
command-specific state:

- `check` retains keys for duplicate detection, numeric points (including their
  original text and line) for exact outlier and unit checks, and reported issues.
- `profile` computes numeric statistics as it reads. It keeps exact frequency
  maps for distinct values per column to report uniqueness and the top values.
- `compare` retains one full table and streams the other when at least one input
  is CSV. The key indexes, seen keys, and reported differences still grow with
  the data. Report sections retain their original row order.
- XLSX sheets are still materialized by excelize. Comparing two XLSX files keeps
  both sheets in memory; CSV's streaming path does not change that limitation.

Use the same benchmark cases and flags before and after changes. `B/op` and
`pprof -alloc_space` measure allocation volume, not peak resident memory.

## Install

Download a binary from the releases page, or build from source with Go
1.26.0 or newer:

```sh
go install github.com/isaacsarmento/labcheck/cmd/labcheck@latest
```

## License

MIT
