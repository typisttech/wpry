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
	"strconv"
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

type outcome struct {
	Result header `json:"result"`
	Error  string `json:"error"`
	PclZip bool   `json:"pcl_zip"`
}

type fixture struct {
	ID       string             `json:"id"`
	Kind     string             `json:"kind"`
	Filename string             `json:"filename"`
	Expected header             `json:"-"`
	Error    string             `json:"-"`
	Path     string             `json:"-"`
	PclZip   bool               `json:"-"`
	Libzip   map[string]outcome `json:"-"`
}

type entry struct {
	name    string
	data    string
	mode    fs.FileMode
	extra   []byte
	legacy  bool
	comment string
	store   bool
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
		f.Libzip = libzipOutcomes(f.ID, first.values, second.values)
		f.ID = kind + "-" + f.ID
		f.Kind = kind
		check(t, os.Mkdir(filepath.Join(root, f.ID), 0o700))
		tests = append(tests, f)
		return filepath.Join(root, f.ID, f.Filename)
	}

	write(add(fixture{ID: "file", Filename: standalone, Expected: first.values, Path: standalone}), first.data)
	write(add(fixture{ID: "missing", Filename: standalone, Error: missing}), "/* Version: 1 */")

	write(add(fixture{ID: "bare-zero", Filename: standalone, Error: missing}), "<? "+label+" Name: 0")
	labels := fixture{
		ID: "ascii-labels", Filename: standalone, Path: standalone,
		Expected: header{"name": "Café ſ K", "version": "3", "description": "\u65e5\u672c\u8a9e"},
	}
	write(add(labels), "<?PhP /* "+strings.ToUpper(label)+" nAmE: Café ſ K\n"+
		"Verſion: 2\nvErSiOn: 3\nVersion: 4\nLicenſe: Example\nNetworK: true\n"+
		"Deſcription: wrong\ndEsCrIpTiOn: \u65e5\u672c\u8a9e")
	if kind == "plugin" {
		for _, tc := range []struct {
			id, data string
			want     header
		}{
			{"short-tag", "<? /* Plugin Name: Short */", header{"name": "Short"}},
			{"zero-name", "Plugin Name: 0", nil},
			{"zero-fields", "Plugin Name: Zero\nVersion:0\nVersion: 4\nAuthor: 0", header{"name": "Zero", "author": "0"}},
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
		countOnlyZIP64(
			t,
			add(fixture{ID: "zip64-count", Filename: zipName, Expected: first.values, Path: mainFile}),
			first.data,
		)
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
		if e.store {
			h.Method = zip.Store
		}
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

// WPry always follows the 1.11.3 expectation. Only the WordPress
// comparison varies with the installed libzip version.
func libzipOutcomes(id string, first, second header) map[string]outcome {
	switch id {
	case "descriptor-crc",
		"descriptor-size",
		"comment-override",
		"normalized-time",
		"ascii-override",
		"zip64-disk-count",
		"zip64-size":
		return map[string]outcome{"1.9.2": {Result: first}}
	case "matching-unicode-control":
		return map[string]outcome{"1.9.2": {Result: second, PclZip: true}}
	case "flagged-control":
		return map[string]outcome{"1.9.2": {Error: "missing", PclZip: true}}
	case "nul-override":
		return map[string]outcome{
			"1.9.2":  {Result: first},
			"1.12.1": {Result: second, PclZip: true},
		}
	case "overlong":
		return map[string]outcome{"1.12.1": {Result: second, PclZip: true}}
	case "partial-zip64":
		return map[string]outcome{"1.12.1": {Result: first}}
	case "nul", "nul-cp437", "zip64-count":
		return map[string]outcome{"1.12.1": {Error: "invalid", PclZip: true}}
	default:
		return nil
	}
}

func zipCases(t *testing.T, add func(fixture) string, main string, first, second generatedHeader) {
	t.Helper()
	file := entry{name: "example/" + main, data: first.data}
	asset := entry{name: "example/asset"}
	index := entry{name: "example/index.php"}
	alias := entry{name: "extra/../" + file.name, data: second.data}
	wantFirst := outcome{Result: first.values}
	wantSecond := outcome{Result: second.values}
	missing := outcome{Error: "missing"}
	invalid := outcome{Error: "invalid"}
	retryFirst := outcome{PclZip: true, Result: first.values}
	retrySecond := outcome{PclZip: true, Result: second.values}
	retryMissing := outcome{PclZip: true, Error: "missing"}
	retryInvalid := outcome{PclZip: true, Error: "invalid"}

	addZIP := func(id string, want outcome, entries ...entry) string {
		t.Helper()
		f := fixture{ID: id, Filename: "input.zip", Expected: want.Result, Error: want.Error, PclZip: want.PclZip}
		if want.Result != nil {
			f.Path = main
		}
		path := add(f)
		archive(t, path, entries...)
		return path
	}

	// Patch the generated ZIP without recomputing checksums.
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
	// Only the asset metadata changes. A retry lets the alias overwrite the header.
	control := entry{name: asset.name, data: "x", comment: "hi"}
	addZIP("asset-control", wantFirst, control, file, index, alias)
	patch(addZIP("descriptor-size", retrySecond, control, file, index, alias), func(data []byte) {
		data[bytes.Index(data, []byte("PK\x07\x08"))+8] ^= 2
	})
	// Info-ZIP Unicode Comment v1, CRC32 of "hi", replacement "bye".
	control.extra = []byte("uc\x08\x00\x01\xac\x2a\x93\xd8bye")
	addZIP("comment-override", retrySecond, control, file, index, alias)
	control.extra[5] ^= 1
	addZIP("comment-bad-crc", wantFirst, control, file, index, alias)

	// Only the descriptor changes. The selected payload still matches the central CRC.
	patch(addZIP("descriptor-crc", retrySecond, file, index, alias), func(data []byte) {
		data[bytes.LastIndex(data, []byte("PK\x07\x08"))+4] ^= 1
	})
	patch(addZIP("descriptor-zero-crc", wantFirst, file, index, alias), func(data []byte) {
		offset := bytes.Index(data, []byte("PK\x07\x08")) + 4
		clear(data[offset : offset+4])
	})
	rewrite(addZIP("zip64-size", retrySecond, asset, file, index, alias), func(data []byte) []byte {
		// The ordinary size incorrectly includes the ZIP64 end record and
		// locator, so the directory appears to end at the ordinary record.
		end := slices.Clone(data[len(data)-22:])
		le := binary.LittleEndian
		le.PutUint32(end[12:], le.Uint32(end[12:])+76)
		data = zip64Directory(data)
		copy(data[len(data)-22:], end)
		return data
	})
	rewrite(addZIP("zip64-disk-count", retrySecond, asset, file, index, alias), func(data []byte) []byte {
		data = zip64Directory(data)
		end := data[len(data)-22:]
		wide := data[len(data)-98:]
		// Only the directory size uses the ZIP64 sentinel. The ordinary
		// per-disk count disagrees with the four entries in the wide record.
		binary.LittleEndian.PutUint16(end[8:], 1)
		copy(end[10:12], wide[32:34])
		copy(end[16:], wide[48:52])
		return data
	})
	patch(addZIP("disk-count", retrySecond, asset, file, index, alias), func(data []byte) {
		binary.LittleEndian.PutUint16(data[len(data)-14:], 1)
	})
	patch(addZIP("matching-time", wantFirst, asset, file, index, alias), func(data []byte) {
		data[10] = 32
		data[bytes.Index(data, []byte("PK\x01\x02"))+12] = 32
	})
	patch(addZIP("normalized-time", retrySecond, asset, file, index, alias), func(data []byte) {
		// DOS stores seconds in two-second units. Both values mean one minute.
		data[10] = 30
		data[bytes.Index(data, []byte("PK\x01\x02"))+12] = 32
	})
	rewrite(
		addZIP("trailing-data", retrySecond, asset, file, index, alias),
		func(data []byte) []byte { return append(data, 'x') },
	)
	marker := entry{name: asset.name, comment: strings.Repeat("!", 22)}
	rewrite(
		addZIP("first-directory", retryFirst, file, index, alias, index, alias, marker),
		embeddedDirectory(0),
	)
	rewrite(
		addZIP("second-directory", retrySecond, file, index, alias, index, file, marker),
		embeddedDirectory(2),
	)
	prefix := func(data []byte) []byte { return append([]byte("prefix"), data...) }
	rewrite(addZIP("prefix", retryInvalid, file, index, asset, alias), prefix)
	rewrite(addZIP("duplicate-prefix", retryInvalid, file, index, asset, asset, alias), prefix)
	rewrite(addZIP("duplicate-zip64", retryInvalid, file, index, asset, asset, alias), zip64Directory)
	for _, header := range []string{"local", "central"} {
		padded := entry{name: asset.name, extra: []byte("XX\x01\x00x")}
		patch(addZIP("bad-extra-"+header, retrySecond, padded, file, index, alias), func(data []byte) {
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
		addZIP("invalid-comment", retrySecond,
			entry{name: "example/café", comment: "\x82"},
			file, index, alias,
		),
		forceUTF8,
	)
	patch(addZIP("overlong", wantFirst, entry{name: "example/\xc0\x80"}, file, index, alias), forceUTF8)
	for id, offset := range map[string]int{"local-time": 10, "local-version": 4, "local-method": 8, "local-crc": 14, "local-size": 18} {
		patch(addZIP(id, retrySecond, asset, file, index, alias), func(data []byte) { data[offset]++ })
	}
	// A writer can reserve ZIP64 sizes locally even for a small entry.
	padded := entry{name: "example/", extra: append([]byte("XX\x10\x00"), make([]byte, 16)...)}
	patch(addZIP("local-zip64", wantFirst, padded, file, index, alias), func(data []byte) {
		binary.LittleEndian.PutUint64(data[18:], ^uint64(0))
		binary.LittleEndian.PutUint16(data[38:], 1)
	})
	patch(addZIP("partial-zip64", retrySecond, padded, file, index, alias), func(data []byte) {
		binary.LittleEndian.PutUint32(data[22:], ^uint32(0))
		binary.LittleEndian.PutUint16(data[38:], 1)
	})
	// PclZip reads the 32-bit local offset even when ZIP64 supplies a
	// replacement. Duplicate assets force it to read this entry.
	offsetField := entry{name: asset.name, extra: append([]byte("XX\x08\x00"), make([]byte, 8)...)}
	zip64Offset := func(id string, offset uint64) {
		patch(addZIP(id, retryInvalid, offsetField, file, index, asset), func(data []byte) {
			central := data[binary.LittleEndian.Uint32(data[len(data)-6:]):]
			binary.LittleEndian.PutUint32(central[42:], ^uint32(0))
			extra := central[46+len(asset.name):]
			binary.LittleEndian.PutUint16(extra, 1)
			binary.LittleEndian.PutUint64(extra[4:], offset)
		})
	}
	zip64Offset("pcl-zip64-offset", 0)
	zip64Offset("overflow-zip64-offset", ^uint64(0))
	legacy := entry{name: "example/caf\x82", extra: []byte("XX\x01\x00x")}
	patch(addZIP("local-cp437", retrySecond, legacy, file, index, alias), func(data []byte) {
		// Spend one byte of local padding on the UTF-8 spelling.
		binary.LittleEndian.PutUint16(data[26:], 13)
		binary.LittleEndian.PutUint16(data[28:], 4)
		copy(data[30:], "example/caféXX\x00\x00")
	})
	addZIP("ascii-override", retryMissing,
		entry{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19other/")},
		entry{name: "other/" + main, data: first.data},
		entry{name: "other/index.php"},
	)
	addZIP("nul-override", missing,
		entry{name: "example/", extra: []byte("up\x0c\x00\x01\x9a\xb0\x0d\x19caf\x00é/")},
		file, index, alias,
	)
	addZIP("matching-unicode-control", wantFirst,
		file, index,
		entry{name: "example/\x01", legacy: true, extra: []byte("up\x0e\x00\x01\xf1\xa8\xc6\xb5example/\x01")},
		entry{name: "example/☺"}, alias,
	)
	addZIP("cp437-glyphs", retrySecond,
		file,
		index,
		entry{name: "example/caf\x82\x7f\t\n\r"},
		entry{name: "example/café⌂○◙♪"},
		alias,
	)
	addZIP("pcl-nul", retryInvalid, file, index, entry{name: "example/a\x00b"}, asset, asset)
	for _, tc := range []struct {
		id      string
		entries []entry
	}{
		{"bad-local", []entry{file, index, asset}},
		{"bad-local-after-duplicate", []entry{file, index, asset, asset, {name: "example/bad"}}},
	} {
		patch(addZIP(tc.id, retryInvalid, tc.entries...), func(data []byte) {
			data[bytes.LastIndex(data, []byte("PK\x03\x04"))] = 'X'
		})
	}
	patch(
		addZIP("local-utf8", retrySecond, entry{name: "example/caf\x82.txt"}, file, index, alias),
		func(data []byte) { data[7] |= 8 },
	)
	patch(addZIP("local-name", retrySecond, asset, file, index, alias), func(data []byte) { data[30] = 'x' })
	unicodeDir := entry{name: "cafe/", extra: []byte("up\x0b\x00\x01\xcf\x7f\x2b\x64café/")}
	cafe := entry{name: "café/" + main, data: first.data}
	cafeIndex := entry{name: "café/index.php"}
	patch(addZIP("local-unicode", wantFirst, unicodeDir, cafe, cafeIndex), func(data []byte) {
		// Give the local name one byte of the extra field and pad the remainder.
		binary.LittleEndian.PutUint16(data[26:], 6)
		binary.LittleEndian.PutUint16(data[28:], 14)
		copy(data[30:], "café/")
		clear(data[36:50])
		binary.LittleEndian.PutUint16(data[38:], 10)
	})
	addZIP("unicode", wantFirst, unicodeDir, cafe, cafeIndex)
	addZIP("cp437-root", wantFirst, entry{name: "caf\x82/"}, cafe, cafeIndex)
	addZIP("flagged-control", missing,
		entry{name: "caf\x01/"},
		entry{name: "caf☺/" + main, data: first.data},
		entry{name: "caf☺/index.php"},
	)
	addZIP("cp437-symbol", wantFirst,
		entry{name: "caf\x01/", legacy: true},
		entry{name: "caf☺/" + main, data: first.data},
		entry{name: "caf☺/index.php"},
	)
	addZIP("bad-checksum", wantFirst,
		entry{name: "example/", extra: []byte("up\x0b\x00\x01\x00\x00\x00\x00café/")},
		file, index, alias,
	)
	patch(
		addZIP("unicode-conflict", retrySecond,
			entry{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19café/")},
			file, index, alias,
		),
		func(data []byte) { data[38] = 'x' },
	)
	addZIP("directory-mode", wantFirst,
		entry{name: file.name, data: first.data, mode: fs.ModeDir | 0o755},
		index,
	)
	addZIP("pcl-dot", retryFirst, file, index, asset, asset, entry{name: "extra/../"}, entry{name: "./"})
	addZIP("unrelated-conflict", invalid, file, index, asset, entry{name: "example/asset/nested/icon"})
	addZIP("decoded-collision", retrySecond,
		file,
		index,
		entry{name: "example/caf\x82"},
		entry{name: "example/café"},
		alias,
	)
	addZIP("raw-root", retryFirst,
		entry{name: "caf\x82/" + main, data: first.data},
		entry{name: "caf\x82/index.php"},
		entry{name: "caf\x82/asset"},
		entry{name: "caf\x82/asset"},
	)
	extractFailed := outcome{Error: "extract_failed_ziparchive"}
	zeroCRC := func(data []byte) {
		descriptor := bytes.Index(data, []byte("PK\x07\x08")) + 4
		central := bytes.Index(data, []byte("PK\x01\x02")) + 16
		clear(data[descriptor : descriptor+4])
		clear(data[central : central+4])
	}
	patch(addZIP("central-zero-crc", extractFailed, file, index), zeroCRC)

	// Stored entries can deliver their last byte without reporting EOF.
	full := entry{name: file.name, store: true, data: first.data + strings.Repeat(" ", 8192-len(first.data))}
	damage := func(data []byte) {
		data[bytes.Index(data, []byte("Version: 1.0"))+len("Version: ")] = '9'
	}
	patch(addZIP("checksum-limit", extractFailed, full, index), damage)
	patch(addZIP("checksum-limit-zero", extractFailed, full, index), zeroCRC)

	// A stored entry makes the version editable without changing the CRC.
	last := entry{name: "./" + file.name, data: second.data, store: true}
	patch(addZIP("checksum", extractFailed, file, index, last), func(data []byte) {
		data[bytes.Index(data, []byte("Version: 2.0"))+len("Version: ")] = '9'
	})

	if main == "main.php" {
		// With one worker, the corrupt candidate precedes a valid plugin.
		full.data = full.data[:8191]
		later := entry{name: "example/z.php", data: second.data}
		patch(addZIP("checksum-before-valid", extractFailed, full, later), damage)
		patch(addZIP("deflate-before-valid", extractFailed, file, later), func(data []byte) {
			// The first local header has no extra fields. Set the reserved DEFLATE block type.
			data[30+len(file.name)] = 0x07
		})

		archive(t, add(fixture{ID: "nul-cp437", Filename: "input.zip", Expected: first.values, Path: " é.php"}),
			entry{name: "example/\x00\x82.php", data: first.data, legacy: true}, index)
		raw := fixture{
			ID: "raw-candidate", Filename: "input.zip", Expected: first.values,
			Path: "caf\x82.php", PclZip: true,
		}
		archive(t, add(raw), entry{name: "example/" + raw.Path, data: first.data}, asset, asset)
	}
	addZIP("empty", invalid)
	addZIP("empty-dir", missing, entry{name: "empty/"})
	addZIP("metadata", invalid, entry{name: "__MACOSX/file"})
	addZIP("empty-name", invalid, file, index, entry{})
	addZIP("nul", missing, file, index, entry{name: "other\x00file"})
	addZIP("conflict", invalid, file, index, entry{name: file.name + "/child"})
	// A DOS directory flag matters only on fallback. A directory can
	// conflict with a file or keep WordPress at the top level.
	dir := entry{name: file.name, mode: fs.ModeDir}
	addZIP("dos-conflict", retryInvalid, file, index, dir)
	addZIP("dos-conflict-first", retryInvalid, dir, index, file)
	sibling := entry{name: "__MACOSX", mode: fs.ModeDir}
	addZIP("dos-sibling-first", retryMissing, sibling, asset, asset, file, index)
	addZIP("dos-sibling-last", retryMissing, file, index, asset, asset, sibling)
	addZIP("mixed-write", invalid, file, index, entry{name: `example\/file`})
	addZIP("skipped", wantFirst,
		file, index, alias,
		entry{name: "C:/bad"},
		entry{name: `\\server\bad`},
		entry{name: "__MACOSX/file"},
	)
	addZIP("directories", wantFirst,
		file,
		index,
		entry{name: "./"},
		entry{name: "example/./"},
		entry{name: "example/foo/../"},
		entry{name: `example\/`},
	)
	addZIP("sibling", missing, file, index, entry{name: "extra/../"})
	addZIP("duplicate-dir", retrySecond, file, index, alias, entry{name: "example/"}, entry{name: "example/"})
	addZIP("reduced", retryFirst,
		file, index, asset, asset,
		entry{name: "./__MACOSX/file"},
		entry{name: "/../" + file.name, data: second.data},
		entry{name: "../" + file.name, data: second.data},
	)
	for id, prefix := range map[string]string{"slash": "/example/", "dots": "./example/", "internal": "example/./", "repeated": "example//"} {
		other := entry{name: prefix + main, data: second.data}
		addZIP(id+"-first", wantFirst, other, index, file)
		addZIP(id+"-last", wantSecond, file, index, other)
	}
	for id, payload := range map[string]string{"target": "assets/target.txt", "missing": "missing.txt", "outside": "../outside.txt", "header": first.data} {
		link := entry{name: file.name, mode: fs.ModeSymlink | 0o777, data: payload}
		decoy := entry{name: "example/assets/target.txt", data: second.data}
		want := missing
		if id == "header" {
			want = wantFirst
		}
		addZIP("link-"+id, want, link, index, decoy)
		want.PclZip = true
		addZIP("link-pcl-"+id, want, link, index, decoy, asset, asset)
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

// With trailing data PclZip finds the end record in the asset's
// comment first. It names two entries starting at the given index.
func embeddedDirectory(start int) func([]byte) []byte {
	return func(data []byte) []byte {
		end := data[len(data)-22:]
		embedded := data[len(data)-44 : len(data)-22]
		copy(embedded, end)
		le := binary.LittleEndian
		offset := le.Uint32(end[16:])
		for range start {
			offset += 46 + uint32(le.Uint16(data[offset+28:]))
		}
		le.PutUint32(embedded[16:], offset)
		le.PutUint16(embedded[8:], 2)
		le.PutUint16(embedded[10:], 2)
		return append(data, 'x')
	}
}

// Keep the candidate beyond the largest ordinary ZIP count. WordPress
// skips the metadata directories without creating thousands of files.
func countOnlyZIP64(t *testing.T, filename, headerData string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for i := range 65535 {
		_, err := z.Create("__MACOSX/" + strconv.Itoa(i) + "/")
		check(t, err)
	}
	w, err := z.Create("example/main.php")
	check(t, err)
	_, err = io.WriteString(w, headerData)
	check(t, err)
	check(t, z.Close())
	// Only the count overflows. Restore the ordinary size and offset.
	data := buf.Bytes()
	end := data[len(data)-22:]
	wide := data[len(data)-98:]
	copy(end[12:], wide[40:44])
	copy(end[16:], wide[48:52])
	check(t, os.WriteFile(filename, data, 0o600))
}
