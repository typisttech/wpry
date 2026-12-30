package conformance_test

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const issues = "https://github.com/typisttech/wpry/issues/"

type archiveEntry struct {
	name string
	data string
}

type conformanceCase struct {
	name       string
	kind       string
	mode       string
	inputName  string
	entries    []archiveEntry
	data       string
	wordpress  oracleResult
	wpryPath   string
	difference *knownDifference
}

type headerField struct {
	key   string
	label string
	value string
}

type testHeader struct {
	data   string
	values map[string]string
}

func makeHeader(title, name, version string, fields ...headerField) testHeader {
	var input strings.Builder
	input.WriteString("/*\n" + title + " Name: " + name + "\nVersion: " + version + "\n")
	values := map[string]string{"name": name, "version": version}
	for _, field := range fields {
		input.WriteString(field.label + ": " + field.value + "\n")
		values[field.key] = field.value
	}
	input.WriteString("*/\n")
	return testHeader{input.String(), values}
}

func selected(root, file string, header testHeader) oracleResult {
	return oracleResult{HeaderResult: HeaderResult{Outcome: found, Headers: header.values}, Root: root, File: file}
}

func unsuccessful(root, outcome string) oracleResult {
	return oracleResult{HeaderResult: HeaderResult{Outcome: outcome, Headers: map[string]string{}}, Root: root}
}

func foundDifference(issue, file string, header testHeader) *knownDifference {
	return &knownDifference{issue: issues + issue, want: cliResult{
		HeaderResult: HeaderResult{Outcome: found, Headers: header.values}, File: file,
	}}
}

func missingDifference(issue string) *knownDifference {
	return &knownDifference{
		issue: issues + issue,
		want:  cliResult{HeaderResult: unsuccessful(".", missing).HeaderResult},
	}
}

func conformanceCases() []conformanceCase {
	cases := []conformanceCase{
		{
			name: "zip/malformed", kind: "plugin", mode: "zip", inputName: "input.zip", data: "This is not a ZIP.\n",
			wordpress: oracleResult{HeaderResult: unsuccessful(".", invalid).HeaderResult, Root: ".", Fallback: true},
		},
		{
			name: "zip/empty", kind: "plugin", mode: "zip", inputName: "input.zip",
			wordpress: unsuccessful(".", invalid),
			difference: &knownDifference{issue: issues + "278", want: cliResult{
				HeaderResult: unsuccessful(".", "error").HeaderResult,
				Error:        "reading directory: readdir /: no such file or directory",
			}},
		},
	}
	cases = append(cases, packageCases("plugin", "Plugin", "main.php", ".explicit.PHP")...)
	cases = append(cases, packageCases("theme", "Theme", "style.css", "different.CSS")...)
	return append(cases, discoveryCases()...)
}

