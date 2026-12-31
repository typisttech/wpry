package conformance

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
}

type entry struct {
	name    string
	data    string
	mode    fs.FileMode
	extra   []byte
	legacy  bool
	comment string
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

	write(add(fixture{ID: "bare-zero", Filename: standalone, Error: missing}), "<? "+label+" Name: 0")
	if kind == "plugin" {
		for _, tc := range []struct {
			id, data string
			want     header
		}{
			{"short-tag", "<? /* Plugin Name: Short */", header{"name": "Short"}},
			{"zero-name", "Plugin Name: 0", nil},
			{"zero-fields", "Plugin Name: Zero\nVersion:0\nAuthor: 0", header{"name": "Zero", "author": "0"}},
			{"whitespace", "Plugin Name:\x00\vTrim\v\x00\nAuthor: \u00a0Name\u00a0\nDescription:\fValue\f */", header{"name": "Trim", "author": "\u00a0Name\u00a0", "description": "\fValue"}},
		} {
			f := fixture{ID: tc.id, Filename: standalone, Expected: tc.want, Path: standalone}
			if tc.want == nil {
				f.Path = ""
				f.Error = missing
			}
			write(add(f), tc.data)
		}
	}
	dir := add(fixture{ID: "dir", Filename: "package", Expected: first.values, Path: mainFile})
	check(t, os.Mkdir(dir, 0o700))
	write(filepath.Join(dir, mainFile), first.data)
	write(filepath.Join(dir, other), second.data)
	write(filepath.Join(dir, "index.php"), "")

	packageZIP := func(id, prefix string, expected header, path, failure string) {
		file := add(fixture{ID: id, Filename: zipName, Expected: expected, Path: path, Error: failure})
		archive(t, file, entry{name: prefix + mainFile, data: first.data}, entry{name: prefix + "index.php", data: ""})
	}
	packageZIP("flat", "", first.values, mainFile, "")
	packageZIP("wrapper", "pkg/", first.values, mainFile, "")
	packageZIP("nested", "pkg/sub/", nil, "", missing)

	// PclZip keeps the last entry.
	duplicate := func(id string, a, b generatedHeader) {
		file := add(fixture{
			ID: id, Filename: zipName, Expected: b.values, Path: mainFile, PclZip: true,
		})
		archive(
			t,
			file,
			entry{name: mainFile, data: a.data},
			entry{name: mainFile, data: b.data},
			entry{name: "index.php", data: ""},
		)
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
	zipCases(t, add, mainFile, first, second)
	return tests
}

func archive(t *testing.T, path string, entries ...entry) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Extra: e.extra, NonUTF8: e.legacy, Comment: e.comment}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := z.CreateHeader(h)
		check(t, err)
		_, err = io.WriteString(w, e.data)
		check(t, err)
	}
	check(t, z.Close())
	check(t, os.WriteFile(path, buf.Bytes(), 0o600))
}

