# WordPress header compatibility

WPry reads plugin and theme headers. WordPress also checks whether it can
install the package. For example, WPry reports a plugin's `Requires PHP`
value even when the server runs an older PHP version and WordPress
refuses to install the plugin.

## How WPry differs from WordPress

These examples compare the current CLI with the WordPress 7.2 plugin and
theme upgraders on a case-sensitive Linux filesystem. The
[file selection rules](#file-selection) describe the target for future
changes to directory scans.

| Input | WPry CLI | WordPress |
| --- | --- | --- |
| Only `.hidden.php` or `MAIN.PHP` has a plugin header | Reads the header. | The plugin upgrader's `glob('*.php')` skips both names. |
| The only stylesheet is `Style.css` | Matches the name ignoring case. | Looks for `style.css` and reports a missing stylesheet. |
| Two PHP files have valid plugin headers | The first worker to find a valid header returns it. | Reads the first valid plugin in glob order. |
| A package contains both a plugin and a theme | Returns whichever parser succeeds first. | The chosen installer checks its own package type. |
| A directory contains `main.php` linked to a readable plugin outside it | Skips the link during discovery. | Can read the linked file. |
| A UTF-16 file with a byte order mark contains `Plugin Name: Cafe` | Decodes the text and returns `Cafe`. | `get_file_data()` searches the original bytes and misses the label. |
| A plugin declares `Network: true` | Returns the JSON string `"true"`. | `get_plugin_data()` converts the field to the boolean `true`. |

Pass a file directly to select a particular header. To scan plugin files
one at a time, use `wpry -parallel=1 ./example` or `WithMaxWorkers(1)` in Go.
The same filename filters apply with one worker. The CLI still runs the
theme parser in parallel.

### ZIP paths and legacy filenames

WordPress extracts the ZIP before it checks the package. WPry scans it in
place and reports `file` relative to the [package root](adr/0002-match-wordpress-zip-header-selection.md).
For a ZIP containing only `example/main.php`, WordPress opens the extracted
`example/main.php` and WPry reports `main.php`. Both read the same file.

In the [legacy filename example](https://github.com/typisttech/wpry/issues/301),
WordPress retries extraction with PclZip, which keeps the original bytes.
The Linux filename is `caf\x82.php`, where `\x82` stands for one byte.
WPry reads the same plugin from the ZIP and the extracted directory.
Both CLI runs exit successfully and return `"file": "caf�.php"` in JSON.
The replacement character appears only in the output. Copying that string
back into a shell can point to a different filename.

The server's libzip version can change which header WordPress reads. In the
[timestamp example](https://github.com/typisttech/wpry/issues/299), WPry
and WordPress with libzip 1.11.3 read version `2.0`. Playground with
libzip 1.9.2 reads `1.0` from the same ZIP. See the
[results by libzip version](../conformance/reference.md#version-checks).

WPry verifies the CRC for ZIP entries it reads in full, up to 8 KiB.
With `-parallel=1`, a decompression or checksum failure in `a.php` stops
the plugin scan before `b.php`. With more workers, `b.php` can finish first.
WordPress extracts the whole package, so it can also detect damage in
larger files and unrelated assets. See the [scan limits](adr/0002-match-wordpress-zip-header-selection.md#scan-limits).

## Supported platforms

WPry supports Linux and macOS only. Both use the same directory scanner
and share tests for symbolic links and named pipes.
The raw filename test runs on Linux because macOS filesystems can reject
names that contain invalid UTF-8. The archive cleanup test uses Linux's
`/proc/self/fd` to detect handles left open after a failed scan or cleanup.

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

Use the same discovery rules in the library and CLI. For a ZIP, first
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

WPry accepts both `<?` and `<?php` before a header. WordPress ignores ASCII
case in labels. For example, `Verſion` does not match `Version`, so a later
`VERSION` line supplies the value. Unicode in values stays intact.

The first matching label wins, even when its value is empty. WordPress
tests the captured text before removing comment terminators and trimming
whitespace. A line containing `Version:0` leaves the field empty and blocks
a later `Version: 4`. With a space, `Version: 0` gives `"0"`. A plugin or
theme name of `"0"` after cleanup counts as missing. PHP preserves
nonbreaking spaces and trims NUL bytes at the ends of the value.

## Safety and errors

The CLI uses `os.Root` to open [legacy filenames](#zip-paths-and-legacy-filenames)
because `os.DirFS` rejects invalid UTF-8.

During automatic discovery, the CLI may follow a symbolic link only to a
regular file within the selected directory. An external link could expose
unrelated data. Opening a named pipe can block indefinitely. Callers who
supply an `fs.FS` must enforce containment because a virtual filesystem can
hide the destination of a link. The CLI accepts relative links and direct
absolute links under the resolved directory. It skips absolute links through
aliases or chains that the rooted handle cannot resolve. Callers can
select an outside file explicitly.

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

The [comparison guide](../conformance/README.md) covers Playground and
native PHP. The [script reference](../conformance/reference.md#scripts)
lists the inputs and outputs for each command.

Keep ordinary Go tests independent of PHP. Give each confirmed discrepancy
a minimal deterministic regression test. Share fixtures across plugins and
themes when both are affected. Generate archives in tests unless the structure
requires a binary fixture.

Prepare the pinned WordPress environment before testing. Run comparisons
in a separate CI job when relevant code, fixtures or the environment
change. Compare archive acceptance within the [scan limits](adr/0002-match-wordpress-zip-header-selection.md#scan-limits),
the selected file and its contents. Check WPry's reported path separately.
Run bounded differential fuzzing on a schedule so routine CI stays predictable.
