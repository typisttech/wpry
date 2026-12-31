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

In [fixtures.go](fixtures.go), add the case inside `cases`. The generator
calls this function once for plugins and once for themes. Give the case
a unique ID. `add` registers the expectations and returns the path where
you write the input.

For example, put these lines after the existing `invalid` case to test
a ZIP truncated after the four-byte signature of its first file header.

```go
file := add(fixture{
	ID:       "truncated",
	Filename: zipName,
	Expected: "invalid",
	Fallback: true,
})
write(file, "PK\x03\x04")
```

- `zipName` is `input.zip`. The extension triggers archive handling.
- `Expected` is `"invalid"` when WordPress rejects the archive. Use
  `missing` for a readable package without a header, or `first` or
  `second` for the expected header contents.
- Omit `Path` when WPry should report no file. For a successful ZIP,
  set `Path: mainFile` if WPry should report `main.php` or `style.css`.
- Set `Fallback: true` when WordPress should fall back to PclZip.
  Omit it when ZipArchive handles the input.

Run the offline command above again. Look for `plugin-truncated ok`
and `theme-truncated ok`. To inspect WordPress's result, open
`result.json` in the corresponding case folder under the newest
`_artifacts/cases-*/` directory.
