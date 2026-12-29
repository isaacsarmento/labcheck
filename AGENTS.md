# AGENTS.md

## Project

`labcheck` is a Go CLI that audits research spreadsheets before they break an analysis. It reports duplicate IDs, missing required values, mixed date formats, out-of-range values, unknown categories and possible unit mix-ups, each with the exact line and column. It runs fully offline and never modifies the user's file.
Target users are researchers, lab staff and data analysts who receive messy CSV or Excel files, especially Brazilian exports with semicolon delimiters and decimal commas. That Brazilian file handling is a core feature, not an edge case. Do not break it.

## Commands

```sh
go test ./...
go vet ./...
gofmt -w cmd internal
go run ./cmd/labcheck profile examples/dados.csv
go run ./cmd/labcheck check examples/dados.csv --schema examples/schema.json
go build -o labcheck ./cmd/labcheck
```

The example data has planted errors, so `check` on it must exit with code 1. That is correct behavior, not a bug.

## Layout

- `cmd/labcheck/main.go`: commands, flags and exit codes. Keep it thin.
- `internal/labcheck/labcheck.go`: schema, CSV reading and checks.
- `internal/labcheck/profile.go`: type inference and column statistics.
- `internal/labcheck/report.go`: text, JSON, Markdown and HTML reports.
- `internal/labcheck/compare.go`: dataset version comparison.
- `internal/labcheck/xlsx.go`: XLSX input with excelize.
- `examples/`: messy sample data and its schema. Keep them in sync.

## Hard rules

- Never modify, rewrite or "fix" the user's data file. Report only.
- Validation stays deterministic and explainable line by line. No AI guessing, no silent coercion of values.
- No network access, telemetry or uploads in the tool. Lab data stays on the machine.
- Exit codes are a public contract: 0 conforms, 1 validation errors, 2 usage, file or schema error. Warnings fail only with `--strict`.
- Errors block trust in the data. Warnings flag things that can be real, such as outliers. When unsure, prefer a warning.
- Every issue carries severity, rule name, line, column and raw value. Rule names are stable snake_case. Never rename a shipped rule.
- Schema changes stay backward compatible. New fields are optional.
- Standard library only until a feature truly needs a dependency. Justify any new dependency in the commit message. The planned first exception is excelize for XLSX input.

## GitHub access with the gh CLI

- Use the `gh` CLI for every GitHub operation: repository, issues, pull requests, CI runs and releases. Do not use the web UI, scraping or raw API calls when `gh` covers the task.
- Start with `gh auth status`. If not authenticated, stop and ask the owner to log in. Never ask for a token in chat and never commit one.
- Identify the repository before acting: run `git remote -v`, then `gh repo view --json nameWithOwner,defaultBranchRef,url`. The name `labcheck` alone is ambiguous, so never assume the owner. If there is no remote, ask the owner before creating or cloning anything.
- Clone with `gh repo clone <owner>/labcheck`. Before starting work, read context with `gh issue list`, `gh issue view <n>`, `gh pr list` and `gh run list` so you do not duplicate work or miss a failing build.
- Open pull requests with `gh pr create`, inspect them with `gh pr view`, `gh pr diff` and `gh pr checks`, and follow CI with `gh run watch`. Fix failing checks instead of bypassing them.
- Publish releases with `gh release create` only after tests pass on the tagged commit.
- Never merge your own pull request, close an issue, or delete a branch, tag or release without the owner's explicit approval.

## Commit rules

- Branch from an updated `main`. Name branches `feat/<slug>`, `fix/<slug>`, `docs/<slug>`, `test/<slug>`, `refactor/<slug>` or `chore/<slug>`. No direct commits to `main` unless the owner explicitly asks.
- One commit, one logical change. Code, its tests and its docs go together. No unrelated reformatting, no "wip", "fix stuff" or "update" commits.
- Use Conventional Commits in English, imperative mood, subject up to 72 characters, no trailing period. Types: `feat`, `fix`, `docs`, `test`, `refactor`, `perf`, `build`, `ci`, `chore`. Scope is optional, for example `feat(check): flag duplicate sample IDs` or `fix(profile): parse decimal commas`.
- Add a body when the why is not obvious: the problem, the approach and any trade-off, wrapped at 72 characters. Mark breaking changes with a `BREAKING CHANGE:` footer. Reference issues with `Refs #123`, and use `Fixes #123` only when the commit truly closes the issue.
- Before committing, review `git status`, `git diff` and `git diff --staged`. Stage explicit paths, never blind `git add .`. Run `gofmt`, `go vet ./...` and `go test ./...` first.
- Never commit secrets, tokens, `.env` files, binaries, build output or real lab data. Sample data in the repository is synthetic only.
- Never add AI or bot co-author trailers to commits. Commit messages list human authors only.
- Never use `--no-verify`, never force-push `main`, and never amend or rebase a branch someone else may have pulled.
- Push the branch and open a pull request with a summary, the test evidence and sample output when behavior changes. Merge only with green CI and the owner's approval, prefer squash merge, and keep `main` history linear.
- Tag releases with semantic versioning, for example `v0.1.0`. A fix bumps patch, a new feature bumps minor, a breaking change bumps major.

## Adding a check

1. Add the rule in `internal/labcheck/labcheck.go`, reusing the existing issue reporting helper.
2. Add a test with a small inline CSV that triggers it, plus a clean case that must not trigger it.
3. Document the rule in the README checks list.
4. Run `gofmt`, `go vet ./...` and `go test ./...` before committing.

## Style and roadmap

Idiomatic Go: small functions, explicit error returns, no panics on user input. Comments explain why, not what. Keep the CLI surface small: `profile`, `check`, `compare` and `version`. New subcommands need a clear user story first.
The current release covers CSV and XLSX input, JSON and YAML schemas, text, JSON, Markdown and HTML reports, cross-field rules, unit mix-up detection, dataset version comparison and the official GitHub Action. Do not add features without being asked. A small tool that ships beats a broad tool that does not.
Before publishing, replace `your-username` in `go.mod`, `cmd/labcheck/main.go` and the README with the real GitHub username, and confirm the final project name, since other small projects already use the name labcheck.