func packageCases(kind, title, filename, standaloneName string) []conformanceCase {
	first := makeHeader(title, "First "+title, "1.0")
	second := makeHeader(title, "Second "+title, "2.0")
	wrapped := "wrapper/" + filename
	// WordPress reads wrapper/<filename> after extraction. WPry reports
	// <filename> relative to that same package root.
	inWrapper := selected("wrapper", filename, first)
	inFlat := selected(".", filename, first)
	cases := []conformanceCase{
		{
			name: "zip/flat", entries: []archiveEntry{{filename, first.data}},
			wordpress: inFlat, wpryPath: filename,
		},
		{
			name: "zip/implicit-wrapper", entries: []archiveEntry{{wrapped, first.data}},
			wordpress: inWrapper, wpryPath: filename,
		},
		{
			name: "zip/explicit-wrapper", entries: []archiveEntry{{"wrapper/", ""}, {wrapped, first.data}},
			wordpress: inWrapper, wpryPath: filename,
		},
		{
			name: "zip/empty-sibling", entries: []archiveEntry{{wrapped, first.data}, {"extra/", ""}},
			wordpress: unsuccessful(".", missing), difference: foundDifference("283", filename, first),
		},
		{
			name:      "zip/metadata-sibling",
			entries:   []archiveEntry{{wrapped, first.data}, {"__MACOSX/" + filename, second.data}},
			wordpress: inWrapper, difference: missingDifference("262"),
		},
		{
			name: "zip/metadata-only", entries: []archiveEntry{{"__MACOSX/" + filename, second.data}},
			wordpress: unsuccessful(".", invalid), difference: foundDifference("278", filename, second),
		},
		{
			name: "zip/loose-file", entries: []archiveEntry{{wrapped, first.data}, {"readme.txt", "Loose file\n"}},
			wordpress: unsuccessful(".", missing),
		},
		{
			name:      "zip/two-roots",
			entries:   []archiveEntry{{wrapped, first.data}, {"other/" + filename, second.data}},
			wordpress: unsuccessful(".", missing),
		},
		{
			name: "zip/descend-once", entries: []archiveEntry{{"wrapper/nested/" + filename, first.data}},
			wordpress: unsuccessful("wrapper", missing),
		},
		{
			name: "zip/no-header", entries: []archiveEntry{{wrapped, "no header here\n"}},
			wordpress: unsuccessful("wrapper", missing),
		},
		{
			name:       "zip/duplicate-first-then-second",
			entries:    []archiveEntry{{wrapped, first.data}, {wrapped, second.data}},
			wordpress:  duplicateSelection(filename, second),
			difference: foundDifference("285", filename, first),
		},
		{
			name:       "zip/duplicate-second-then-first",
			entries:    []archiveEntry{{wrapped, second.data}, {wrapped, first.data}},
			wordpress:  duplicateSelection(filename, first),
			difference: foundDifference("285", filename, second),
		},
		{
			name: "dir/nested-header", mode: "dir", entries: []archiveEntry{{wrapped, first.data}},
			wordpress: unsuccessful(".", missing),
		},
		{
			name: "file/explicit", mode: "file", inputName: standaloneName, data: first.data,
			wordpress: selected(".", standaloneName, first), wpryPath: standaloneName,
		},
		{
			name: "file/missing-name", mode: "file", inputName: standaloneName, data: "/*\nVersion: 1.0\n*/\n",
			wordpress: unsuccessful(".", missing),
		},
		{
			name: "file/header-beyond-8-kib", mode: "file", data: strings.Repeat("\n", 8<<10) + first.data,
			wordpress: unsuccessful(".", missing),
		},
	}
	for i := range cases {
		tc := &cases[i]
		tc.name = kind + "/" + tc.name
		tc.kind = kind
		if tc.mode == "" {
			tc.mode = "zip"
			tc.inputName = "input.zip"
		}
		if tc.inputName == "" {
			tc.inputName = "input"
		}
	}
	return cases
}

func duplicateSelection(filename string, header testHeader) oracleResult {
	result := selected("wrapper", filename, header)
	result.Fallback = true
	return result
}

