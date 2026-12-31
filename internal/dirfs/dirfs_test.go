package dirfs_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/typisttech/wpry"
	"github.com/typisttech/wpry/internal/dirfs"
)

func TestOpenReplacedCandidate(t *testing.T) {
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
	fsys, closeDir, err := dirfs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeDir() }()
	entries, err := fs.ReadDir(fsys, ".")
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
