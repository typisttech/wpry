package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/typisttech/wpry"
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

func TestRun_emptyZip(t *testing.T) {
	t.Parallel()

	path := createZip(t, nil)
	var stdout bytes.Buffer
	err := run(t.Context(), []string{"wpry", path}, &stdout, io.Discard)
	if !errors.Is(err, wpry.ErrNoHeader) {
		t.Errorf("run() error = %v, want %v", err, wpry.ErrNoHeader)
	}
	if got, want := stdout.String(), `{"error":"no header found"}`+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

func TestRun_duplicateZipEntries(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"main.php", "readme.txt"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			path := createZipEntries(t,
				zipEntry{name, "Plugin Name: First"},
				zipEntry{name, "Plugin Name: Second"},
				zipEntry{"other.php", "Plugin Name: Other"},
			)
			err := run(t.Context(), []string{"wpry", path}, io.Discard, io.Discard)
			if err == nil || !strings.Contains(err.Error(), name+": duplicate entries") {
				t.Errorf("run() error = %v, want duplicate entry error for %q", err, name)
			}
		})
	}
}

type zipEntry struct {
	name, content string
}

func createZip(t *testing.T, files map[string]string) string {
	t.Helper()

	entries := make([]zipEntry, 0, len(files))
	for name, content := range files {
		entries = append(entries, zipEntry{name, content})
	}
	return createZipEntries(t, entries...)
}

func createZipEntries(t *testing.T, entries ...zipEntry) string {
	t.Helper()

	tmp := t.TempDir()
	root, err := os.OpenRoot(tmp)
	if err != nil {
		t.Fatalf("os.OpenRoot(%q) unexpected error: %v", tmp, err)
	}

	defer root.Close()

	f, err := root.Create("test.zip")
	if err != nil {
		t.Fatalf("os.Create(%q) unexpected error: %v", "test.zip", err)
	}

	zw := zip.NewWriter(f)

	for _, entry := range entries {
		name, content := entry.name, entry.content
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zw.Create(%q) unexpected error: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("io.WriteString() for %q unexpected error: %v", name, err)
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
