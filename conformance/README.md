# Compare WPry with WordPress

Use this suite to check which plugin or theme header WordPress reads and
what WPry reports for the same input. For fixture
fields and coverage, see the [suite reference](reference.md).

## Run the comparison

Run the commands from `conformance/` on Linux. Install Go, mise, `unshare`,
and `ip`. The offline command requires permission to create user and
network namespaces. The [CI workflow](../.github/workflows/conformance.yml)
uses a privileged network setup on GitHub runners.

1. Prepare the site with internet access. Mise supplies Node.js.

   ```sh
   mise x node@26.15.1 -- node prepare.mjs
   ```

   Wait for the command to finish. It builds `_artifacts/wpry` and records
   the site in `_artifacts/prepared.json`. Repeat this step after changing
   WPry or the pinned versions.

2. Run the comparison with only loopback networking.

   ```sh
   mise x node@26.15.1 -- unshare -Urn sh -ec 'ip link set lo up; node run.mjs'
   ```

   `unshare` isolates the process from the host network. The `ip` command
   enables localhost for Playground. Each run regenerates the fixtures,
   so you can repeat this step alone after editing a case.

3. Check the exit status and the case IDs. A passing run exits with zero.
   Look for `plugin-sample ok` and `theme-truncated ok`. The duplicate
   cases print `known difference #285` when both results match their
   [recorded expectations](reference.md#known-differences).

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

2. In [`fixtures.go`](fixtures.go), copy the closest `existingZIP` call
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
   existingZIP("truncated.zip", fixture{ID: "truncated", Expected: invalid, PclZip: true})
   ```

3. Change the filename to `your.zip` and give the case a unique ID.
   Set the [expected result, reported path, and PclZip flag](reference.md#fixture-fields).
   For a match, include every nonempty header field in `Expected`.
   Use WPry's JSON keys and keep values such as `"network": "true"` as strings.
   For `sample/sample.php`, the package root is `sample`, so `Path` is
   `"sample.php"`.

4. [Run the comparison](#run-the-comparison) and check each new case ID.
   Commit the ZIP and `fixtures.go` together. Only commit files you can
   redistribute.

## Add a case

Generate the input when the case does not depend on the exact bytes of
an existing archive.

1. In [`fixtures.go`](fixtures.go), add a call to `add` inside `cases`.
   Use a unique ID and set the [fixture fields](reference.md#fixture-fields).
   The function returns the path for your input.
2. Write the input at that path. Use `write` for a file, `archive` for
   ordered ZIP entries, or `os.Mkdir` for a directory. The `invalid` case
   writes plain text to `input.zip`. The `forward` and `reverse` cases
   write duplicate entries in opposite orders.
3. [Rerun the comparison](#run-the-comparison). Check both the `plugin-`
   and `theme-` results unless you limited the case to one package type.

## Investigate a failure

Find the case ID in the assertion. Open its `result.json` under the newest
`_artifacts/cases-*/` directory. Compare the WordPress result with the
fixture before investigating WPry. For example, these commands inspect
the sample plugin and rerun WPry on the same ZIP.

```sh
case_dir=$(ls -td _artifacts/cases-*/plugin-sample | head -n 1)
cat "$case_dir/result.json"
_artifacts/wpry -parallel 1 "$case_dir/input.zip"
```

Compare the entire `plugin` or `theme` object with the WordPress result.
Check WPry's `file` against the fixture's `Path`. WordPress's `result.json` omits the
path. For a ZIP, inspect `extracted/` in the case folder to see which
files WordPress wrote. See [ZIP selection](../docs/adr/0002-match-wordpress-zip-header-selection.md)
for how the directory layout and duplicate entries affect discovery.

## Update the pinned versions

1. Open the latest successful weekly [conformance run](https://github.com/typisttech/wpry/actions/workflows/conformance.yml).
   Look for a verified upgrade candidate in the job summary.
2. If the summary proposes new versions, copy `PLAYGROUND` and `VERSIONS`
   into [`playground.mjs`](playground.mjs).
3. [Prepare and compare](#run-the-comparison) with the new pins. Open a
   pull request and check that the pinned CI run passes before adoption.
