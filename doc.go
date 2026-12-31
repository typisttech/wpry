// Package wpry reads WordPress [plugin headers] and [theme headers] without
// executing PHP.
//
// Use [ParsePlugin] or [ParseTheme] when you have the file open. Use
// [ParsePluginFS] or [ParseThemeFS] to find a file at the root of an
// [io/fs.FS]. The filesystem parsers also return the selected filename.
// Callers control which files and symbolic links the filesystem can open.
//
// Each parser reads at most the first 8 KiB of a file. It removes a UTF-8
// byte order mark and accepts valid UTF-8. For other input it tries UTF-32
// and UTF-16 with byte order marks, then Windows-1252 and ISO-8859-1.
// If all conversions fail, it keeps the original bytes. It treats carriage
// returns as line feeds, so it accepts CR, CRLF, and LF line endings.
//
// Field extraction follows WordPress [get_file_data] and
// [_cleanup_header_comment]. The parsers keep header values as strings.
// They do not check dependencies or whether WordPress can install a package.
//
// [plugin headers]: https://developer.wordpress.org/plugins/plugin-basics/header-requirements/
// [theme headers]: https://developer.wordpress.org/themes/classic-themes/basics/main-stylesheet-style-css/
// [get_file_data]: https://developer.wordpress.org/reference/functions/get_file_data/
// [_cleanup_header_comment]: https://developer.wordpress.org/reference/functions/_cleanup_header_comment/
package wpry
