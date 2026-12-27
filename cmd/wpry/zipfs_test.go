package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOpenZipFS(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		files  map[string]string
		target string
		want   string
		absent string
	}{
		{
			name: "single-file",
			files: map[string]string{
				"foo.txt": "Foo",
			},
			target: "foo.txt",
			want:   "Foo",
		},
		{
			name: "strip-top-level",
			files: map[string]string{
				"foo/bar.txt": "Bar",
				"foo/baz.txt": "Baz",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "strip-top-level-with-dot-slash-prefix",
			files: map[string]string{
				"./foo/bar.txt": "Bar",
				"./foo/baz.txt": "Baz",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "strip-top-level-with-macos-metadata",
			files: map[string]string{
				"foo/bar.txt":            "Bar",
				"__MACOSX/foo/._bar.txt": "Metadata",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "strip-top-level-with-matching-macos-metadata-basename",
			files: map[string]string{
				"example/main.php":  "Real plugin",
				"__MACOSX/main.php": "Metadata decoy",
			},
			target: "main.php",
			want:   "Real plugin",
		},
		{
			name: "keep-root-file-with-matching-macos-metadata-basename",
			files: map[string]string{
				"style.css":          "Real stylesheet",
				"__MACOSX/style.css": "Metadata decoy",
			},
			target: "style.css",
			want:   "Real stylesheet",
		},
		{
			name: "keep-leading-slash-macos-directory-as-second-root",
			files: map[string]string{
				"foo/bar.txt":     "Bar",
				"/__MACOSX/._foo": "Metadata",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-dot-slash-macos-directory-as-second-root",
			files: map[string]string{
				"foo/bar.txt":      "Bar",
				"./__MACOSX/._foo": "Metadata",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-repeated-dot-slash-macos-directory-as-second-root",
			files: map[string]string{
				"foo/bar.txt":        "Bar",
				"././__MACOSX/._foo": "Metadata",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-empty-sibling-directory-as-second-root",
			files: map[string]string{
				"foo/bar.txt": "Bar",
				"extra/":      "",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "strip-explicit-top-level-directory-with-macos-directory",
			files: map[string]string{
				"./":          "",
				"foo/":        "",
				"foo/bar.txt": "Bar",
				"__MACOSX/":   "",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-top-level-file-named-macosx",
			files: map[string]string{
				"foo/bar.txt": "Bar",
				"__MACOSX":    "File",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-differently-cased-top-level-directory",
			files: map[string]string{
				"foo/bar.txt":    "Bar",
				"__macosx/._foo": "File",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-similarly-named-top-level-directory",
			files: map[string]string{
				"foo/bar.txt":               "Bar",
				"__MACOSX-other/readme.txt": "Readme",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "top-level-file",
			files: map[string]string{
				"foo.txt":     "Foo",
				"bar/baz.txt": "Baz",
			},
			target: "foo.txt",
			want:   "Foo",
		},
		{
			name: "no-top-level-file",
			files: map[string]string{
				"foo/bar.txt": "Bar",
				"baz/quz.txt": "Quz",
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
		{
			name: "keep-multiple-top-level-directories-with-macos-metadata",
			files: map[string]string{
				"Foo/bar.txt":    "Bar",
				"Baz/quz.txt":    "Quz",
				"__MACOSX/._foo": "Metadata",
			},
			target: "Foo/bar.txt",
			want:   "Bar",
			absent: "__MACOSX/._foo",
		},
		{
			name: "exclude-internal-parent-path",
			files: map[string]string{
				"foo/bar.txt":  "Bar",
				"extra/../bad": "Invalid",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "exclude-drive-letter-path",
			files: map[string]string{
				"foo/bar.txt": "Bar",
				"C:/bad.txt":  "Invalid",
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "exclude-unc-path",
			files: map[string]string{
				"foo/bar.txt":            "Bar",
				`\\server\share\bad.txt`: "Invalid",
			},
			target: "bar.txt",
			want:   "Bar",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := createZip(t, tt.files)

			fsys, cleanup, err := openZipFS(path)
			if err != nil {
				t.Fatalf("openZipFS() unexpected error: %v", err)
			}
			t.Cleanup(func() { _ = cleanup() })

			b, err := fs.ReadFile(fsys, tt.target)
			if err != nil {
				t.Fatalf("fs.ReadFile(fsys, %q) unexpected error: %v", tt.target, err)
			}
			got := string(b)
			if got != tt.want {
				t.Fatalf("fs.ReadFile(fsys, %q) = %q, want %q", tt.target, got, tt.want)
			}
			if tt.absent != "" {
				if _, err := fs.ReadFile(fsys, tt.absent); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("fs.ReadFile(fsys, %q) error = %v, want %v", tt.absent, err, fs.ErrNotExist)
				}
			}
		})
	}
}

func TestOpenZipFS_EmptyTopLevelDirectory(t *testing.T) {
	t.Parallel()

	path := createZip(t, map[string]string{"foo/": ""})
	fsys, cleanup, err := openZipFS(path)
	if err != nil {
		t.Fatalf("openZipFS() unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = cleanup() })

	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		t.Fatalf("fs.ReadDir(fsys, %q) unexpected error: %v", ".", err)
	}
	if len(entries) != 0 {
		t.Errorf("fs.ReadDir(fsys, %q) = %v, want empty directory", ".", entries)
	}
}

func TestOpenZipFS_EntryOrder(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"main.php", "style.css"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			testZipEntryOrder(t, target)
		})
	}
}

func testZipEntryOrder(t *testing.T, target string) {
	t.Helper()

	original := "example/" + target
	for _, tt := range []struct {
		name, entry, target, wantFirst, wantLast string
	}{
		{"outside-package", `/../\`, target, "Example", "Example"},
		{"mixed-parent", `example/dir\/\/..`, target, "Example", "Example"},
		{"mixed-dot-repeated-slash", `example/foo\//.`, target, "Example", "Example"},
		{"mixed-dot-file", `example/foo\/.`, target, "Example", "Example"},
		{"trailing-backslash", `example\/`, target, "Example", "Example"},
		{"explicit-dot", "example/./", target, "Example", "Example"},
		{"explicit-parent", "example/foo/../", target, "Example", "Example"},
		{"empty-sibling", "extra/../", original, "Example", "Example"},
		{"empty-sibling-slashes", "extra/..//", original, "Example", "Example"},
		{"leading-dot", "./" + original, target, "Example", "Alias"},
		{"leading-slash", "/" + original, target, "Example", "Alias"},
		{"repeated-slash", "example//" + target, target, "Example", "Alias"},
		{"internal-dot", "example/./" + target, target, "Example", "Alias"},
	} {
		files := map[string]string{original: "Example", tt.entry: "Alias"}
		if strings.HasSuffix(tt.entry, "/") {
			files[tt.entry] = ""
		}
		for _, order := range []struct {
			name    string
			entries []string
			want    string
		}{
			{"first", []string{tt.entry, original}, tt.wantFirst},
			{"last", []string{original, tt.entry}, tt.wantLast},
		} {
			t.Run(tt.name+"/"+order.name, func(t *testing.T) {
				t.Parallel()
				filename := createOrderedZip(t, files, order.entries)
				fsys, cleanup, err := openZipFS(filename)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cleanup() })
				got, err := fs.ReadFile(fsys, tt.target)
				if err != nil {
					t.Fatal(err)
				}
				if string(got) != order.want {
					t.Errorf("reading %q from %q = %q, want %q", tt.target, order.entries, got, order.want)
				}
			})
		}
	}
}

func TestOpenZipFS_FileModeAndDuplicates(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"main.php", "style.css"} {
		name := "example/" + target
		for _, tt := range []struct {
			name    string
			entries []zipTestEntry
		}{
			{"directory-mode", []zipTestEntry{{name: name, content: "Example", mode: fs.ModeDir | 0o755}}},
			{"cp437-fallback-root", []zipTestEntry{
				{name: "caf\x82/" + target, content: "First"},
				{name: "caf\x82/" + target, content: "Example"},
			}},
			{"cp437-symbol", []zipTestEntry{
				{name: "caf\x01/"},
				{name: "caf☺/" + target, content: "Example"},
			}},
			{"cp437-directory", []zipTestEntry{
				{name: "caf\x82/"},
				{name: "café/" + target, content: "Example"},
			}},
			{"unicode-path", []zipTestEntry{
				// Info-ZIP Unicode Path v1, CRC32 of "cafe/", UTF-8 "café/".
				{name: "cafe/", extra: []byte("up\x0b\x00\x01\xcf\x7f\x2b\x64café/")},
				{name: "café/" + target, content: "Example"},
			}},
			{"conflicting-ascii-path", []zipTestEntry{
				{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19other/")},
				{name: name, content: "Example"},
			}},
			{"invalid-path-checksum", []zipTestEntry{
				{name: "example/", extra: []byte("up\x0b\x00\x01\x00\x00\x00\x00café/")},
				{name: name, content: "Example"},
			}},
			{"decoded-duplicate", []zipTestEntry{
				{name: name, content: "Original"},
				{name: "example/caf\x82.txt"},
				{name: "example/café.txt"},
				{name: "extra/../" + name, content: "Example"},
			}},
			{"unmatched-parent", []zipTestEntry{
				{name: name, content: "Example"},
				{name: "example/asset.txt"},
				{name: "example/asset.txt"},
				{name: "/../" + name, content: "Alias"},
			}},
			{"duplicate-dot-directory", []zipTestEntry{
				{name: `example/foo\//.`, mode: fs.ModeDir | 0o755},
				{name: name, content: "Example"},
				{name: `example/foo\//.`, mode: fs.ModeDir | 0o755},
			}},
			{"duplicate-asset", []zipTestEntry{
				{name: name, content: "Example"},
				{name: "example/asset.txt"},
				{name: "example/asset.txt"},
				{name: "./__MACOSX/"},
				{name: "extra/../"},
			}},
			{"duplicate", []zipTestEntry{{name: name, content: "First"}, {name: name, content: "Example"}}},
		} {
			t.Run(target+"/"+tt.name, func(t *testing.T) {
				t.Parallel()

				filename := writeTestZip(t, tt.entries)
				fsys, cleanup, err := openZipFS(filename)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cleanup() })

				info, err := fs.Stat(fsys, target)
				if err != nil {
					t.Fatal(err)
				}
				if !info.Mode().IsRegular() {
					t.Errorf("mode = %v, want regular file", info.Mode())
				}
				got, err := fs.ReadFile(fsys, target)
				if err != nil || string(got) != "Example" {
					t.Errorf("ReadFile(%q) = %q, %v, want Example, nil", target, got, err)
				}
			})
		}
	}
}

func TestOpenZipFS_InconsistentUnicodePath(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"main.php", "style.css"} {
		for _, header := range []string{"local", "central"} {
			t.Run(target+"/"+header, func(t *testing.T) {
				t.Parallel()
				name := "example/" + target
				data := testZipBytes(t, []zipTestEntry{
					{name: "example/", extra: []byte("up\x0b\x00\x01\x9a\xb0\x0d\x19café/")},
					{name: name, content: "Original"},
					{name: "extra/../" + name, content: "Alias"},
				})
				// Turn one copy into an unknown extra field of the same size.
				field := []byte("up\x0b\x00\x01")
				offset := bytes.Index(data, field)
				if header == "central" {
					offset = bytes.LastIndex(data, field)
				}
				if offset < 0 {
					t.Fatal("missing Unicode Path field")
				}
				data[offset] = 'x'
				fsys, cleanup, err := openZipFS(saveTestZip(t, data))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cleanup() })
				got, err := fs.ReadFile(fsys, target)
				if err != nil || string(got) != "Alias" {
					t.Errorf("ReadFile(%q) = %q, %v, want Alias, nil", target, got, err)
				}
			})
		}
	}
}

func TestOpenZipFS_DuplicateDirectoryMode(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"main.php", "style.css"} {
		name := "example/" + target
		file := zipTestEntry{name: name, content: "Example"}
		dir := zipTestEntry{name: name, mode: fs.ModeDir | 0o755}
		for order, entries := range map[string][]zipTestEntry{
			"directory-first": {dir, file},
			"directory-last":  {file, dir},
		} {
			t.Run(target+"/"+order, func(t *testing.T) {
				t.Parallel()
				checkInvalidZip(t, writeTestZip(t, entries))
			})
		}
	}
}

func TestOpenZipFS_PreparedDirectories(t *testing.T) {
	t.Parallel()

	for _, target := range []string{"main.php", "style.css"} {
		file := zipTestEntry{name: "example/" + target, content: "Example"}
		asset := zipTestEntry{name: "example/asset.txt"}
		dir := zipTestEntry{name: "__MACOSX", mode: fs.ModeDir | 0o755}
		conflict := zipTestEntry{name: file.name + `\/.`}
		for order, entries := range map[string][]zipTestEntry{
			"directory-first": {dir, asset, asset, file},
			"directory-last":  {file, asset, asset, dir},
		} {
			t.Run(target+"/fallback/"+order, func(t *testing.T) {
				t.Parallel()
				fsys, cleanup, err := openZipFS(writeTestZip(t, entries))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = cleanup() })
				if info, err := fs.Stat(fsys, "__MACOSX"); err != nil || !info.IsDir() {
					t.Errorf("expected __MACOSX directory, got %v, %v", info, err)
				}
				if _, err := fs.Stat(fsys, file.name); err != nil {
					t.Error(err)
				}
			})
		}
		for order, entries := range map[string][]zipTestEntry{
			"directory-first": {conflict, file},
			"directory-last":  {file, conflict},
		} {
			t.Run(target+"/conflict/"+order, func(t *testing.T) {
				t.Parallel()
				checkInvalidZip(t, writeTestZip(t, entries))
			})
		}
	}
}

func TestOpenZipFS_ConflictingPaths(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name, first, second string
	}{
		{"parent-before-backslash", "example/main.php", `example/main.php/../\`},
		{"reduced-file-write", "extra../.", "extra../."},
		{"explicit", "example/main.php", "example/main.php/"},
		{"alias", "./example//style.css/", "example/style.css"},
		{"implicit", "example", "example/main.php"},
		{"nested", "example/assets/icons/icon.svg", "example/assets"},
		{"dot-file", "example/main.php", "example/."},
		{"trimmed-parent", "example/main.php", `example\/other.txt`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			filename := createOrderedZip(t, nil, []string{tt.first, tt.second})
			checkInvalidZip(t, filename)
		})
	}
}

func checkInvalidZip(t *testing.T, filename string) {
	t.Helper()
	_, cleanup, err := openZipFS(filename)
	if cleanup != nil {
		t.Cleanup(func() { _ = cleanup() })
	}
	if !errors.Is(err, zip.ErrFormat) {
		t.Errorf("openZipFS() error = %v, want %v", err, zip.ErrFormat)
	}
}

func TestRun_ZipMetadataCollision(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ target, header, want string }{
		{"main.php", "Plugin Name", `{"file":"main.php","plugin":{"name":"Example"}}`},
		{"style.css", "Theme Name", `{"file":"style.css","theme":{"name":"Example"}}`},
	} {
		targetPath := "example/" + tt.target
		ignored := "__MACOSX/../" + targetPath
		files := map[string]string{
			targetPath: "/*\n" + tt.header + ": Example\n*/",
			ignored:    "/*\n" + tt.header + ": Decoy\n*/",
		}
		for order, names := range map[string][]string{
			"metadata-first": {ignored, targetPath},
			"metadata-last":  {targetPath, ignored},
		} {
			t.Run(tt.target+"/"+order, func(t *testing.T) {
				t.Parallel()
				path := createOrderedZip(t, files, names)
				var stdout, stderr bytes.Buffer
				if err := run(t.Context(), []string{"wpry", path}, &stdout, &stderr); err != nil {
					t.Fatalf("run() error = %v, stdout = %q, stderr = %q", err, stdout.String(), stderr.String())
				}
				if got := stdout.String(); got != tt.want+"\n" {
					t.Errorf("stdout = %q, want %q", got, tt.want+"\n")
				}
				if stderr.Len() != 0 {
					t.Errorf("unexpected stderr: %q", stderr.String())
				}
			})
		}
	}
}

func createZip(t *testing.T, files map[string]string) string {
	t.Helper()
	return createOrderedZip(t, files, slices.Sorted(maps.Keys(files)))
}

func createOrderedZip(t *testing.T, files map[string]string, names []string) string {
	t.Helper()

	entries := make([]zipTestEntry, 0, len(names))
	for _, name := range names {
		entries = append(entries, zipTestEntry{name: name, content: files[name]})
	}
	return writeTestZip(t, entries)
}

type zipTestEntry struct {
	name, content string
	mode          fs.FileMode
	extra         []byte
}

func writeTestZip(t *testing.T, entries []zipTestEntry) string {
	t.Helper()

	return saveTestZip(t, testZipBytes(t, entries))
}

func saveTestZip(t *testing.T, data []byte) string {
	t.Helper()
	filename := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(filename, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func testZipBytes(t *testing.T, entries []zipTestEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for _, entry := range entries {
		name := entry.name
		header := &zip.FileHeader{Name: name, Method: zip.Deflate, Extra: entry.extra}
		if entry.mode != 0 {
			header.SetMode(entry.mode)
		}
		w, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatalf("zw.CreateHeader(%q) unexpected error: %v", name, err)
		}
		if _, err := io.WriteString(w, entry.content); err != nil {
			t.Fatalf("io.WriteString() for %q unexpected error: %v", name, err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close() unexpected error: %v", err)
	}
	return buf.Bytes()
}
