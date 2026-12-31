# WPry

## Layout
- Root package `github.com/typisttech/wpry` is the library: header parsing, encoding normalization, and `fs.FS` helpers.
- `cmd/wpry` is the CLI. It races plugin and theme parsing for files, directories, and zip archives, then returns the first successful result. If both parses could succeed, the winner is intentionally nondeterministic.
- Linux and macOS share `internal/dirfs`. For platform-specific filename tests, see [supported platforms](docs/wordpress-compatibility.md#supported-platforms).

## Verification
- Run `go test ./...` for all Go packages, including the WPry fixtures.
- For WordPress comparisons, [run the conformance suite](conformance/README.md#run-the-comparison). For libzip differences, [use native PHP](conformance/README.md#run-with-native-php). To trace inputs or locate results, see [commands and files](conformance/reference.md#scripts).
- Library-only loop: `go test .`
- CLI/testscript loop: `go test ./cmd/wpry`
- Refresh `testscript` golden files only when output intentionally changed: `WPRY_UPDATE_SCRIPTS=1 go test ./cmd/wpry`
- For non-trivial changes, also run `golangci-lint run`

## Gotchas
- For header discovery, error handling, API changes or WordPress comparisons, read the [compatibility target](docs/wordpress-compatibility.md).
- When changing ZIP entry handling, package root selection, or reported ZIP paths, read [ADR 0002](docs/adr/0002-match-wordpress-zip-header-selection.md). For ZIP filesystem changes, see [why WPry keeps Afero](docs/adr/0001-keep-afero-for-zip-scanning.md).
- CLI script tests live in `cmd/wpry/testdata/script/*.txt` and the zip scenarios shell out to `zip`.
- Preserve fixture line endings in `testdata/`; `.editorconfig` forces CR and CRLF for specific parser fixtures.
- `.golangci.yml` uses strict `depguard`: non-test code is limited to stdlib, `golang.org/x`, `github.com/spf13/afero`, and this module. Tests must not add `testify`; use stdlib or `github.com/google/go-cmp/cmp`.
