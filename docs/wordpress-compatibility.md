# WordPress header compatibility

These decisions define the target for WPry. Some changes still need
implementation. A successful scan identifies a header. It says nothing about
the integrity of the whole archive, PHP requirements or theme dependencies.

## Supported platforms

WPry supports Linux and macOS only. Both use the same directory scanner
and share tests for symbolic links and named pipes.
The raw filename test runs on Linux because macOS filesystems can reject
names that contain invalid UTF-8.

## Reference environment

Use the latest stable WordPress core release with its default configuration
on Linux and the latest stable PHP version that release officially supports.
Enable ZipArchive. Use an empty, writable extraction directory with enough
disk space. Exclude third-party hooks and filters. Use libzip 1.11.3 or newer
for ZIP consistency checks. If newer releases disagree, follow 1.11.3,
the [WordPress image version identified in #286](https://github.com/typisttech/wpry/issues/286).
The [comparison results](../conformance/reference.md#version-checks) list
the differences observed with 1.12.1. When Playground's older libzip disagrees,
use the [native Linux comparison](../conformance/README.md#run-with-native-php).

Pin the WordPress version and PHP major and minor versions for each comparison.
Verify proposed upgrades with the [conformance suite](../conformance/README.md#update-the-pinned-versions) before adopting them.
Keep WPry a standalone Go executable. Only the comparison suite needs PHP.

## File selection

Apply the same discovery rules in the library and CLI. For a ZIP, first
determine the [package root and file contents](adr/0002-match-wordpress-zip-header-selection.md).
For a directory, scan the directory the caller selected. Search only that level.

- For plugins, use the reference environment's `glob('*.php')` order.
  Skip dotfiles and uppercase extensions. Return the first valid plugin in
  that order even if a later candidate finishes parsing first.
- For themes, look for the exact name `style.css`. A case variant can contain
  a different header.
- When a directory candidate is unreadable, continue plugin discovery or
  treat the theme header as absent. For an explicit file, bypass discovery
  filters and report read failures to the caller.
- The CLI may return either result when both package types succeed. Each
  parser must independently select the file WordPress would read.

## Header values

WordPress ignores ASCII letter case in labels. For example, `Verſion`
does not match `Version`, so a later `VERSION` line supplies the value.
Unicode in values stays intact.

WPry accepts both `<?` and `<?php` before a header. WordPress tests the
captured text before it removes comment terminators and trims whitespace.
As a result, `Version:0` gives an empty field and `Version: 0` gives `"0"`.
A plugin or theme name of `"0"` after cleanup counts as missing. PHP preserves
nonbreaking spaces and trims NUL bytes at the ends of the value.

## Safety and errors

On Linux the CLI opens directory entries by their original filename bytes.
It uses `os.Root` because `os.DirFS` rejects names that contain invalid UTF-8.
Only JSON rendering replaces those bytes with U+FFFD.

During automatic discovery, the CLI may follow a symbolic link only to a
regular file within the selected directory. An external link could expose
unrelated data. Opening a named pipe can block indefinitely. Callers who
supply an `fs.FS` must enforce containment because a virtual filesystem can
hide the destination of a link. The CLI accepts relative links and direct
absolute links under the resolved directory. It skips absolute links through
aliases or chains that the rooted handle cannot resolve. Callers can select an outside file explicitly.

Prefer safe processing when WordPress behavior would expose files or exhaust
resources. For each intentional exception, obtain maintainer approval and
record the reason, an example and a regression test in the relevant decision
record and user documentation.

Distinguish invalid archives, unsupported features, resource limits, missing
headers and I/O failures. Make applicable errors identifiable in Go without
matching text. Keep existing CLI exit codes so shell scripts continue to work.
WPry can use its own messages and omit PHP warnings.

## API changes

WordPress compatibility takes priority over previous WPry behavior. Public
Go signatures may change. Follow semantic versioning and include migration
guidance for breaking changes in the release notes. Document changes to
reported paths and header selection even when signatures stay the same.

## Verification

The [conformance suite](../conformance/README.md) compares WPry with
WordPress in Playground and native PHP. Its [reference](../conformance/reference.md) describes
the checks.

Keep ordinary Go tests independent of PHP. Give each confirmed discrepancy
a minimal deterministic regression test. Share fixtures across plugins and
themes when both are affected. Generate archives in tests unless the structure
requires a binary fixture.

Prepare the pinned WordPress environment before testing. Run comparisons
in a separate CI job when relevant code, fixtures or the environment
change. Compare archive acceptance within the [scan limits](adr/0002-match-wordpress-zip-header-selection.md#scan-limits),
the selected file and its contents. Check WPry's reported path separately.
Run bounded differential fuzzing on a schedule so routine CI stays predictable.
