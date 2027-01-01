package zipfs_test

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/typisttech/wpry/internal/zipfs"
)

// Strict path checking can return a reader alongside an error. Neither a
// failed scan nor a completed one should leave the archive open.
func TestOpen_NoLeakedArchive(t *testing.T) {
	t.Setenv("GODEBUG", "zipinsecurepath=0")
	const file = "/example/main.php"
	valid := createZip(t, file)
	invalid := createZip(t, file, "extra/readme.txt", "example/main.php/")

	_, closeZip, err := zipfs.Open(valid)
	if err != nil {
		t.Fatal(err)
	}
	if err = closeZip(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = zipfs.Open(invalid); !errors.Is(err, zip.ErrFormat) {
		t.Fatalf("Open() = %v, want format error", err)
	}

	entries, err := os.ReadDir("/proc/self/fd")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("checking open files requires procfs")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
		if err == nil && (target == valid || target == invalid) {
			t.Errorf("%s is still open", target)
		}
	}
}
