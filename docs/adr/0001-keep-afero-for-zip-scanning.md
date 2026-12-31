# Keep Afero for ZIP scanning

The CLI uses Afero's `zipfs` adapter over Go's `archive/zip`.
Using `archive/zip` directly as an `fs.FS` would remove a dependency,
but `ReadDir` can fail before WPry reaches a valid header. An explicit
`./` directory entry or an unrelated CP437 filename with invalid UTF-8
bytes can trigger that failure.

[ADR 0002](0002-match-wordpress-zip-header-selection.md#implementation-choices)
sets the conditions for replacing the adapter.