func zipCases(t *testing.T, add func(fixture) string, main string, first, second generatedHeader) {
	t.Helper()
	file := entry{name: "example/" + main, data: first.data}
	asset := entry{name: "example/asset"}
	index := entry{name: "example/index.php"}
	alias := entry{name: "extra/../" + file.name, data: second.data}
	run := func(id string, pcl bool, want header, failure string, entries ...entry) string {
		t.Helper()
		f := fixture{ID: id, Filename: "input.zip", Expected: want, Error: failure, PclZip: pcl}
		if want != nil {
			f.Path = main
		}
		path := add(f)
		archive(t, path, entries...)
		return path
	}
	const missing = "missing"
	const invalid = "invalid"
	// Keep each raw header mutation on the first entry.
	rewrite := func(path string, edit func([]byte) []byte) {
		t.Helper()
		root, err := os.OpenRoot(filepath.Dir(path))
		check(t, err)
		defer root.Close()
		data, err := root.ReadFile(filepath.Base(path))
		check(t, err)
		check(t, root.WriteFile(filepath.Base(path), edit(data), 0o600))
	}
	patch := func(path string, edit func([]byte)) {
		t.Helper()
		rewrite(path, func(data []byte) []byte { edit(data); return data })
	}
	patch(run("normalized-time", false, first.values, "", asset, file, index, alias), func(data []byte) {
		// DOS stores seconds in two-second units. Both values mean one minute.
		data[10] = 30
		data[bytes.Index(data, []byte("PK\x01\x02"))+12] = 32
	})
	prefix := func(data []byte) []byte { return append([]byte("prefix"), data...) }
	rewrite(run("prefix", true, nil, invalid, file, index, asset, alias), prefix)
	rewrite(run("duplicate-prefix", true, nil, invalid, file, index, asset, asset, alias), prefix)
	rewrite(run("duplicate-zip64", true, nil, invalid, file, index, asset, asset, alias), zip64Directory)
	for _, header := range []string{"local", "central"} {
		padded := entry{name: asset.name, extra: []byte("XX\x01\x00x")}
		patch(run("bad-extra-"+header, true, second.values, "", padded, file, index, alias), func(data []byte) {
			pos := bytes.Index(data, []byte("XX\x01\x00x"))
			if header == "central" {
				pos = bytes.LastIndex(data, []byte("XX\x01\x00x"))
			}
			data[pos+2] = 5
		})
	}
	forceUTF8 := func(data []byte) {
		data[7] |= 8
		data[bytes.Index(data, []byte("PK\x01\x02"))+9] |= 8
	}
	patch(
		run(
			"invalid-comment",
			true,
			second.values,
			"",
			entry{name: "example/café", comment: "\x82"},
			file,
			index,
			alias,
		),
		forceUTF8,
	)
	patch(run("overlong", false, first.values, "", entry{name: "example/\xc0\x80"}, file, index, alias), forceUTF8)
	for id, offset := range map[string]int{"local-time": 10, "local-version": 4, "local-method": 8, "local-crc": 14, "local-size": 18} {
		patch(run(id, true, second.values, "", asset, file, index, alias), func(data []byte) { data[offset]++ })
	}
	// A writer can reserve ZIP64 sizes locally even for a small entry.
	padded := entry{name: "example/", extra: append([]byte("XX\x10\x00"), make([]byte, 16)...)}
	patch(run("local-zip64", false, first.values, "", padded, file, index, alias), func(data []byte) {
		binary.LittleEndian.PutUint64(data[18:], ^uint64(0))
		binary.LittleEndian.PutUint16(data[38:], 1)
	})
	legacy := entry{name: "example/caf\x82", extra: []byte("XX\x01\x00x")}
	patch(run("local-cp437", true, second.values, "", legacy, file, index, alias), func(data []byte) {
		// Spend one byte of local padding on the UTF-8 spelling.
		binary.LittleEndian.PutUint16(data[26:], 13)
		binary.LittleEndian.PutUint16(data[28:], 4)
		copy(data[30:], "example/caféXX\x00\x00")
	})
	run(
		"ascii-override",
		false,
		first.values,
		"",
		entry{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19other/")},
		entry{name: "other/" + main, data: first.data},
		entry{name: "other/index.php"},
	)
	run(
		"nul-override",
		false,
		first.values,
		"",
		entry{name: "example/", extra: []byte("up\x0c\x00\x01\x9a\xb0\x0d\x19caf\x00é/")},
		file,
		index,
		alias,
	)
	run(
		"cp437-glyphs",
		true,
		second.values,
		"",
		file,
		index,
		entry{name: "example/caf\x82\x7f\t\n\r"},
		entry{name: "example/café⌂○◙♪"},
		alias,
	)
	run("pcl-nul", true, nil, invalid, file, index, entry{name: "example/a\x00b"}, asset, asset)
	for _, tc := range []struct {
		id      string
		entries []entry
	}{
		{"bad-local", []entry{file, index, asset}},
		{"bad-local-after-duplicate", []entry{file, index, asset, asset, {name: "example/bad"}}},
	} {
		patch(run(tc.id, true, nil, invalid, tc.entries...), func(data []byte) {
			data[bytes.LastIndex(data, []byte("PK\x03\x04"))] = 'X'
		})
	}
	patch(
		run("local-utf8", true, second.values, "", entry{name: "example/caf\x82.txt"}, file, index, alias),
		func(data []byte) { data[7] |= 8 },
	)
	patch(run("local-name", true, second.values, "", asset, file, index, alias), func(data []byte) { data[30] = 'x' })
	unicodeDir := entry{name: "cafe/", extra: []byte("up\x0b\x00\x01\xcf\x7f\x2b\x64café/")}
	cafe := entry{name: "café/" + main, data: first.data}
	cafeIndex := entry{name: "café/index.php"}
	patch(run("local-unicode", false, first.values, "", unicodeDir, cafe, cafeIndex), func(data []byte) {
		// Give the local name one byte of the extra field and pad the remainder.
		binary.LittleEndian.PutUint16(data[26:], 6)
		binary.LittleEndian.PutUint16(data[28:], 14)
		copy(data[30:], "café/")
		clear(data[36:50])
		binary.LittleEndian.PutUint16(data[38:], 10)
	})
	run("unicode", false, first.values, "", unicodeDir, cafe, cafeIndex)
	run(
		"flagged-control",
		true,
		nil,
		missing,
		entry{name: "caf\x01/"},
		entry{name: "caf☺/" + main, data: first.data},
		entry{name: "caf☺/index.php"},
	)
	run(
		"cp437-symbol",
		false,
		first.values,
		"",
		entry{name: "caf\x01/", legacy: true},
		entry{name: "caf☺/" + main, data: first.data},
		entry{name: "caf☺/index.php"},
	)
	run(
		"bad-checksum",
		false,
		first.values,
		"",
		entry{name: "example/", extra: []byte("up\x0b\x00\x01\x00\x00\x00\x00café/")},
		file,
		index,
		alias,
	)
	patch(
		run(
			"unicode-conflict",
			true,
			second.values,
			"",
			entry{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19café/")},
			file,
			index,
			alias,
		),
		func(data []byte) { data[38] = 'x' },
	)
	run(
		"directory-mode",
		false,
		first.values,
		"",
		entry{name: file.name, data: first.data, mode: fs.ModeDir | 0o755},
		index,
	)
	run("pcl-dot", true, first.values, "", file, index, asset, asset, entry{name: "extra/../"}, entry{name: "./"})
	run("unrelated-conflict", false, nil, invalid, file, index, asset, entry{name: "example/asset/nested/icon"})
	run(
		"decoded-collision",
		true,
		second.values,
		"",
		file,
		index,
		entry{name: "example/caf\x82"},
		entry{name: "example/café"},
		alias,
	)
	run(
		"raw-root",
		true,
		first.values,
		"",
		entry{name: "caf\x82/" + main, data: first.data},
		entry{name: "caf\x82/index.php"},
		entry{name: "caf\x82/asset"},
		entry{name: "caf\x82/asset"},
	)
	if main == "main.php" {
		archive(
			t,
			add(
				fixture{
					ID:       "raw-candidate",
					Filename: "input.zip",
					Expected: first.values,
					Path:     "caf\x82.php",
					PclZip:   true,
				},
			),
			entry{name: "example/caf\x82.php", data: first.data},
			asset,
			asset,
		)
	}
	run("empty", false, nil, invalid)
	run("empty-dir", false, nil, missing, entry{name: "empty/"})
	run("metadata", false, nil, invalid, entry{name: "__MACOSX/file"})
	run("empty-name", false, nil, invalid, file, index, entry{})
	run("nul", false, nil, missing, file, index, entry{name: "other\x00file"})
	run("conflict", false, nil, invalid, file, index, entry{name: file.name + "/child"})
	run("dos-conflict", true, nil, invalid, file, index, entry{name: file.name, mode: fs.ModeDir})
	run("mixed-write", false, nil, invalid, file, index, entry{name: `example\/file`})
	run(
		"skipped",
		false,
		first.values,
		"",
		file,
		index,
		alias,
		entry{name: "C:/bad"},
		entry{name: `\\server\bad`},
		entry{name: "__MACOSX/file"},
	)
	run(
		"directories",
		false,
		first.values,
		"",
		file,
		index,
		entry{name: "./"},
		entry{name: "example/./"},
		entry{name: "example/foo/../"},
		entry{name: `example\/`},
	)
	run("sibling", false, nil, missing, file, index, entry{name: "extra/../"})
	run("duplicate-dir", true, second.values, "", file, index, alias, entry{name: "example/"}, entry{name: "example/"})
	run(
		"reduced",
		true,
		first.values,
		"",
		file,
		index,
		asset,
		asset,
		entry{name: "./__MACOSX/file"},
		entry{name: "/../" + file.name, data: second.data},
		entry{name: "../" + file.name, data: second.data},
	)
	for id, prefix := range map[string]string{"slash": "/example/", "dots": "./example/", "internal": "example/./", "repeated": "example//"} {
		other := entry{name: prefix + main, data: second.data}
		run(id+"-first", false, first.values, "", other, index, file)
		run(id+"-last", false, second.values, "", file, index, other)
	}
	for id, payload := range map[string]string{"target": "assets/target.txt", "missing": "missing.txt", "outside": "../outside.txt", "header": first.data} {
		link := entry{name: file.name, mode: fs.ModeSymlink | 0o777, data: payload}
		decoy := entry{name: "example/assets/target.txt", data: second.data}
		var want header
		failure := missing
		if id == "header" {
			want = first.values
			failure = ""
		}
		run("link-"+id, false, want, failure, link, index, decoy)
		run("link-pcl-"+id, true, want, failure, link, index, decoy, asset, asset)
	}
}

// zip64Directory replaces the ordinary directory offsets with ZIP64
// sentinels and stores the original values in the ZIP64 end record.
func zip64Directory(data []byte) []byte {
	le := binary.LittleEndian
	pos := len(data) - 22
	end := data[pos:]
	records := make([]byte, 76)
	copy(records, "PK\x06\x06")
	le.PutUint64(records[4:], 44)
	le.PutUint16(records[12:], 45)
	le.PutUint16(records[14:], 45)
	le.PutUint64(records[24:], uint64(le.Uint16(end[8:])))
	le.PutUint64(records[32:], uint64(le.Uint16(end[10:])))
	le.PutUint64(records[40:], uint64(le.Uint32(end[12:])))
	le.PutUint64(records[48:], uint64(le.Uint32(end[16:])))
	copy(records[56:], "PK\x06\x07")
	le.PutUint64(records[64:], uint64(len(data))-22)
	le.PutUint32(records[72:], 1)
	for i := 8; i < 20; i++ {
		end[i] = 0xff
	}
	return slices.Concat(data[:pos], records, end)
}
