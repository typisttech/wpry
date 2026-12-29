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
