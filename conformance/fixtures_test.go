//go:build conformance

package conformance

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type header map[string]string

type generatedHeader struct {
	values header
	data   string
}

func makeHeader(kind, label, order, version string) generatedHeader {
	values := header{}
	var data strings.Builder
	data.WriteString("/*\n")
	field := func(key, name, value string) {
		values[key] = value
		data.WriteString(name + ": " + value + "\n")
	}

	slug := strings.ToLower(order) + "-" + kind
	field("name", label+" Name", order+" "+kind)
	field("uri", label+" URI", "https://example.com/"+slug)
	field("version", "Version", version)
	field("description", "Description", "Description of "+slug)
	field("author", "Author", order+" Author")
	field("author_uri", "Author URI", "https://example.com/authors/"+slug)
	field("requires_wp", "Requires at least", "6.0")
	field("requires_php", "Requires PHP", "8.0")
	field("license", "License", "GPL-2.0-or-later")
	field("license_uri", "License URI", "https://www.gnu.org/licenses/gpl-2.0.html")
	field("text_domain", "Text Domain", slug)
	field("domain_path", "Domain Path", "/languages")
	if kind == "plugin" {
		field("update_uri", "Update URI", "https://example.com/updates/"+slug)
		field("requires_plugins", "Requires Plugins", "woocommerce, akismet")
		field("network", "Network", "true")
	} else {
		field("tested_up_to", "Tested up to", "6.5")
		field("tags", "Tags", "custom-background, custom-logo")
		field("template", "Template", "twentytwentyfive")
	}
	data.WriteString("*/\n")
	return generatedHeader{values, data.String()}
}

type fixture struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Filename string `json:"filename"`
	Expected header `json:"-"`
	Error    string `json:"-"`
	Path     string `json:"-"`
	PclZip   bool   `json:"-"`
	Known    header `json:"-"`
}

type entry struct {
	name string
	data string
}

func cases(t *testing.T, root, kind, label, mainFile, other string) []fixture {
	t.Helper()
	write := func(path, data string) {
		t.Helper()
		check(t, os.WriteFile(path, []byte(data), 0o600))
	}
	const (
		standalone = "custom.txt"
		zipName    = "input.zip"
		missing    = "missing"
		invalid    = "invalid"
	)
	first := makeHeader(kind, label, "First", "1.0")
	second := makeHeader(kind, label, "Second", "2.0")

	var tests []fixture
	add := func(f fixture) string {
		f.ID = kind + "-" + f.ID
		f.Kind = kind
		check(t, os.Mkdir(filepath.Join(root, f.ID), 0o700))
		tests = append(tests, f)
		return filepath.Join(root, f.ID, f.Filename)
	}

	write(add(fixture{ID: "file", Filename: standalone, Expected: first.values, Path: standalone}), first.data)
	write(add(fixture{ID: "missing", Filename: standalone, Error: missing}), "/* Version: 1 */")
	dir := add(fixture{ID: "dir", Filename: "package", Expected: first.values, Path: mainFile})
	check(t, os.Mkdir(dir, 0o700))
	write(filepath.Join(dir, mainFile), first.data)
	write(filepath.Join(dir, other), second.data)
	write(filepath.Join(dir, "index.php"), "")

	packageZIP := func(id, prefix string, expected header, path, failure string) {
		file := add(fixture{ID: id, Filename: zipName, Expected: expected, Path: path, Error: failure})
		archive(t, file, entry{prefix + mainFile, first.data}, entry{prefix + "index.php", ""})
	}
	packageZIP("flat", "", first.values, mainFile, "")
	packageZIP("wrapper", "pkg/", first.values, mainFile, "")
	packageZIP("nested", "pkg/sub/", nil, "", missing)

	// PclZip keeps the last entry. WPry currently reads the first (#285).
	duplicate := func(id string, a, b generatedHeader) {
		file := add(fixture{
			ID: id, Filename: zipName, Expected: b.values, Path: mainFile, PclZip: true, Known: a.values,
		})
		archive(t, file, entry{mainFile, a.data}, entry{mainFile, b.data}, entry{"index.php", ""})
	}
	duplicate("forward", first, second)
	duplicate("reverse", second, first)

	write(add(fixture{ID: "invalid", Filename: zipName, Error: invalid, PclZip: true}), "broken")

	existingZIP := func(filename string, f fixture) {
		data, err := fs.ReadFile(os.DirFS("testdata"), filename)
		check(t, err)
		f.Filename = zipName
		check(t, os.WriteFile(add(f), data, 0o600))
	}
	if kind == "plugin" {
		existingZIP("sample.zip", fixture{
			ID: "sample", Path: "sample.php",
			Expected: header{
				"name": "Sample", "version": "2.3",
				"description": "Existing plugin", "author": "Tester",
			},
		})
	}

	// The local file header and main.php are intact, but the central directory is missing.
	existingZIP("truncated.zip", fixture{ID: "truncated", Error: invalid, PclZip: true})
	return tests
}

func archive(t *testing.T, path string, entries ...entry) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := z.Create(e.name)
		check(t, err)
		_, err = io.WriteString(w, e.data)
		check(t, err)
	}
	check(t, z.Close())
	check(t, os.WriteFile(path, buf.Bytes(), 0o600))
}
