# Keep Afero for ZIP scanning

The WPry CLI keeps Afero's `zipfs` adapter over Go's `archive/zip` to preserve
compatibility with ZIP archives that contain unusual entry names. Using
`archive/zip` directly as an `fs.FS` would remove a dependency, but an explicit
`./` directory entry or an unrelated CP437 filename with invalid UTF-8 bytes
can cause `ReadDir` to fail before WPry can look for plugin or theme headers.
