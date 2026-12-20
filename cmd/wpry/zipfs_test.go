package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/typisttech/wpry"
)

func TestOpenZipFS(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		files  []zipEntry
		target string
		want   string
	}{
		{
			name: "single-file",
			files: []zipEntry{
				{"foo.txt", "Foo"},
			},
			target: "foo.txt",
			want:   "Foo",
		},
		{
			name: "strip-top-level",
			files: []zipEntry{
				{"foo/", ""},
				{"foo/bar.txt", "Bar"},
				{"foo/baz.txt", "Baz"},
				{"empty/", ""},
			},
			target: "bar.txt",
			want:   "Bar",
		},
		{
			name: "top-level-file",
			files: []zipEntry{
				{"bar/baz.txt", "Baz"},
				{"foo.txt", "Foo"},
			},
			target: "foo.txt",
			want:   "Foo",
		},
		{
			name: "no-top-level-file",
			files: []zipEntry{
				{"foo/bar.txt", "Bar"},
				{"baz/quz.txt", "Quz"},
			},
			target: "foo/bar.txt",
			want:   "Bar",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			path := createZip(t, tt.files...)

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

	path := createZip(t)
	err := run(t.Context(), []string{"wpry", path}, io.Discard, io.Discard)
	if !errors.Is(err, wpry.ErrNoHeader) {
		t.Errorf("run() error = %v, want %v", err, wpry.ErrNoHeader)
	}
}

func TestRun_duplicateZipEntries(t *testing.T) {
	t.Parallel()

	path := createZip(t,
		zipEntry{"plugin/readme.txt", "First"},
		zipEntry{"plugin/readme.txt", "Second"},
		zipEntry{"plugin/main.php", "Plugin Name: Example"},
	)
	err := run(t.Context(), []string{"wpry", path}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "plugin/readme.txt: duplicate entries") {
		t.Errorf("run() error = %v, want duplicate entry error for plugin/readme.txt", err)
	}
}

type zipEntry struct {
	name    string
	content string
}

func createZip(t *testing.T, files ...zipEntry) string {
	t.Helper()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	for _, file := range files {
		w, err := zw.Create(file.name)
		if err != nil {
			t.Fatalf("zw.Create(%q) unexpected error: %v", file.name, err)
		}
		if _, err := io.WriteString(w, file.content); err != nil {
			t.Fatalf("io.WriteString() for %q unexpected error: %v", file.name, err)
		}
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("zw.Close() unexpected error: %v", err)
	}

	path := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("os.WriteFile(%q) unexpected error: %v", path, err)
	}

	return path
}
