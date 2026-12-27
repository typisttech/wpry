package main

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"testing"
)

func TestOpenZipFS(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		files  map[string]string
		target string
		want   string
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
		})
	}
}

func TestOpenZipFS_RejectsAmbiguousPaths(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		paths []string
	}{
		{"absolute", []string{"/file.txt"}},
		{"drive-qualified", []string{"C:/file.txt"}},
		{"dot-prefixed", []string{"./file.txt"}},
		{"dot-component", []string{"dir/./file.txt"}},
		{"parent-component", []string{"dir/../file.txt"}},
		{"repeated-separator", []string{"dir//file.txt"}},
		{"backslash", []string{`dir\file.txt`}},
		{"nul", []string{"file\x00.txt"}},
		{"empty", []string{""}},
		{"duplicate-file", []string{"file.txt", "file.txt"}},
		{"duplicate-directory", []string{"dir/", "dir/"}},
		{"file-before-child", []string{"dir", "dir/file.txt"}},
		{"file-after-child", []string{"dir/file.txt", "dir"}},
		{"file-and-child-with-sibling", []string{"dir", "dir-file.txt", "dir/file.txt"}},
		{"file-before-directory", []string{"dir", "dir/"}},
		{"file-after-directory", []string{"dir/", "dir"}},
		{"bad-entry-after-multiple-roots", []string{"file.txt", "dir/good.txt", "dir/./other.txt"}},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			entries := make([]zipTestEntry, 0, len(tt.paths))
			for _, name := range tt.paths {
				entries = append(entries, zipTestEntry{name: name})
			}
			fsys, cleanup, err := openZipFS(writeZip(t, entries))
			if cleanup != nil {
				t.Cleanup(func() { _ = cleanup() })
				t.Error("openZipFS() returned cleanup for a rejected archive")
			}
			if err == nil || fsys != nil {
				t.Fatalf("openZipFS() = (%v, _, %v), want nil filesystem and an error", fsys, err)
			}
		})
	}
}

func TestOpenZipFS_AcceptsCompatibleEntries(t *testing.T) {
	t.Parallel()

	archive := writeZip(t, []zipTestEntry{
		{name: "./"},
		{name: "foo.txt", content: "Foo"},
		{name: "legacy-\x82.txt", content: "Legacy"},
		{name: "before/"},
		{name: "before/file.txt"},
		{name: "after/file.txt"},
		{name: "after/"},
	})

	fsys, cleanup, err := openZipFS(archive)
	if err != nil {
		t.Fatalf("openZipFS() unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = cleanup() })

	if _, err = fs.ReadDir(fsys, "."); err != nil {
		t.Fatalf("fs.ReadDir(fsys, %q) unexpected error: %v", ".", err)
	}
	b, err := fs.ReadFile(fsys, "foo.txt")
	if err != nil {
		t.Fatalf("fs.ReadFile(fsys, %q) unexpected error: %v", "foo.txt", err)
	}
	if got := string(b); got != "Foo" {
		t.Errorf("fs.ReadFile(fsys, %q) = %q, want %q", "foo.txt", got, "Foo")
	}
}

type zipTestEntry struct {
	name    string
	content string
}

func createZip(t *testing.T, files map[string]string) string {
	t.Helper()

	entries := make([]zipTestEntry, 0, len(files))
	for name, content := range files {
		entries = append(entries, zipTestEntry{name: name, content: content})
	}
	return writeZip(t, entries)
}

func writeZip(t *testing.T, entries []zipTestEntry) string {
	t.Helper()

	tmp := t.TempDir()
	root, err := os.OpenRoot(tmp)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q) unexpected error: %v", tmp, err)
	}

	t.Cleanup(func() { _ = root.Close() })

	f, err := root.Create("test.zip")
	if err != nil {
		t.Fatalf("os.Create(%q) unexpected error: %v", "test.zip", err)
	}

	zw := zip.NewWriter(f)

	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatalf("zw.Create(%q) unexpected error: %v", entry.name, err)
		}
		if _, err := io.WriteString(w, entry.content); err != nil {
			t.Fatalf("io.WriteString() for %q unexpected error: %v", entry.name, err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close() unexpected error: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("f.Close() unexpected error: %v", err)
	}

	return f.Name()
}
