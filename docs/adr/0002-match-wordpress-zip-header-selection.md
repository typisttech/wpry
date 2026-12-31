# Match WordPress header selection without extracting the ZIP

WPry scans ZIPs in place. It must read the header WordPress would find
after extraction and report the [package-relative path](../../GLOSSARY.md#language).
Extracting every file would require temporary storage and cleanup even for
packages with no header.

## Why the ZIP listing is insufficient

WordPress first calls [`unzip_file()`][unzip]. The upgrader then
[selects the package root][root] from the files and directories on disk.
A scan must account for both decisions.

| Archive entries | What WordPress sees after normal extraction | Expected WPry result |
| --- | --- | --- |
| `sample/main.php` | A single directory named `sample` | Read `main.php` |
| `sample/main.php` and `__MACOSX/info` | Only `sample` remains after WordPress skips the metadata | Read `main.php` |
| `sample/main.php` and an empty `extra/` | Two directories keep the package root at the top level | No plugin header at that level |

The table assumes a valid plugin header in `main.php`. The current CLI
infers the root from file entries. It can miss the effect of skipped
metadata or an empty sibling directory.

## Consequences

WordPress can retry extraction with PclZip. Its handling of entry names
can change which bytes reach a destination. A path match alone cannot
detect an overwrite. Conversely, WordPress can read `sample/main.php`
while WPry correctly reports `main.php`.

Test both orders when two entries write to the same destination. Give
each entry a different header. Cover both plugin PHP files and theme
stylesheets. The target is the last header WordPress wrote. WPry currently
reads the first in the [duplicate-entry cases](https://github.com/typisttech/wpry/issues/285).

When reported paths differ, explain in Go comments and the pull request
how both paths identify the same file. Link to the exact WordPress revision
so reviewers can check the decision after core changes.

## Scan limits

Follow the [compatibility target](../wordpress-compatibility.md) for malformed
archives that WordPress accepts when WPry can process them safely. An empty
ZIP and a ZIP containing only skipped metadata both leave WordPress with
[an empty source directory][empty]. Classify both as invalid archives.

Read at most the first 8 KiB of each candidate. Stop if decompression
fails within that prefix. A later candidate could supply a header that
WordPress never reaches. Corruption beyond the prefix or in another asset
can still prevent installation. Checking those bytes would require work
unrelated to header discovery.

A large image can cost little to skip, while many long filenames can
exhaust memory. Leave archive size uncapped. Measure representative
packages before setting limits on entry count or filename length.
Document each limit and report which one a scan exceeds. Defer
configuration until a caller needs it.

## Implementation choices

Keep ZIP handling internal until a library consumer needs a public API.
Prefer the Go standard library. Replace [Afero](0001-keep-afero-for-zip-scanning.md)
when a simpler alternative passes the compatibility tests. Consider a
maintained dependency if it removes substantial custom code and its
license and security record suit WPry. For custom parsing, document the
WordPress discrepancy and why available libraries cannot handle it.

[unzip]: https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1729-L1781
[root]: https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L845-L861
[empty]: https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L853-L854
