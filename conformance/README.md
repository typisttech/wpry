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
