# Conformance suite reference

The suite compares WPry with WordPress running in
[Playground](https://developer.wordpress.org/playground/developers/local-development/) or native PHP.
The [compatibility target](../docs/wordpress-compatibility.md) covers more
behavior than these cases exercise. See the [guide](README.md) to run
the suite or add an input.

## Scripts

| File | Responsibility |
| --- | --- |
| [`prepare.mjs`](prepare.mjs) | Installs a fresh WordPress site and saves the site path in `_artifacts/prepared.json`. |
| [`run.mjs`](run.mjs) | Reads case IDs, kinds, and filenames from Go on standard input. Runs one PHP request per case and checks runtime versions. |
| [`playground.mjs`](playground.mjs) | Defines the WordPress and PHP versions and artifact paths. Both scripts use its `playground()` function to mount the site at `/wordpress` and run the Blueprint. |
| [`fixtures_test.go`](fixtures_test.go) | Generates files, directories, and ZIPs. Copies registered archives from `testdata/` byte for byte. |
| [`native.php`](native.php) | Checks native runtime versions and runs the WordPress comparison on a Linux site. |
| [`oracle.php`](oracle.php) | Reads the input with WordPress and saves the result, runtime versions, and `pcl_zip` flag in the case's `result.json`. |
| [`compare_test.go`](compare_test.go) | Runs the fixtures against WPry with ordinary Go tests. |
| [`conformance_test.go`](conformance_test.go) | Runs Playground once or native PHP per case and compares WordPress and WPry with the same fixtures. |

## What the comparison checks

For a standalone file, WordPress reads the requested fields with
`get_file_data()`. For a directory, the plugin or theme upgrader runs
`check_package()` on that directory.

For a ZIP, `unzip_file()` extracts into an empty directory.
`WP_Upgrader::install_package()` selects the package root. The suite stops
the installation before WordPress copies any files and checks the selected
directory. Each case starts a fresh PHP request, so a loaded PclZip class
sets `pcl_zip` to `true` for that case alone.

Go checks WordPress against the fixture for the installed libzip version.
WPry must match the libzip 1.11.3 result.
The test calls `ParsePlugin` or `ParseTheme` for
a file and `ParsePluginFS` or `ParseThemeFS` for a directory. ZIPs use the
same [filesystem](../internal/zipfs/zipfs.go) as the CLI. The test uses
`WithMaxWorkers(1)` for repeatable plugin selection. It does not exercise
parallel selection or CLI output.

## Header values

Go compares every field of the returned plugin or theme. Missing,
unexpected, or changed fields fail the case. The generated headers
exercise every field in [`Plugin`](../plugin.go) and [`Theme`](../theme.go).
The sample ZIP checks that absent fields stay absent. The runner checks
the selected filename separately.

The comparison uses the strings WordPress reads before it converts
metadata for display or installation. For plugins, the `extra_plugin_headers`
filter requests raw fields under lowercase keys. This preserves values
such as `Network` when core converts its own copy to a boolean. For
themes, the upgrader reads only a subset of fields. After it accepts
the package, `get_file_data()` reads all supported fields from `style.css`.
For optional fields, the suite omits empty strings and preserves `"0"`.

## Fixture fields

| Field | Meaning |
| --- | --- |
| `ID` | Unique case name. The generator adds `plugin-` or `theme-`. |
| `Kind` | Package type set by the generator. |
| `Filename` | Name of the input inside the case directory. `existingZIP` sets this to `input.zip`. |
| `Expected` | [Complete header map](README.md#test-an-existing-zip) for a match. Omit it on errors. |
| `Error` | Use `missing` for no header or `invalid` for a malformed ZIP. Go checks `wpry.ErrNoHeader` or `zip.ErrFormat` with `errors.Is`. |
| `Path` | Filename WPry reports for a file or directory, or the path relative to the [package root](../GLOSSARY.md#language) for a ZIP. Omit it when no file should appear. |
| `PclZip` | True when WordPress should load PclZip. The JSON key is `pcl_zip` and defaults to false. |
| `Libzip` | Expected WordPress outcomes keyed by exact libzip version when they differ from 1.11.3. WPry always uses the main expectation. |

## ZIP comparisons

The fixtures distinguish a retry with PclZip from a failed write. Both
extractors can fail to create a directory or write a file. The suite
classifies those errors and an empty source as `invalid`. A sole empty
directory gives a valid package root with a `missing` header.

The `local-utf8`, `local-name`, and `local-unicode` cases change only the
first local header. The `flagged-control` and `cp437-symbol` cases differ
in the UTF-8 flag. The `raw-candidate` case checks the bytes in the Go
path before JSON encoding replaces invalid UTF-8.

## Version checks

The comparisons use WordPress 7.2 and PHP 8.5. Each `result.json` records
the PHP patch release and libzip version. We tested PHP 8.5.14 with
libzip 1.11.3 and 1.12.1 on Linux and 1.9.2 in Playground.

WPry follows the 1.11.3 column on every host. Each row describes a
[fixture](fixtures_test.go) where the WordPress results differ. First
and Second identify the headers with versions `1.0` and `2.0`.
“Retry” means WordPress switched to PclZip. “Missing” means extraction
succeeded but the package root contained no matching header. “Invalid”
means WordPress rejected the archive.

| Fixture | WPry and WordPress with 1.11.3 | Playground with 1.9.2 | WordPress with 1.12.1 |
| --- | --- | --- | --- |
| `normalized-time`, `zip64-disk-count`, `zip64-size` | Retry → Second | First | Retry → Second |
| `ascii-override` | Retry → Missing | First | Retry → Missing |
| `flagged-control` | Missing | Retry → Missing | Missing |
| `matching-unicode-control` | First | Retry → Second | First |
| `nul-override` | Missing | First | Retry → Second |
| `overlong` | First | First | Retry → Second |
| `nul` | Missing | Missing | Retry → Invalid |
| `nul-cp437`, `zip64-count` (plugin only) | First | First | Retry → Invalid |
| `partial-zip64` | Retry → Second | Retry → Second | First |

The `matching-time` control returns First in all three environments.
The suite checks each exception against the exact libzip version and
fails if Playground changes versions. A passing run verifies the
[expected differences](../docs/wordpress-compatibility.md#how-wpry-differs-from-wordpress)
in ZIP handling as well as the cases where all three agree.

[Mise](../mise.toml) selects Node.js LTS. `npm ci` installs the Playground
CLI from [`package-lock.json`](package-lock.json) into `node_modules/`.
