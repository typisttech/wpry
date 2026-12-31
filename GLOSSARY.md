# WPry

WPry reads WordPress plugin and theme headers. These terms describe which
file supplies the metadata and how to identify it in a package.

## Language

**Plugin header** is the metadata in a PHP file that identifies a WordPress
plugin. Its required field is `Plugin Name`.

**Theme header** is the metadata in a theme's main stylesheet, `style.css`.
Its required field is `Theme Name`.

**Header discovery** is the selection of a file with a **plugin header**
or **theme header** within a directory or package.

**Archive root** is the top level of a ZIP before extraction.

**Package root** is the directory WordPress selects for installation after
extraction. It is the extraction directory or its sole top-level directory.

**Package-relative path** is a file's path from the **package root**.
If the **archive root** contains only `sample/sample.php`, the
**package-relative path** is `sample.php`.
