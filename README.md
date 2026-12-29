# labcheck

Audit a research spreadsheet before it quietly breaks your analysis.

`labcheck` is a single-binary CLI written in Go. Point it at a CSV or
Excel (XLSX) file and it reports duplicate sample IDs, missing required
values, mixed date formats, values outside the allowed range, unknown
categories and possible unit mix-ups, each one with the exact line and
column. It never modifies your file and it runs fully offline, which
matters when the data cannot leave the lab.

## Quick start

First look at a file you just received, with zero configuration:

```sh
labcheck profile dados.csv
```

Then enforce the rules your study actually has:

```sh
labcheck check dados.csv --schema schema.json
labcheck check dados.csv --schema schema.yaml
labcheck check dados.csv --schema schema.json --format markdown --out report.md
labcheck check dados.csv --schema schema.json --format html --out report.html
labcheck check dados.csv --schema schema.json --format json
```

Both `profile` and `check` also read `.xlsx` workbooks. The first worksheet
is used by default; pass `--sheet` to choose another one:

```sh
labcheck profile examples/dados.xlsx --sheet limpo
labcheck check examples/dados.xlsx --schema examples/schema.json --sheet dados
```

The sample workbook `examples/dados.xlsx` has a `dados` sheet with the same
planted errors as `examples/dados.csv` and a clean `limpo` sheet.

Example output:

```text
labcheck: dados.csv
6 rows, 4 columns, 4 errors, 0 warnings, 33.3% of rows conform

ERROR   line 4, column amostra_id [duplicate_value] value already appears on line 3 (value: "A-002")
ERROR   line 5, column temperatura_c [missing_required] required value is empty
ERROR   line 6, column temperatura_c [above_max] value 245 is above the maximum 60 (value: "245")
ERROR   line 7, column grupo [value_not_allowed] value is not in the allowed list: controle, tratamento (value: "placebo")
```

Exit codes are made for scripts and CI: `0` when the file conforms, `1`
when validation errors are found, `2` for usage, file or schema errors.
Warnings only fail the run with `--strict`.

## Schema

The schema is a small JSON or YAML file that lives next to your data, so
the rules are versioned with the study instead of living in someone's head.
Both formats accept the same fields: `.yaml` and `.yml` files are parsed as
YAML, and every other extension is parsed as JSON. The examples
`examples/schema.json` and `examples/schema.yaml` are equivalent.

```yaml
delimiter: ";"
decimal: ","
columns:
  - name: amostra_id
    type: string
    required: true
    unique: true
    pattern: "^A-[0-9]+$"
  - name: coleta
    type: date
    required: true
    formats: ["2006-01-02", "02/01/2006"]
  - name: temperatura_c
    type: number
    required: true
    min: -10
    max: 60
  - name: grupo
    type: string
    required: true
    allowed: [controle, tratamento]
unique_keys:
  - [amostra_id, coleta]
```

### Cross-field rules

Rules that compare two columns go in `cross_field_rules`. Both columns
must be dates or both numeric, and `operator` is one of `>=`, `>`, `<=`,
`<`, `==` or `!=`. Missing or invalid cells are skipped because the
column checks already report them. Violations are errors with rule
`cross_field_violation`.

```yaml
cross_field_rules:
  - name: data_fim_apos_inicio
    left: data_fim
    operator: ">="
    right: data_inicio
  - name: peso_final_nao_diminui
    left: peso_final_g
    operator: ">="
    right: peso_inicial_g
```

`examples/estudo.csv`, `examples/estudo.xlsx` (sheet `coletas`) and
`examples/estudo.yaml` show both cross-field checks and the unit mix-up
warning:

```sh
labcheck check examples/estudo.csv --schema examples/estudo.yaml
labcheck check examples/estudo.xlsx --schema examples/estudo.yaml --sheet coletas
```

Brazilian Excel exports are first class: semicolon delimiters and decimal
commas are detected and parsed correctly. In XLSX files, `delimiter` is
ignored; numeric cells are read by their stored value and formatted with
the schema's `decimal` setting, while dates and text cells use their
displayed values. Run `labcheck profile --format json` to get a suggested
schema from an existing file, then edit it down to the rules you mean.

## Compare two versions

`compare` matches rows from two collections by a key and reports what was
added, removed or changed between them. The key is inferred from the
schema: the single column marked `unique`, otherwise the first entry in
`unique_keys`. Pass `--key` to choose one or more columns explicitly.

```sh
labcheck compare dados_v1.csv dados_v2.csv --schema schema.json
labcheck compare dados_v1.csv dados_v2.csv --schema schema.json --format markdown --out diff.md
labcheck compare v1.xlsx v2.xlsx --schema schema.yaml --sheet dados --key amostra_id
```

```text
labcheck compare: v1.csv -> v2.csv
key: amostra_id
old: 4 rows, new: 4 rows, 1 unchanged, 2 changed, 1 added, 1 removed

CHANGED line 3 -> line 3 (amostra_id=A-002)
  temperatura_c: "25,1" -> "25,9"
ADDED   line 5 (amostra_id=A-005)
  coleta="2026-12-04", temperatura_c="25,0", grupo="controle"
REMOVED line 4 (amostra_id=A-003)
  coleta="2026-12-02", temperatura_c="24,8", grupo="tratamento"
```

Exit codes follow the `diff` convention: `0` when both files match, `1`
when differences are found, `2` for usage, file, key or schema errors.
Duplicate or missing keys stop the comparison instead of guessing which
row is which.

## Checks

- CSV and XLSX input, with `--sheet` to select a worksheet
- JSON and YAML schemas
- Cross-field date and numeric comparisons declared in the schema (`cross_field_violation`)
- Missing, duplicated and unexpected columns
- Ragged rows and fully duplicated rows
- Empty required values, including `NA`, `N/A` and `null`
- Type checks for numbers, integers, dates and booleans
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

## GitHub Action

Repository datasets can validate themselves on every push with the
official action:

```yaml
name: validate data

on: [push, pull_request]

jobs:
  labcheck:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: isaacsarmento/labcheck@v0.3.0
        with:
          file: data/estudo.csv
          schema: data/schema.yaml
```

| Input | Default | Description |
| --- | --- | --- |
| `file` | required | CSV or XLSX file to audit |
| `schema` | required | JSON or YAML schema |
| `sheet` | first sheet | Worksheet name for XLSX files |
| `format` | `text` | Report format: `text`, `json`, `markdown` or `html` |
| `strict` | `false` | Treat warnings as failures |
| `out` | log | Write the report to this path instead of the log |

The step fails on validation errors, and the Markdown report is also
written to the job summary so it shows up on the workflow run page.

## Install

Download a binary from the releases page, or build from source:

```sh
go install github.com/isaacsarmento/labcheck/cmd/labcheck@latest
```

## License

MIT
