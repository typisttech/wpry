# Conformance suite reference

The suite compares WPry with WordPress running in
[Playground](https://developer.wordpress.org/playground/developers/local-development/).
The [compatibility target](../docs/wordpress-compatibility.md) covers more
behavior than these cases exercise. See the [guide](README.md) to run
the suite or add an input.

## Scripts

| File | Responsibility |
| --- | --- |
| [`prepare.mjs`](prepare.mjs) | Builds WPry, installs a fresh WordPress site, and saves the site path and Playground CLI version in `_artifacts/prepared.json`. |
| [`run.mjs`](run.mjs) | Reads the saved settings, runs the Go generator, and writes a Playground Blueprint with one PHP request per case. It compares the results and checks WPry's path. |
| [`playground.mjs`](playground.mjs) | Defines the version pins and artifact paths. Both scripts use its `playground()` function to mount the site at `/wordpress` and run the Blueprint. |
| [`fixtures.go`](fixtures.go) | Creates a directory for each case and prints the expectations as JSON. It embeds `testdata/*.zip` and copies each registered archive byte for byte to `input.zip`. |
| [`oracle.php`](oracle.php) | Reads the input with WordPress and saves the result, runtime versions, and `pcl_zip` flag in the case's `result.json`. |

## What the comparison checks

For a standalone file, WordPress reads the requested fields with
`get_file_data()`. For a directory, the plugin or theme upgrader runs
`check_package()` on that directory.

For a ZIP, `unzip_file()` extracts into an empty directory.
`WP_Upgrader::install_package()` selects the package root. The suite stops
the installation before WordPress copies any files and checks the selected
directory. Each case starts a fresh PHP request, so a loaded PclZip class
sets `pcl_zip` to `true` for that case alone.

The runner checks the WordPress result against the fixture. It then
runs WPry with `-parallel 1` on the original input. One plugin worker
makes the candidate order repeatable. The suite does not test parallel
plugin selection.

## Header values

The runner compares the entire `plugin` or `theme` object. Missing,
unexpected, or changed fields fail the case. The generated headers
exercise every field in [`Plugin`](../plugin.go) and [`Theme`](../theme.go).
The sample ZIP checks that absent fields stay absent. The runner checks
WPry's `file` separately.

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
| `Expected` | WordPress result. Use a [complete header map](README.md#test-an-existing-zip) for a match, `missing` for no header, or `invalid` for a ZIP rejected with `incompatible_archive`. Unexpected WordPress errors stop the run. |
| `Path` | Filename WPry reports for a file or directory, or the [package-relative path](../GLOSSARY.md#language) for a ZIP. Omit it when no file should appear. |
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
