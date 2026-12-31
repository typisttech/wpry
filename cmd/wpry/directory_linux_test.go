package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/typisttech/wpry"
	"golang.org/x/sys/unix"
)

func TestRun_RawDirectoryCandidate(t *testing.T) {
	t.Parallel()

	const name = "caf\x82.php"
	const contents = "<?php\n/* Plugin Name: First plugin */\n"
	want := result{File: "caf\ufffd.php", Plugin: wpry.Plugin{Name: "First plugin"}}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "asset"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := runLocalDir(t.Context(), dir, config{parallel: 1})
	if got.Err != nil || got.File != name {
		t.Fatalf("runLocalDir() = file %q, error %v, want %q and no error", got.File, got.Err, name)
	}

	zipPath := writeRawCandidateZIP(t, name, contents)
	for _, path := range []string{zipPath, dir} {
		var out, stderr bytes.Buffer
		if err := run(t.Context(), []string{"wpry", path}, &out, &stderr); err != nil {
			t.Errorf("run(%q) error = %v", path, err)
		}
		var got result
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Errorf("run(%q) stdout = %q, cannot decode JSON: %v", path, &out, err)
		}
		if got != want {
			t.Errorf("run(%q) stdout = %q, want %+v", path, &out, want)
		}
		if stderr.Len() != 0 {
			t.Errorf("run(%q) stderr = %q, want empty", path, &stderr)
		}
	}
}

func writeRawCandidateZIP(t *testing.T, name, contents string) string {
	t.Helper()

	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	// Duplicate asset names make WordPress retry with PclZip, which keeps the raw basename.
	for _, entry := range []struct{ name, contents string }{
		{"example/" + name, contents},
		{"example/asset", ""},
		{"example/asset", ""},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, entry.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "plugin.zip")
	if err := os.WriteFile(zipPath, archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return zipPath
}

func TestRun_UncontainedDirectoryCandidates(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, contents string }{
		{"plugin.php", "<?php\n/* Plugin Name: Example */\n"},
		{"style.css", "/* Theme Name: Example */\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			parent := t.TempDir()
			dir := filepath.Join(parent, "selected")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(parent, tt.name), []byte(tt.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tt.name)
			if err := os.Symlink("../"+tt.name, path); err != nil {
				t.Fatal(err)
			}
			args := []string{"wpry", "-timeout=2s", dir}
			if err := run(t.Context(), args, io.Discard, io.Discard); !errors.Is(err, wpry.ErrNoHeader) {
				t.Errorf("directory scan with external link = %v, want no header", err)
			}
			if err := run(t.Context(), []string{"wpry", path}, io.Discard, io.Discard); err != nil {
				t.Errorf("explicit file through external link = %v, want success", err)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := unix.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := run(t.Context(), args, io.Discard, io.Discard); !errors.Is(err, wpry.ErrNoHeader) {
				t.Errorf("directory scan with FIFO = %v, want no header", err)
			}
		})
	}
}

func TestRun_ContainedDirectoryLinks(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct{ name, contents string }{
		{"plugin.php", "<?php\n/* Plugin Name: Example */\n"},
		{"style.css", "/* Theme Name: Example */\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			const target = "header.txt"
			if err := os.WriteFile(filepath.Join(dir, target), []byte(tt.contents), 0o600); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, tt.name)
			for _, linkTarget := range []string{target, filepath.Join(dir, target)} {
				if err := os.Symlink(linkTarget, path); err != nil {
					t.Fatal(err)
				}
				if err := run(t.Context(), []string{"wpry", dir}, io.Discard, io.Discard); err != nil {
					t.Errorf("directory scan with link to %q = %v, want success", linkTarget, err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestDirectoryFS_OpenReplacedCandidate(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.php")
	if err := os.WriteFile(outside, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	const name = "plugin.php"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("<?php\n/* Plugin Name: Original */\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fsys := directoryFS{root: root}
	entries, err := fsys.ReadDir(".")
	if err != nil || len(entries) != 1 {
		t.Fatalf("ReadDir() before candidate replacement = %v, %v", entries, err)
	}

	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	f, err := fsys.Open(entries[0].Name())
	if f != nil {
		_ = f.Close()
	}
	if !errors.Is(err, wpry.ErrNoHeader) {
		t.Errorf("Open() after candidate replacement = %v, want no header", err)
	}
}
