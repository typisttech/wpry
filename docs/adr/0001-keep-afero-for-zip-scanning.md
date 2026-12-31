# Keep Afero for ZIP scanning

[ADR 0002](0002-match-wordpress-zip-header-selection.md#how-wpry-models-writes)
supersedes this decision. WPry now indexes raw paths itself and reads ZIP
entries directly so checksum errors reach the parser.

WPry originally used Afero's `zipfs` adapter to handle unusual ZIP entry
names. Using Go's `archive/zip` directly as an `fs.FS` can cause `ReadDir`
to fail on an explicit `./` entry or a CP437 filename with invalid UTF-8
bytes before WPry can look for plugin or theme headers.
