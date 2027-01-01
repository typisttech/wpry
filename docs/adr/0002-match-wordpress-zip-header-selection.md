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
Stop if a ZIP entry read fails in that prefix. The ZIP reader wraps the
cause so the plugin scanner can identify a payload failure without
enumerating every error a decompressor can return. An unexpected EOF
while decompressing an entry stops the scan. The same error from an
ordinary filesystem still allows a later candidate to succeed.

With one plugin worker, a DEFLATE or checksum error in `a.php` stops the
scan before `b.php`. With multiple workers, `b.php` can finish first.
The CLI keeps the first successful result from the plugin and theme parsers.

A stored entry can deliver exactly 8 KiB without reporting EOF. WPry
checks the CRC when it receives the last declared byte, including when
the central CRC is zero. It never requests another byte to force an EOF
check. For larger entries, WPry cannot verify the whole payload within
the header limit. Corruption in those entries or an unrelated asset can
prevent installation even when WPry returns a header.

Treat archives as untrusted. A large image can cost little to skip, while
many long filenames can exhaust memory. Measure representative packages
before setting fixed entry count and filename length limits. Document the
limits and report which one a scan exceeded. Leave archive size uncapped
and defer configuration until a caller needs it.

## Implementation choices

Keep ZIP handling internal until a library consumer needs a public API.
Prefer Go's standard library. Consider a maintained dependency when
it removes substantial custom code and its license and security record
suit WPry. For custom parsing, document the WordPress discrepancy and
why existing libraries cannot handle it.

## How WPry selects the extractor

WordPress tries ZipArchive first. If ZipArchive reports an incompatible
archive, WordPress retries the whole ZIP with PclZip. A duplicate asset
can trigger the retry even when the plugin and theme filenames are unique.
WPry checks all entries for duplicate decoded names before filtering them.

An I/O error while reading the archive stops the scan. A retry could select
a different header if a transient read failure made a valid ZIP look
inconsistent. WPry preserves the original error so callers can distinguish
a failed read from a malformed archive.

### Local and central headers

Go's `archive/zip` exposes the central directory name, flags, and extra
fields. ZipArchive also checks the local header. For example, a local
UTF-8 flag on a CP437 filename can trigger a retry.

WPry records the local header that Go reads during `zip.File.DataOffset`.
It checks the field lengths against the returned offset. This relies on
Go's implementation of `DataOffset`. Go locates ZIP64 entries, and WPry
avoids mistaking bytes in compressed data for a header signature.

WPry applies each header's Unicode Path field before comparing the name
bytes. With a matching checksum, a field can change `cafe/` to `café/`.
A conflicting ASCII replacement triggers a retry. PclZip uses the
original filename bytes, including those in the package root.

[libzip also checks Unicode Comment fields](https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_dirent.c#L520-L529)
in the central directory. For example, an ASCII replacement of `hi` with
`bye` triggers a retry if the checksum matches `hi`. A stale checksum
makes libzip ignore the replacement.

The [libzip consistency checks](https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_open.c#L599-L628)
also cover the version, compression method, raw DOS date and time, CRC,
and sizes. Two timestamps can represent the same instant but have
different bytes. That difference can change [which header WordPress reads](../../conformance/reference.md#version-checks).

When a local header defers the CRC and sizes to a
[data descriptor](https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_dirent.c#L559-L587),
WPry uses the central compressed size to locate it without inflating the
entry. A mismatch on an unrelated asset can switch the whole package to
PclZip. A zero descriptor CRC is allowed.

Once WPry has chosen the extractor, it clears the descriptor flag in
memory. Otherwise Go would reject an intact file at EOF if the descriptor
CRC differed from the central directory. The payload must still match
the central CRC as described under [scan limits](#scan-limits).

Malformed extra fields and invalid UTF-8 in a flagged comment can trigger
a retry. WPry uses libzip 1.11.3's UTF-8 checks because Go rejects some
overlong sequences that libzip accepts. A broken local header signature
prevents both extractors from reading the entry.

### Directory records

WPry checks for the ZIP64 locator before it trusts the ordinary directory
size. An incorrect size can include the ZIP64 records and still appear
to end at the right offset. If both records give an entry count, size, or
offset, the values must agree. When only the entry count needs ZIP64,
the wider count lets WPry find a header after entry 65,535.

Trailing data after the ZIP comment or inconsistent ZIP64 sizes can
trigger a retry. Go can compensate for a prefix that shifts the directory.
PclZip uses the original 32-bit directory and local header offsets.

[PclZip checks the final 22 bytes first](https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-pclzip.php#L4550-L4660).
If the end record is elsewhere, PclZip searches forward. Go searches
backward. An earlier record in a ZIP comment can select fewer entries.
WPry presents Go with a virtual end record after the entries PclZip
selects. The archive on disk stays unchanged.

## How WPry models writes

ZipArchive uses a trailing slash to identify a directory. PclZip also
honors the DOS directory bit and reduces paths before WordPress skips
metadata. Both extractors write a Unix symlink's payload as a regular
file. WPry reads those bytes without following the link.

WordPress prepares directories before it writes files. For example,
`extra/../` leaves an empty `extra/` beside `example/`. The package root
then stays at the top level. If a file must also be a directory, the
write fails. WordPress stops there. WPry reports an invalid ZIP.

WPry indexes files by extraction path in archive order. Each write
replaces the previous entry at that path. The CLI reports `main.php` for
`./example/main.php` when `example/` is the sole top-level directory.

This supersedes [ADR 0001](0001-keep-afero-for-zip-scanning.md). Afero
could return the advertised number of bytes and hide a checksum error
at the end of a short file. WPry opens the selected `zip.File` directly
so the parser receives the error. The index keeps raw filename bytes,
including names that Go's `zip.Reader.Open` would reject.
