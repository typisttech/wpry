# conformance

On Linux, run these commands from this directory with Go, mise and Info-ZIP (`zip` and `zipnote`).
Preparation builds WPry and installs WordPress in [Playground](https://developer.wordpress.org/playground/developers/local-development/).
The comparison needs only loopback networking.

```sh
mise x node@26.15.1 -- node run.mjs prepare
mise x node@26.15.1 -- unshare -Urn sh -ec 'ip link set lo up; node run.mjs'
```

Repeat preparation after changing Go code. The generated site, binary and
cases live in `_artifacts/`. Ordinary Go tests need none of these tools.

Each fixture runs in a fresh PHP request so loading PclZip signals fallback
for that ZIP alone. WordPress selects the package root and checks the header.
We compare names and versions, then check WPry's package-relative path.
One WPry worker keeps plugin selection deterministic. Duplicate entries
exercise both orders and pin [#285](https://github.com/typisttech/wpry/issues/285)
until WPry selects the last entry.

Weekly CI tests the latest stable WordPress and Playground releases on PHP
8.5. A passing run proposes pins in the job summary. Copy them into
`run.mjs` for a pull request to verify them again before adoption.

## Add a case

In [run.mjs](run.mjs), add the case inside the `[kind, main]` loop.
The runner tests it once for plugins and once for themes. Give the case
a unique name. `add()` registers the checks and returns the path where
you write the input.

For example, put these lines after the existing `invalid` case to test
a ZIP truncated after the four-byte signature of its first file header.

```js
const file = add('truncated', 'input.zip', 'invalid', undefined, true);
writeFileSync(file, Buffer.from([0x50, 0x4b, 0x03, 0x04]));
```

The `.zip` extension triggers archive handling. The last three arguments
tell the runner what to check.

- `'invalid'` means WordPress and WPry reject the archive. Use `'missing'`
  for a readable package without a header, or `first` or `second` for
  the expected header contents.
- `undefined` means WPry should report no file. For a successful ZIP,
  use `main` if WPry should report `main.php` or `style.css`.
- `true` means WordPress should fall back to PclZip. Omit this argument
  when ZipArchive handles the input.

Run the offline command above again. Look for `plugin-truncated ok`
and `theme-truncated ok`. To inspect WordPress's result, open
`result.json` in the corresponding case folder under the newest
`_artifacts/cases-*/` directory.
