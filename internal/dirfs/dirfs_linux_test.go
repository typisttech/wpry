package dirfs_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/typisttech/wpry"
	"github.com/typisttech/wpry/internal/dirfs"
)

func TestOpenPreservesRawFilename(t *testing.T) {
	t.Parallel()

	const name = "caf\x82.php"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("Plugin Name: First plugin\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	fsys, closeDir, err := dirfs.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeDir() }()

	_, got, err := wpry.ParsePluginFS(t.Context(), fsys)
	if err != nil {
		t.Fatal(err)
	}
	if got != name {
		t.Errorf("ParsePluginFS() path = %q, want %q", got, name)
	}
}
