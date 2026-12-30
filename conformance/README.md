# WordPress conformance

This suite compares the WPry CLI with the [reference environment](../docs/wordpress-compatibility.md).
It has its own Go module so that `go test ./...` at the repository root
runs without PHP or Docker.

## Run locally

With Go and Docker running Linux containers, run `./conformance/test.sh`
from the repository root. Preparation needs registry and Go module access
on a cold cache. It builds the image from the digest in [versions.env](versions.env),
checks the WordPress, PHP and libzip versions, and builds the WPry binary.
Each run holds its own Docker tag until the tests finish. This keeps
the prepared image available when another checkout builds a new image.

The comparison phase runs with the Go module proxy disabled. Testcontainers
starts one local container with networking disabled. Each case runs
`wp eval-file --skip-wordpress --use-include` in a fresh process.
The [oracle](oracle.php) loads the core files it needs without connecting
to a database. The [Dockerfile](Dockerfile) pins the WP-CLI binary.

For repeated offline comparisons, prepare a retained image and cache the
Go modules from the repository root. Repeat this step when the Dockerfile,
pins, or module dependencies change.

```sh
./conformance/prepare.sh
go mod download
(cd conformance && go mod download)
```

Then run these commands from the root to test a new WPry build against
the retained image.

```sh
go build -o ./wpry ./cmd/wpry
cd conformance
GOPROXY=off WPRY_BIN="$PWD/../wpry" go test -count=1 -v ./...
```

## What a case checks

Each case gives the CLI and WordPress the same generated input. A case
contains only one package type because the CLI may return either result
when a plugin and a theme both match.
The CLI runs with `-parallel=1` to make plugin discovery order repeatable.
These cases do not test worker scheduling.

- For ZIPs, WordPress calls `unzip_file()` in an empty writable directory.
  The suite checks which extractor ran, including cases where ZipArchive
  rejects duplicate entries and WordPress retries with PclZip.
  `WP_Upgrader::install_package()` selects the **package root**. The harness
  captures it at `upgrader_source_selection` and stops before installation.
- Directories go straight to discovery. Standalone files go straight to
  header parsing, even when their names would exclude them from discovery.
- Distinct header values identify the selected file. Reversing two entries
  with the same name can change the selected contents without changing
  the path. The suite checks the CLI path separately because ZIP paths
  are relative to the [package root](../GLOSSARY.md#language).

The comparison uses raw values from WordPress `get_file_data()` for shared
headers. For example, it compares the `Network` string before WordPress
converts it to a boolean. Core does not read WPry's license headers or
the theme's `Tested up to` field, so the fixtures omit them.

A known difference must specify the exact expected WPry result and link
to its issue. If WPry starts matching WordPress, remove the exception
and keep the case as a regression test. Investigate any other change
against the [compatibility target](../docs/wordpress-compatibility.md)
before updating expectations.

## Upgrade the reference environment

The [weekly workflow](../.github/workflows/conformance-upgrade.yml) runs
the [Go updater](cmd/update) on main. It uses Docker Buildx and checks
the WordPress release API, the WordPress PHP support
table and PHP's stable releases, then inspects the official WordPress
image and records its digest and libzip version. If the image lags a
release, rerun the workflow once the matching image is available.

When the pins change, the workflow runs the suite before opening a pull
request with the repository's Tastendruck GitHub App. The app needs write
access to contents and pull requests. The workflow skips an open proposal
with identical pins. If the pins change again, it opens a new pull request
and leaves the earlier one for maintainers to review or close.

Review the pin changes and the
[conformance job](../.github/workflows/conformance.yml) on the pull
request before merging. To check a candidate locally, run these commands
from the repository root.

```sh
go -C conformance run ./cmd/update
./conformance/test.sh
```
