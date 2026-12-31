# Compare WPry with WordPress

Run the commands from `conformance/` on Linux with Go installed. The [script reference](reference.md#scripts)
lists the files each command reads and writes.

## Run the comparison

1. To check WPry alone, run the Go fixtures. This step needs no WordPress site.

	```sh
	go test -count=1 .
	```

2. For a WordPress comparison, install mise. Use an internet connection
   for setup. Repeat setup after you change the pinned versions.

	```sh
	go mod download
	mise trust ../mise.toml
	mise install node
	mise x -- npm ci
	mise x -- node prepare.mjs
	```

3. Check that `_artifacts/prepared.json` points to the new WordPress site.
   Run Playground after each change to WPry or the fixtures.

	```sh
	mise x -- go test -tags conformance -count=1 -v
	```

4. Check that `TestFixtures` and `TestConformance` both pass. If a case fails,
   [inspect its input and result](#investigate-a-failure).

## Run with native PHP

Use native PHP to [compare libzip versions](reference.md#version-checks).
Use PHP 8.5 with mbstring, PDO SQLite, and ZipArchive linked to libzip
1.11.3 or newer. Set `TMPDIR` to a filesystem that accepts non-UTF-8
filenames if the default temporary directory rejects them.

1. Complete the [Playground setup](#run-the-comparison) through `node prepare.mjs`.
2. Copy the site to a separate directory. Install the SQLite plugin and its drop-in.

	```sh
	site=$(mktemp -d "$PWD/_artifacts/native-XXXXXXXX")
	prepared=$(mise x -- node -p "require('./_artifacts/prepared.json').site")
	cp -a "$prepared/." "$site/"
	plugins="$site/wp-content/plugins"
	unzip -q node_modules/@wp-playground/cli/sqlite-database-integration.zip -d "$plugins"
	mv "$plugins/plugin-sqlite-database-integration" "$plugins/sqlite-database-integration"
	cp "$plugins/sqlite-database-integration/db.copy" "$site/wp-content/db.php"
	```

3. Run the tests in the same shell. Check the PHP and libzip versions in the log.

	```sh
	WPRY_NATIVE_WP="$site" go test -tags conformance -count=1 -v
	```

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
3. [Run the comparison](#run-the-comparison). Check both the `plugin-`
   and `theme-` results unless you limited the case to one package type.

## Investigate a failure

1. Find the failed subtest and the run directory in the `TestConformance`
   log. For Playground, look under `_artifacts/`. For native PHP, look
   in the system temporary directory.
2. Open the [case files](reference.md#case-files) for that ID. Compare
   `result.json` with the [fixture fields](reference.md#fixture-fields).
   For ZIPs, check `extracted/` for the [package root and final file contents](../docs/adr/0002-match-wordpress-zip-header-selection.md).
3. Read the failure message. `WordPress` compares WordPress with the fixture.
   `header` compares WPry with the fixture. `path` shows the filename WPry returned.
4. Rerun the failed case. Replace `plugin-sample` with the ID from the log.

```sh
mise x -- go test -tags conformance -count=1 -v -run TestConformance/plugin-sample
```

For native PHP, use the site you [prepared earlier](#run-with-native-php).

```sh
WPRY_NATIVE_WP="$site" go test -tags conformance -count=1 -v -run TestConformance/plugin-sample
```

## Update the pinned versions

1. For a WordPress or PHP upgrade, update the version checks in
   [`native.php`](native.php) and the constants in [`playground.mjs`](playground.mjs).
   Use the PHP major and minor versions, such as `8.5`.
2. For a Playground upgrade, replace `VERSION` with the release number.
   Commit `package.json` and `package-lock.json` together.

	```sh
	mise x -- npm install --save-exact @wp-playground/cli@VERSION
	```

3. [Prepare a new site and run the comparison](#run-the-comparison).
   If Playground changes libzip, check the version guard in
   [`conformance_test.go`](conformance_test.go). Verify the [version-specific results](reference.md#version-checks)
   with native PHP before you change `libzipOutcomes` in [`fixtures_test.go`](fixtures_test.go).
