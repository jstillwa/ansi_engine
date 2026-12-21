# Contributing to `ansi_engine`

Contributions are welcome. Keep changes focused, well-tested, and free of external dependencies.

## Prerequisites

- Go **1.22** or newer (`go.mod` targets `go 1.22`)
- Standard Git workflow

Build the CLI locally:

```bash
go build ./cmd/ansi-engine
```

## Zero-Dependency Policy

`ansi_engine` uses only the Go standard library:

- Do not add `require` directives to `go.mod` or introduce a `go.sum`.
- Do not require CGO or external binaries (such as ImageMagick or FFmpeg) at runtime or in tests.
- If you add or update embedded font or data files, use permissive-licensed sources only and record the upstream commit, license text, and SHA-256 checksum in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).

## Formatting and Quality Checks

Run these commands before opening a pull request:

```bash
gofmt -w .
test -z "$(gofmt -l .)"
go vet ./...
go test -race -count=1 ./...
```

Do not use Go language or standard library features introduced after Go 1.22 while `go.mod` declares `go 1.22`.

## Commit Messages

Use [Conventional Commits](https://www.conventionalcommits.org/):

- `feat:` new user-facing capability or CLI flag
- `fix:` bug fix
- `docs:` documentation updates
- `test:` new or updated tests
- `refactor:` internal code changes without behavior changes
- `ci:` GitHub Actions or build workflow updates
- `chore:` maintenance tasks

Examples:

```text
feat(render): add configurable scanline darkness
fix(slack): suppress blink warning for animated GIF payloads
docs: add Mattermost KaTeX configuration notes
```

## Pull Request Checklist

- [ ] Changes stay scoped to a single issue or feature.
- [ ] `go.mod` remains dependency-free (Go standard library only).
- [ ] `gofmt -l .` returns no output.
- [ ] `go vet ./...` passes with zero warnings.
- [ ] `go test -race -count=1 ./...` passes, including tests for new or fixed behavior.
- [ ] Documentation and [CHANGELOG.md](CHANGELOG.md) (`Unreleased`) reflect any user-facing changes.
- [ ] No live tokens, webhook URLs, or private workspace IDs appear in code, tests, or fixtures.

## Community Standards

All participants must follow the [Code of Conduct](CODE_OF_CONDUCT.md). Report security issues privately as described in [SECURITY.md](SECURITY.md).
