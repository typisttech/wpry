# WPry

WPry reads plugin and theme headers from WordPress packages.

## Language

**Archive root** is the top level of a ZIP archive.

**Package root** is the directory WordPress selects for installation after
extraction. It can be the top level or the sole directory at that level.

**Entry name** is the filename stored in a ZIP record. The local header
and the central directory can store different names for the same entry.

**Extraction path** is the destination WordPress writes to disk. For
example, `example/main.php` and `./example/main.php` can both write to
`example/main.php`. The last write determines the file contents.
