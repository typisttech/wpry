package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"testing/synctest"

	"github.com/typisttech/wpry/internal/dirfs"
	"github.com/typisttech/wpry/internal/zipfs"
)

type blockedStylesheet struct {
	fs.FS

	started chan struct{}
	resume  chan struct{}
	done    chan error
}

func (b blockedStylesheet) Open(name string) (fs.File, error) {
	switch name {
	case "a.php":
		<-b.started
	case "style.css":
		close(b.started)
		<-b.resume
		// ZIP entries can defer access to the archive until the first read.
		_, err := fs.ReadFile(b.FS, name)
		b.done <- err
		if err != nil {
			return nil, err
		}
	}
	return b.FS.Open(name)
}

func TestRunFS_BlockedStylesheet(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{
		"a.php":     {Data: []byte("Plugin Name: Example")},
		"style.css": {Data: []byte("Theme Name: Other")},
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := zw.AddFS(files); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "example.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, path string
		open       func(string) (fs.FS, func() error, error)
	}{
		{"directory", dir, dirfs.Open},
		{"zip", archive, zipfs.Open},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				blocked := blockedStylesheet{
					started: make(chan struct{}), resume: make(chan struct{}), done: make(chan error, 1),
				}
				open := func(path string) (fs.FS, func() error, error) {
					fsys, cleanup, err := tc.open(path)
					blocked.FS = fsys
					return blocked, cleanup, err
				}
				got := runFS(t.Context(), tc.path, config{parallel: 1}, open)
				close(blocked.resume)
				if got.Err != nil || got.File != "a.php" || got.Plugin.Name != "Example" {
					t.Fatalf("runFS() = %+v, want the plugin", got)
				}
				if err := <-blocked.done; !errors.Is(err, fs.ErrClosed) {
					t.Errorf("late stylesheet access = %v, want closed filesystem", err)
				}
			})
		})
	}
}
