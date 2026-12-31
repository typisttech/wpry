# conformance

On Linux, run these commands from this directory with Go and mise.
Preparation needs internet access. The comparison needs only loopback networking.

```sh
mise x node@26.15.1 -- node prepare.mjs
mise x node@26.15.1 -- unshare -Urn sh -ec 'ip link set lo up; node run.mjs'
```

Repeat preparation after changing WPry. Each comparison regenerates the
fixtures, so edits to `fixtures.go` need no preparation. The generated site,
binary and cases live in `_artifacts/`.

## How the scripts work

1. [`prepare.mjs`](prepare.mjs) builds WPry and installs a fresh WordPress
   site in [Playground](https://developer.wordpress.org/playground/developers/local-development/).
   It saves the site directory and Playground CLI version in `_artifacts/prepared.json`.
2. [`run.mjs`](run.mjs) reads `prepared.json` and runs [`fixtures.go`](fixtures.go)
   to generate the inputs. It creates a Playground Blueprint that runs
   [`oracle.php`](oracle.php) once per input. It then runs WPry on the same
   inputs, compares header names and versions, and checks WPry's reported
   path separately.

Both scripts import [`playground.mjs`](playground.mjs). This shared module
defines the version pins and artifact paths. Its `playground()` function
mounts the site at `/wordpress` and runs the Blueprint with PHP 8.5.
You only need to run the two commands above.

Each fixture runs in a fresh PHP request so loading PclZip signals fallback
for that ZIP alone. WordPress selects the package root and checks the header.
One WPry worker keeps plugin selection deterministic. Duplicate entries
exercise both orders and pin [#285](https://github.com/typisttech/wpry/issues/285)
until WPry selects the last entry.

Weekly CI tests the latest stable WordPress and Playground releases on PHP
8.5. A passing run proposes pins in the job summary. Copy them into
`playground.mjs` for a pull request to verify them again before adoption.

## Add a case

For a generated input, call `add` inside `cases` in [`fixtures.go`](fixtures.go).
It registers the expectations and returns the path where you write the
input. The `invalid` case uses `write` to put plain text in a file named
`input.zip`. The `forward` and `reverse` cases use `archive` to write ZIP
entries in a specific order.

## Test an existing ZIP

The `plugin-sample` case reads [`testdata/sample.zip`](testdata/sample.zip).
WordPress uses ZipArchive to extract `sample/sample.php`. Both tools must
find the plugin named `Sample` at version `2.3`. WPry must report
`sample.php` relative to the package root.

The suite tests [`testdata/truncated.zip`](testdata/truncated.zip) as both
`plugin-truncated` and `theme-truncated`. The archive contains a complete
`main.php` entry but ends before the central directory. WordPress falls
back to PclZip. Both WordPress and WPry reject the archive.

1. From `conformance/`, copy your ZIP into `testdata/`. Keep the original
   bytes. Repacking a damaged archive can remove the defect.

   ```sh
   cp /path/to/your.zip testdata/your.zip
   ```

2. In [`fixtures.go`](fixtures.go), find this call near the end of `cases`.

   ```go
   existingZIP("truncated.zip", fixture{ID: "truncated", Expected: invalid, Fallback: true})
   ```

   Copy the call and change the filename and ID. The filename is relative
   to `testdata/`. The generator copies the archive into each case as
   `input.zip`. Use a unique ID such as `your-zip`.

3. Set the expectations for your archive. The generator runs each case
   for both package types. For a plugin alone, wrap the call in
   `if kind == "plugin" { ... }`. Use `"theme"` for a theme alone.

   - Set `Expected` to `invalid` for a rejected ZIP or `missing` for a
     readable package without a header. Omit `Path` in both cases.
   - For a valid package, use the header name and version, such as
     `Expected: header{"Sample", "2.3"}`. Set `Path` to the file WPry
     should report relative to the package root. For a ZIP containing
     only `sample/sample.php`, use `Path: "sample.php"`.
   - Keep `Fallback: true` only when WordPress should use PclZip.

4. Rerun the offline command above. Look for your ID with the `plugin-`
   or `theme-` prefix. To check what WordPress returned, open `result.json`
   in that case's folder under the newest `_artifacts/cases-*/` directory.

Commit the ZIP and `fixtures.go` together for CI. Only commit archives
you can redistribute.
