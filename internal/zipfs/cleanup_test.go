package zipfs

import (
	"archive/zip"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestOpen_ArchiveCleanup(t *testing.T) {
	t.Setenv("GODEBUG", "zipinsecurepath=0")

	t.Run("conflict after multiple roots", func(t *testing.T) {
		filename := createOrderedZip(t, nil, []string{
			"/example/main.php",
			"extra/readme.txt",
			"example/main.php/",
		})
		fsys, cleanup, err := Open(filename)
		if cleanup != nil {
			t.Cleanup(func() { _ = cleanup() })
			t.Error("Open() returned a cleanup function for an invalid archive")
		}
		if fsys != nil {
			t.Error("Open() returned a filesystem for an invalid archive")
		}
		if !errors.Is(err, zip.ErrFormat) {
			t.Errorf("Open() error = %v, want %v", err, zip.ErrFormat)
		}
		checkArchiveOpen(t, filename, false)
	})

	t.Run("valid leading slash", func(t *testing.T) {
		const entry = "/example/main.php"
		const content = "Example"
		filename := createOrderedZip(t, map[string]string{entry: content}, []string{entry})
		fsys, cleanup, err := Open(filename)
		if err != nil {
			t.Fatal(err)
		}
		if cleanup == nil {
			t.Fatal("Open() returned a nil cleanup function")
		}
		checkArchiveOpen(t, filename, true)
		got, err := fs.ReadFile(fsys, "main.php")
		if err != nil || string(got) != content {
			t.Errorf("ReadFile() = %q, %v, want %q, nil", got, err, content)
		}

		if err := cleanup(); err != nil {
			t.Fatal(err)
		}
		checkArchiveOpen(t, filename, false)
	})
}

func checkArchiveOpen(t *testing.T, filename string, want bool) {
	t.Helper()

	const fdDir = "/proc/self/fd"
	entries, err := os.ReadDir(fdDir)
	if errors.Is(err, fs.ErrNotExist) {
		t.Log("Skipping file descriptor check because /proc/self/fd is unavailable")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	archive, err := os.Stat(filename)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		// ReadDir closes its own descriptor before returning.
		info, err := os.Stat(filepath.Join(fdDir, entry.Name()))
		if err == nil && os.SameFile(info, archive) {
			if !want {
				t.Errorf("descriptor %s still refers to %s", entry.Name(), filename)
			}
			return
		}
	}
	if want {
		t.Errorf("no descriptor refers to %s", filename)
	}
}
