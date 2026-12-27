# Keep Afero for ZIP scanning

The WPry CLI uses Go's `archive/zip` to read ZIP archives and keeps Afero's
`zipfs` adapter so it can find plugin and theme headers even when unrelated
entries have unusual names. Using `archive/zip` directly as an `fs.FS` would
remove a dependency, but [PR #259](https://github.com/typisttech/wpry/pull/259#issuecomment-8059360332)
showed that an explicit `./` directory entry or an unrelated CP437 filename
with invalid UTF-8 bytes can cause `ReadDir` to fail before WPry can filter
the entries.
