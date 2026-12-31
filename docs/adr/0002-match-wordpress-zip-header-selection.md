# Read ZIP headers from the same file as WordPress

WPry must read plugin and theme headers from the file WordPress selects
after extraction. WPry reports paths relative to the [package root](../../GLOSSARY.md#language),
so `main.php` can identify the file WordPress extracts as `example/main.php`.
Comparing path strings alone can reject that valid result or miss a header
that WordPress overwrote.

## Why WPry scans the ZIP in place

WPry only needs to read candidate headers. Extracting the whole package
would write unrelated assets to disk and require a writable temporary
directory and cleanup, even when the archive contains no header.

WPry builds an in-memory view of the files and directories WordPress would
leave on disk. This choice means WPry must account for extraction decisions
that affect which header it reads. For example, WordPress can retry a ZIP
with PclZip, which handles entry names differently. That can change which
entry supplies the contents of `main.php` even when its path stays the same.

## Consequences

Use the result of WordPress's [`unzip_file()`](https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1729-L1781)
and [package root selection](https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L845-L861)
as the reference. The ZIP listing alone can mislead. WordPress skips
`__MACOSX/` during normal extraction, but an empty sibling directory such
as `extra/` keeps WordPress at the top level.

When two entries write to the same destination, give them distinct headers
and test both orders. Check that WPry reads the last header WordPress wrote.
Cover both a plugin PHP file and a theme's `style.css`.

Explain any difference in path spelling in the Go comments and pull request
description. Show how both paths identify the same file. Link to the exact
WordPress revision so reviewers can verify the behavior after upstream changes.

## Scan limits

Follow the [WordPress compatibility target](../wordpress-compatibility.md)
even for malformed archives WordPress accepts when WPry can process them
safely. An empty ZIP and one containing only skipped metadata both leave
WordPress with [an empty source directory](https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L853-L854).
Classify both as invalid archives.

Read at most the first 8 KiB of each candidate for header discovery.
If decompression fails while reading that prefix, stop. Choosing a later
candidate could report a header WordPress never reaches. Corruption in a
later block or an unrelated asset can prevent installation even when WPry
returns a header. Checking those bytes would require decompressing data
that header discovery never uses.

Treat archives as untrusted. A large image can cost little to skip, while
many long filenames can exhaust memory. Measure representative packages
before setting fixed entry count and filename length limits. Document the
limits and report which one a scan exceeded. Leave archive size uncapped
and defer configuration until a caller needs it.

## Implementation choices

Keep ZIP handling internal until a library consumer needs a public API.
Prefer Go's standard library. Replace [Afero](0001-keep-afero-for-zip-scanning.md)
when a simpler alternative passes the compatibility tests. Consider a
maintained dependency when it removes substantial custom code and its
license and security record suit WPry. For custom parsing, document the
WordPress discrepancy and why existing libraries cannot handle it.

## How WPry selects the extractor

Go's `archive/zip` exposes the central directory name, flags, and extra
fields. ZipArchive also checks the local header. A local UTF-8 flag on a
CP437 name can cause WordPress to retry the entire archive with PclZip.
A Unicode Path field can make two different names agree.

WPry records the local header read during `zip.File.DataOffset` and checks
the lengths against the returned offset. This relies on how Go reads that
header. It lets Go locate ZIP64 entries and avoids searching compressed
data for a header signature. The [comparison fixtures](../../conformance/reference.md#zip-comparisons)
check both outcomes when the local header differs.

WPry compares local and central name bytes after applying valid Unicode
Path fields independently in each header. A field can change `cafe/` to
`café/` when the checksum matches. A conflicting all-ASCII replacement
triggers PclZip, which uses the original name.

WPry checks the version, method, DOS timestamp, CRC, and sizes
against the [libzip consistency rules](https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_open.c#L599-L628).
A malformed extra field or a comment that violates the UTF-8 flag can
also trigger a retry. WPry follows libzip 1.11.3's byte checks here because
Go rejects some overlong sequences that libzip accepts. A broken local
signature prevents both extractors from reading the entry.

WPry compares the raw DOS date and time fields. Two encodings of the same
instant can trigger PclZip and change which header wins. Playground uses
libzip 1.9.2, which normalizes the times. We follow the newer behavior
verified with [native PHP](../../conformance/README.md#run-with-native-php).

WPry checks the recorded directory and local header offsets. If both
ordinary and ZIP64 records give an entry count, size or offset, they must
agree. A discrepancy sends WordPress to PclZip.
Go can compensate for a prefix that shifts the directory. PclZip needs
the original 32-bit offsets to work, even for a ZIP64 archive. When only
the entry count requires ZIP64, WPry checks the ZIP64 end record so it
can still find a header after entry 65,535. Trailing
data after the ZIP comment or an inconsistent ZIP64 size field can
trigger a retry.

[PclZip checks the final 22 bytes first](https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-pclzip.php#L4550-L4660).
If the end record is elsewhere, PclZip searches forward. Go searches
backward. An earlier record in a ZIP comment can select fewer entries.
WPry presents Go with a virtual end record after the entries PclZip
selects. The archive on disk stays unchanged.

WPry checks for duplicate decoded names before filtering entries. A duplicate
asset can cause a retry even if the header files have distinct names.
PclZip reduces paths before WordPress skips metadata. It preserves the
original filename bytes, so WPry also uses those bytes to open the package
root and the candidate. JSON replaces invalid UTF-8 with U+FFFD.

## How WPry models writes

ZipArchive uses a trailing slash to identify a directory. PclZip also
honors the DOS directory bit. Both extractors write a Unix symlink's
payload as a regular file. WPry reads that payload without following it.

WordPress prepares directories before it writes files. For example,
`extra/../` leaves an empty `extra/` beside `example/`. The package root
then stays at the top level. A file that must also be a directory makes
extraction fail. WPry reports an invalid ZIP for this conflict and never
retries a failed write.

Afero keeps the first entry at each path. WPry reverses the validated
entries so Afero exposes the last write. The CLI reports `main.php` for
`./example/main.php` when `example/` is the sole top-level directory.
