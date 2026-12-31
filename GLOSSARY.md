# WPry

WPry reads plugin and theme headers from WordPress packages.

## Language

**Archive root** is the top level of a ZIP archive.

**Package root** is the directory WordPress selects for installation after
extraction. It can be the top level or the sole directory at that level.

**Entry name** is the name stored in a ZIP header. The local header and
the central directory can give different names for the same entry.

**Extraction path** is the destination WordPress uses for an entry.
Several **entry names** can refer to one **extraction path**.
