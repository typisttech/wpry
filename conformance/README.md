# Compare WPry with WordPress

Use this suite to check which plugin or theme header WordPress reads and
what WPry reports for the same input. For fixture
fields and coverage, see the [suite reference](reference.md).

## Run the comparison

Run these commands from `conformance/` on Linux with Go and mise installed.

1. Prepare the site with internet access. Mise supplies Node.js LTS.

   ```sh
   go mod download
   mise trust ../mise.toml
   mise install node
   mise x -- npm ci
   mise x -- node prepare.mjs
   ```

   This records the site in `_artifacts/prepared.json`. Repeat this step
   after changing the pinned versions.

2. Run the comparison.

   ```sh
   mise x -- go test -tags conformance -count=1 -v
   ```

   Each run regenerates the fixtures, so repeat this step after editing WPry
   or a case. `-count=1` disables the Go test cache.

3. Check the exit status and the case IDs. A passing run exits with zero.
   Check that the `forward` and `reverse` cases pass for both plugins and
   themes. These cases check which duplicate entry supplies the header.

## Run with native PHP

Use native Linux PHP to verify ZIP behavior when Playground's libzip 1.9.2
differs from the [target](../docs/wordpress-compatibility.md#reference-environment).
Use PHP 8.5 with ZipArchive linked to libzip 1.11.3 or newer, mbstring and
PDO SQLite. After preparing the site above, copy it to an isolated directory
and enable the SQLite drop-in bundled with Playground.

```sh
site=$(mktemp -d "$PWD/_artifacts/native-XXXXXXXX")
cp -a "$(mise x -- node -p "require('./_artifacts/prepared.json').site")/." "$site/"
plugins="$site/wp-content/plugins"
unzip -q node_modules/@wp-playground/cli/sqlite-database-integration.zip -d "$plugins"
mv "$plugins/plugin-sqlite-database-integration" "$plugins/sqlite-database-integration"
cp "$plugins/sqlite-database-integration/db.copy" "$site/wp-content/db.php"
WPRY_NATIVE_WP="$site" go test -tags conformance -count=1 -v
```

Each case runs in a fresh PHP process. The test logs the case directory
under `$TMPDIR` (normally `/tmp`). Use a filesystem that accepts non-UTF-8
filenames so WordPress can extract the legacy names.

## How the scripts work

See the [script reference](reference.md#scripts) for the role of each
file and [what the comparison checks](reference.md#what-the-comparison-checks)
for the WordPress calls behind each result.

## Test an existing ZIP

1. Copy the original archive into `testdata/` with a lowercase `.zip`
   extension. Repacking can remove the defect you want to reproduce.

   ```sh
   cp /path/to/your.zip testdata/your.zip
   ```

2. In [`fixtures_test.go`](fixtures_test.go), copy the closest `existingZIP` call
   inside `cases`. For a valid plugin, start with the
   [sample ZIP](testdata/sample.zip).

   ```go
   if kind == "plugin" {
		existingZIP("sample.zip", fixture{
			ID: "sample", Path: "sample.php",
			Expected: header{
				"name": "Sample", "version": "2.3",
				"description": "Existing plugin", "author": "Tester",
			},
		})
   }
   ```

   Use `kind == "theme"` for a theme alone. For an archive that both
   parsers should reject, start with the [truncated ZIP](testdata/truncated.zip).
   Put the call outside the package type check.

   ```go
   existingZIP("truncated.zip", fixture{ID: "truncated", Error: invalid, PclZip: true})
   ```

3. Change the filename to `your.zip` and give the case a unique ID.
   Set the [expected result, reported path, and PclZip flag](reference.md#fixture-fields).
   For a match, include every nonempty header field in `Expected`.
   Use WPry's JSON keys and keep values such as `"network": "true"` as strings.
   For `sample/sample.php`, the package root is `sample`, so `Path` is
   `"sample.php"`.

4. [Run the comparison](#run-the-comparison) and check each new case ID.
   Commit the ZIP and `fixtures_test.go` together. Only commit files you can
   redistribute.

## Add a case

Generate the input when the case does not depend on the exact bytes of
an existing archive.

1. In [`fixtures_test.go`](fixtures_test.go), add a call to `add` inside `cases`.
   Use a unique ID and set the [fixture fields](reference.md#fixture-fields).
   The function returns the path for your input.
2. Write the input at that path. Use `write` for a file, `archive(t, ...)` for
   ordered ZIP entries, or `os.Mkdir` for a directory. The `invalid` case
   writes plain text to `input.zip`. The `forward` and `reverse` cases
   write duplicate entries in opposite orders.
3. [Rerun the comparison](#run-the-comparison). Check both the `plugin-`
   and `theme-` results unless you limited the case to one package type.

## Investigate a failure

Find the case ID in the failing Go subtest. The test logs its
`_artifacts/cases-*/` directory. Open the case’s `result.json` to see what
WordPress read. For a ZIP, inspect `extracted/` to see what it wrote.

To rerun the sample plugin alone, use the following command. Playground
still reads all fixtures in one batch. Go compares only the selected case.

```sh
mise x -- go test -tags conformance -count=1 -v -run TestConformance/plugin-sample
```

A WordPress failure shows how the result differs from the fixture. A
header failure shows the expected fields and what WPry returned. Go checks
the path separately. See [ZIP selection](../docs/adr/0002-match-wordpress-zip-header-selection.md)
for how the directory layout and duplicate entries affect discovery.

## Update the pinned versions

Set `WORDPRESS` and `PHP` in [`playground.mjs`](playground.mjs). Use the
major and minor version for PHP, such as `8.5`.

To change Playground, run `mise x -- npm install --save-exact @wp-playground/cli@VERSION`
with the desired version. Commit `package.json` and `package-lock.json` together.
After changing versions, [prepare and compare](#run-the-comparison).
