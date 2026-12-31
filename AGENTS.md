# WPry

The root Go package parses headers, converts text to UTF-8, and scans
`fs.FS` inputs. The CLI and conformance tests open ZIPs with `internal/zipfs`.
The CLI runs plugin and theme parsing concurrently. Preserve either outcome
when both succeed.

## Before changing behavior

- For discovery, errors, public APIs, or WordPress comparisons, read the
  [compatibility target](docs/wordpress-compatibility.md).
- For ZIP entries, package roots, or reported paths, read
  [ADR 0002](docs/adr/0002-match-wordpress-zip-header-selection.md).
  For ZIP filesystem changes, also read
  [ADR 0001](docs/adr/0001-keep-afero-for-zip-scanning.md).
- For comparison cases, checked-in ZIPs, or version updates, follow the
  [conformance guide](conformance/README.md).

## Preserve fixtures and dependency boundaries

Keep the CR and CRLF endings that `.editorconfig` specifies in `testdata/`.
CLI scripts in `cmd/wpry/testdata/script/*.txt` use the system `zip` command.

Production imports must pass `depguard` in [`.golangci.yml`](.golangci.yml).
Use the standard library, `golang.org/x`, `github.com/spf13/afero`, or this
module. Use the standard library or `github.com/google/go-cmp/cmp` for
test assertions. Keep `testify` out of tests.

## Verify changes

Run `go test .` for the library or `go test ./cmd/wpry` for the CLI while
iterating. Only refresh golden files for deliberate CLI output changes.
Run `WPRY_UPDATE_SCRIPTS=1 go test ./cmd/wpry` and inspect the script diff.

Run `go test ./...` before finishing and `golangci-lint run` for nontrivial
changes. Default Go tests omit the [offline comparison](conformance/README.md#run-the-comparison).
