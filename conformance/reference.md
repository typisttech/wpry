# Conformance suite reference

The suite compares WPry with WordPress running in
[Playground](https://developer.wordpress.org/playground/developers/local-development/).
The [compatibility target](../docs/wordpress-compatibility.md) covers more
behavior than these cases exercise. See the [guide](README.md) to run
the suite or add an input.

## Scripts

| File | Responsibility |
| --- | --- |
| [`prepare.mjs`](prepare.mjs) | Installs a fresh WordPress site and saves the site path and Playground CLI version in `_artifacts/prepared.json`. |
| [`run.mjs`](run.mjs) | Reads case IDs, kinds, and filenames from Go on standard input. Runs one PHP request per case and checks runtime versions. |
| [`playground.mjs`](playground.mjs) | Defines the version pins and artifact paths. Both scripts use its `playground()` function to mount the site at `/wordpress` and run the Blueprint. |
| [`fixtures_test.go`](fixtures_test.go) | Generates files, directories, and ZIPs. Copies registered archives from `testdata/` byte for byte. |
| [`oracle.php`](oracle.php) | Reads the input with WordPress and saves the result, runtime versions, and `pcl_zip` flag in the case's `result.json`. |
| [`conformance_test.go`](conformance_test.go) | Generates the fixtures, runs Playground once, then compares the WordPress results with direct calls to WPry in Go subtests. |

## What the comparison checks

For a standalone file, WordPress reads the requested fields with
`get_file_data()`. For a directory, the plugin or theme upgrader runs
`check_package()` on that directory.

For a ZIP, `unzip_file()` extracts into an empty directory.
`WP_Upgrader::install_package()` selects the package root. The suite stops
the installation before WordPress copies any files and checks the selected
directory. Each case starts a fresh PHP request, so a loaded PclZip class
sets `pcl_zip` to `true` for that case alone.

Go checks each WordPress result against the fixture, then uses that result
as the expected value for WPry. It calls `ParsePlugin` or `ParseTheme` for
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
| `Known` | Expected WPry header for a documented difference. By default WPry must match WordPress. |

## Known differences

When duplicate entries write to the same destination, WordPress falls back
to PclZip and reads the last entry. WPry reads the first
([#285](https://github.com/typisttech/wpry/issues/285)). The `forward`
and `reverse` fixtures swap the headers to check both orders for plugins
and themes. The runner asserts both results. A fix that makes WPry agree
with WordPress will fail the old `Known` expectation.

## Version checks

Regular runs check the pinned Playground CLI, WordPress, PHP, and libzip
versions. The [weekly job](../.github/workflows/conformance.yml) tries the
latest stable Playground CLI and WordPress releases with the configured PHP
series. It checks that all cases report the same runtime versions. After
a successful run, it publishes changed pins in the job summary. The
repository keeps its current pins until a maintainer adopts the change.
