# WordPress header compatibility

WPry aims to select the same file and read the same header as WordPress.
This document defines the target. The [CLI guide](../README.md#cli-usage)
describes current behavior. A successful scan says nothing about archive
integrity, PHP requirements, or theme dependencies.

## Reference environment

Use one Linux environment with the latest stable WordPress release and
the latest stable PHP version that release officially supports. Keep core
defaults, enable ZipArchive, and exclude third-party hooks and filters.
Extract each ZIP into an empty, writable directory with enough free space.

Pin the WordPress revision and the PHP and libzip versions for comparisons.
Propose upgrades automatically and verify them before adoption. The
[conformance suite](../conformance/README.md) uses the versions in
[`playground.mjs`](../conformance/playground.mjs). Its weekly check updates
candidates within the configured PHP series. It does not select a new PHP series.

## File selection

The library and CLI share the same discovery target. For directories,
search only the level the caller selected. For ZIPs, first determine the
[package root and extracted contents](adr/0002-match-wordpress-zip-header-selection.md).

| Input | Required behavior |
| --- | --- |
| Explicit file | Read the named file regardless of its filename. Report read failures. |
| Plugin directory | Follow the reference environment's `glob('*.php')` order. Skip dotfiles, uppercase extensions, and unreadable files. Select the first valid plugin even if another worker finishes earlier. |
| Theme directory | Read exactly `style.css`. Treat an unreadable stylesheet as absent. A case variant can contain a different header. |
| Both package types succeed | The CLI may return either result. Each parser must independently select the file WordPress would read. |

WPry currently matches filenames without regard to case, includes hidden
PHP files, and can return the first worker to succeed. The comparison
uses one plugin worker to make selection repeatable. It cannot establish
that parallel scans follow WordPress order.

## Safety and errors

During discovery, the CLI may follow a symbolic link only to a regular
file inside the selected directory. A link can expose unrelated files.
Opening a named pipe can block indefinitely. Callers can select an outside
file explicitly. Callers who supply an `fs.FS` must enforce containment
because the filesystem can hide a link's destination.

Protect files and resources when matching WordPress would put them at risk.
Obtain maintainer approval for each deliberate exception. Record the reason,
an example, and a link to a regression test in the relevant decision record
and user documentation.

Distinguish invalid archives, unsupported features, resource limits,
missing headers, and I/O failures. Go callers must be able to identify
applicable errors without matching text. Preserve CLI exit codes for shell
scripts. WPry can use its own messages and omit PHP warnings.

## API changes

WordPress compatibility takes priority over earlier WPry behavior.
Follow semantic versioning when public Go signatures change. Include
migration instructions for breaking changes in the release notes.
Document changes to file selection and reported paths even when the
signatures stay the same.

## Verification

Keep WPry and ordinary Go tests independent of PHP. Give each confirmed
difference a minimal, repeatable regression test. Share fixtures across
plugins and themes when both are affected. Generate archives in tests
unless the case depends on the original archive bytes.

Prepare WordPress before testing. Run comparisons offline in a separate
CI job when the code, fixtures, or reference environment changes.
Compare archive acceptance within the [scan limits](adr/0002-match-wordpress-zip-header-selection.md#scan-limits),
the selected file, and its contents. Check the reported path separately.
The [suite reference](../conformance/reference.md) describes current coverage.

Schedule bounded differential fuzzing separately to keep routine CI
predictable. The weekly version check runs fixed cases and does not fuzz.