func discoveryCases() []conformanceCase {
	shared := []headerField{
		{"description", "Description", "Description with punctuation."},
		{"requires_wp", "Requires at least", "6.0"},
		{"requires_php", "Requires PHP", "8.0"},
		{"author", "Author", "Test Author"},
		{"author_uri", "Author URI", "https://example.test/author"},
		{"text_domain", "Text Domain", "conformance-fixture"},
		{"domain_path", "Domain Path", "/languages"},
	}
	plugin := makeHeader("Plugin", "Directory Plugin", "3.4", append(append([]headerField{}, shared...),
		headerField{"uri", "Plugin URI", "https://example.test/plugin"},
		headerField{"network", "Network", "true"},
		headerField{"update_uri", "Update URI", "https://example.test/update"},
		headerField{"requires_plugins", "Requires Plugins", "example-plugin, other-plugin"},
	)...)
	laterPlugin := makeHeader("Plugin", "Later Plugin", "5.6")
	theme := makeHeader("Theme", "Directory Theme", "7.8", append(shared,
		headerField{"uri", "Theme URI", "https://example.test/theme"},
		headerField{"template", "Template", "parent-theme"},
		headerField{"tags", "Tags", "two-columns, block-patterns"},
	)...)
	upperTheme := makeHeader("Theme", "Uppercase Theme", "9.0")
	return []conformanceCase{
		{
			name: "plugin/dir/glob-order", kind: "plugin", mode: "dir", inputName: "input",
			entries:   []archiveEntry{{"z.php", laterPlugin.data}, {"a.php", "no header\n"}, {"b.php", plugin.data}},
			wordpress: selected(".", "b.php", plugin), wpryPath: "b.php",
		},
		{
			name: "plugin/dir/dotfile", kind: "plugin", mode: "dir", inputName: "input",
			entries: []archiveEntry{{".hidden.php", plugin.data}}, wordpress: unsuccessful(".", missing),
			difference: foundDifference("276", ".hidden.php", plugin),
		},
		{
			name: "plugin/dir/uppercase-extension", kind: "plugin", mode: "dir", inputName: "input",
			entries: []archiveEntry{{"uppercase.PHP", plugin.data}}, wordpress: unsuccessful(".", missing),
			difference: foundDifference("276", "uppercase.PHP", plugin),
		},
		{
			name: "theme/dir/stylesheet", kind: "theme", mode: "dir", inputName: "input",
			entries: []archiveEntry{{"style.css", theme.data}}, wordpress: selected(".", "style.css", theme),
			wpryPath: "style.css",
		},
		{
			name: "theme/dir/uppercase-only", kind: "theme", mode: "dir", inputName: "input",
			entries: []archiveEntry{{"STYLE.CSS", upperTheme.data}}, wordpress: unsuccessful(".", missing),
			difference: foundDifference("287", "STYLE.CSS", upperTheme),
		},
		{
			name:      "theme/zip/stylesheet-case-collision",
			kind:      "theme",
			mode:      "zip",
			inputName: "input.zip",
			entries:   []archiveEntry{{"wrapper/style.css", theme.data}, {"wrapper/STYLE.CSS", upperTheme.data}},
			wordpress: selected(
				"wrapper",
				"style.css",
				theme,
			),
			difference: foundDifference("287", "STYLE.CSS", upperTheme),
		},
	}
}

func (tc conformanceCase) createInput(t *testing.T) string {
	t.Helper()

	input := filepath.Join(t.TempDir(), tc.inputName)
	switch tc.mode {
	case "dir":
		if err := os.Mkdir(input, 0o700); err != nil {
			t.Fatalf("create directory input: %v", err)
		}
		for _, entry := range tc.entries {
			file := filepath.Join(input, filepath.FromSlash(entry.name))
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatalf("create parent directory for %s: %v", entry.name, err)
			}
			writeFixture(t, file, []byte(entry.data))
		}
	case "zip":
		if tc.data != "" {
			writeFixture(t, input, []byte(tc.data))
		} else {
			writeFixture(t, input, makeZip(t, tc.entries))
		}
	case "file":
		writeFixture(t, input, []byte(tc.data))
	default:
		t.Fatalf("unhandled fixture mode %q", tc.mode)
	}
	return input
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write input fixture %s: %v", path, err)
	}
}

func makeZip(t *testing.T, entries []archiveEntry) []byte {
	t.Helper()

	var data bytes.Buffer
	writer := zip.NewWriter(&data)
	for _, entry := range entries {
		destination, err := writer.Create(entry.name)
		if err != nil {
			t.Fatalf("create ZIP entry %q: %v", entry.name, err)
		}
		if _, err := io.WriteString(destination, entry.data); err != nil {
			t.Fatalf("write ZIP entry %q: %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close ZIP writer: %v", err)
	}
	return data.Bytes()
}
