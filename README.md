# WPry

[![Go Reference](https://pkg.go.dev/badge/github.com/typisttech/wpry.svg)](https://pkg.go.dev/github.com/typisttech/wpry)
[![GitHub Release](https://img.shields.io/github/v/release/typisttech/wpry)](https://github.com/typisttech/wpry/releases/latest)
[![Test](https://github.com/typisttech/wpry/actions/workflows/test.yml/badge.svg)](https://github.com/typisttech/wpry/actions/workflows/test.yml)
[![codecov](https://codecov.io/gh/typisttech/wpry/graph/badge.svg?token=HD0PRS6E1A)](https://codecov.io/gh/typisttech/wpry)
[![License](https://img.shields.io/github/license/typisttech/wpry.svg)](https://github.com/typisttech/wpry/blob/main/LICENSE)

WPry reads WordPress plugin and theme headers without running PHP or
installing WordPress. Use the CLI to get JSON from a file, directory, or
ZIP. Use the [Go library](#library-usage) to read a stream or filesystem.

## CLI installation

On macOS or Linux, install WPry with Homebrew.

```sh
brew install typisttech/tap/wpry
```

To build the latest release with Go, run this command.

```sh
go install github.com/typisttech/wpry/cmd/wpry@latest
```

For Debian or Alpine, follow the [package installation instructions](https://broadcasts.cloudsmith.com/typisttech/oss).
[Cloudsmith](https://cloudsmith.com) hosts the packages.

## CLI usage

Pass one path to `wpry`. For example, run this command from a checkout of
this repository to inspect the [sample plugin](conformance/testdata/sample.zip).

```sh
wpry conformance/testdata/sample.zip
```

```json
{"file":"sample.php","plugin":{"name":"Sample","description":"Existing plugin","version":"2.3","author":"Tester"}}
```

The ZIP contains `sample/sample.php`. WPry reads the archive in place and
infers the [package root](GLOSSARY.md#language) from the file entries.
Here it selects `sample`, so the reported path is `sample.php`.
[Empty directories and skipped metadata](docs/adr/0002-match-wordpress-zip-header-selection.md#why-the-zip-listing-is-insufficient)
can cause WordPress to select a different root. A header alone cannot
tell you whether WordPress can install the package.

### Choose the input

| What you have | Command | Where WPry looks |
| --- | --- | --- |
| A plugin file | `wpry plugin.php` | The file you named |
| A theme stylesheet | `wpry style.css` | The file you named |
| An unpacked package | `wpry wp-content/plugins/sample` | The selected directory, one level only |
| A ZIP | `wpry sample.zip` | The top level or one shared enclosing directory |

To read a specific file, pass its path directly. For example, this
stylesheet has a different filename from the one WPry looks for in a directory.

```sh
wpry testdata/theme-child.css
```

```json
{"file":"theme-child.css","theme":{"name":"Child Theme","version":"1.0","template":"twentytwentyfour"}}
```

### Control file selection

WPry looks for PHP files and `style.css` without regard to case. It can
read hidden PHP files. If several plugins qualify, the first successful
worker wins. Use one worker to check files in directory listing order.

```sh
wpry -parallel 1 -timeout 10s ./package
```

A nonpositive worker count selects the default, `GOMAXPROCS`. The default timeout is one
minute. Even with one plugin worker, the CLI runs the plugin and theme
parsers concurrently. If both succeed, either result can win.

Scan directories you trust. A symbolic link can lead outside the directory.
ZIPs with duplicate entries can also produce a different header than
WordPress reads. See the [compatibility target](docs/wordpress-compatibility.md)
for the discovery rules WPry aims to match.

### Handle results in a script

Read one JSON object from standard output. Check the exit status before
using the result.

| Exit status | Meaning |
| --- | --- |
| `0` | A scan returned `file` and either `plugin` or `theme`. Empty header fields are absent. |
| `1` | The scan failed. Read the `error` field, for example `{"error":"no header found"}`. |
| `2` | The arguments were invalid. Check standard error for usage information. |

Run `wpry -h` for flags or `wpry -version` for build information.

## Library usage

Add the module to your Go project.

```sh
go get github.com/typisttech/wpry
```

Choose a parser by input and package type. Each link opens a runnable
example in the Go reference.

| Input | Plugin | Theme |
| --- | --- | --- |
| `io.Reader` | [`ParsePlugin`](https://pkg.go.dev/github.com/typisttech/wpry#example-ParsePlugin) | [`ParseTheme`](https://pkg.go.dev/github.com/typisttech/wpry#example-ParseTheme) |
| `fs.FS` | [`ParsePluginFS`](https://pkg.go.dev/github.com/typisttech/wpry#example-ParsePluginFS) | [`ParseThemeFS`](https://pkg.go.dev/github.com/typisttech/wpry#example-ParseThemeFS) |

The parsers read up to 8 KiB per file. Use `errors.Is(err, wpry.ErrNoHeader)`
to detect a missing header. See the [package documentation](https://pkg.go.dev/github.com/typisttech/wpry#section-documentation) for
text decoding and the [Go reference](https://pkg.go.dev/github.com/typisttech/wpry)
for all fields. Only the CLI opens ZIPs and selects their package root.

## Contribute

[Report a bug](https://github.com/typisttech/wpry/issues/new) with the
command, WPry version, expected result, and actual output. To reproduce
a difference with WordPress, [run the conformance suite](conformance/README.md).
For pull requests, see the [project checks](AGENTS.md#verify-changes).

## Credits and license

[Tang Rufus](https://x.com/TangRufus) maintains WPry at
[Typist Tech](https://typist.tech/) with help from
[contributors](https://github.com/typisttech/wpry/graphs/contributors).
WPry uses the [MIT license](LICENSE).

Tang is available for freelance and full-time PHP, Ruby, and Go work.
[Get in touch](https://typist.tech/contact/) or
[sponsor development](https://github.com/sponsors/tangrufus).

[![Follow @TangRufus on X](https://img.shields.io/badge/Follow-TangRufus-15202B?logo=x&logoColor=white)](https://x.com/tangrufus)
[![Follow @TangRufus.com on Bluesky](https://img.shields.io/badge/Bluesky-TangRufus.com-blue?logo=bluesky)](https://bsky.app/profile/tangrufus.com)
[![Sponsor @TangRufus via GitHub](https://img.shields.io/badge/Sponsor-TangRufus-EA4AAA?logo=githubsponsors)](https://github.com/sponsors/tangrufus)
[![Hire Typist Tech](https://img.shields.io/badge/Hire-Typist%20Tech-778899)](https://typist.tech/contact/)
