package main

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"testing/fstest"

	testscript "github.com/rogpeppe/go-internal/testscript"
	"github.com/typisttech/wpry"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){
		"wpry": main,
	})
}

func TestScripts(t *testing.T) {
	var updateScripts bool
	if slices.Contains([]string{"1", "true"}, os.Getenv("WPRY_UPDATE_SCRIPTS")) {
		t.Log("Updating test scripts")
		updateScripts = true
	}

	testscript.Run(t, testscript.Params{
		Dir:                 "testdata/script",
		UpdateScripts:       updateScripts,
		RequireExplicitExec: true,
		RequireUniqueNames:  true,
	})
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestRun_WriteError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		path     string
		wantErrs []error
	}{
		{
			name:     "valid-plugin",
			path:     "../../testdata/plugin-full.php",
			wantErrs: []error{io.ErrClosedPipe},
		},
		{
			name:     "missing-file",
			path:     "missing.php",
			wantErrs: []error{io.ErrClosedPipe, fs.ErrNotExist},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			err := run(t.Context(), []string{"wpry", tt.path}, brokenWriter{}, io.Discard)
			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Errorf("run() error = %v, want error matching %v", err, want)
				}
			}
		})
	}
}

func TestFirstSuccess(t *testing.T) {
	t.Parallel()

	miss := result{Err: fmt.Errorf("no candidates: %w", wpry.ErrNoHeader)}
	first := result{Err: io.ErrUnexpectedEOF}
	second := result{Err: fs.ErrPermission}
	success := result{File: "style.css", Theme: wpry.Theme{Name: "Example"}}

	tests := []struct {
		name    string
		results []result
		want    result
	}{
		{"first error wins", []result{first, second}, first},
		{"wrapped miss is ignored", []result{miss, second}, second},
		{"one miss", []result{miss}, result{Err: wpry.ErrNoHeader}},
		{"later success wins", []result{first, second, success}, success},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := make(chan result, 3)
			for _, re := range tt.results {
				out <- re
			}
			if got := firstSuccess(t.Context(), out, len(tt.results)); got != tt.want {
				t.Errorf("firstSuccess() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFirstSuccess_Timeout(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()

	out := make(chan result, 2)
	out <- result{Err: io.ErrUnexpectedEOF}

	got := firstSuccess(ctx, out, 2)

	if !errors.Is(got.Err, context.DeadlineExceeded) {
		t.Errorf("firstSuccess() error = %v, want %v", got.Err, context.DeadlineExceeded)
	}
}

type unreadableFS struct{ fstest.MapFS }

func (f unreadableFS) Open(name string) (fs.File, error) {
	if name == "." {
		return f.MapFS.Open(name)
	}
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

func TestRunDir_ParseError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		file    string
		wantErr error
	}{
		{name: "plugin", file: "plugin.php", wantErr: fs.ErrPermission},
		{name: "theme", file: "style.css", wantErr: fs.ErrPermission},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fsys := unreadableFS{fstest.MapFS{tt.file: {}}}

			got := runDir(t.Context(), fsys, config{parallel: 1})

			if !errors.Is(got.Err, tt.wantErr) {
				t.Errorf("runDir() with %s returned %v, want error matching %v", tt.file, got.Err, tt.wantErr)
			}
		})
	}
}

func TestRunFile_OpenError(t *testing.T) {
	t.Parallel()

	got := runFile(t.Context(), filepath.Join(t.TempDir(), "missing.php"))

	if !errors.Is(got.Err, fs.ErrNotExist) {
		t.Errorf("runFile() error = %v, want error matching %v", got.Err, fs.ErrNotExist)
	}
}

func TestRun_InvalidZipError(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "invalid.zip")
	if err := os.WriteFile(path, []byte("invalid ZIP"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := run(t.Context(), []string{"wpry", path}, io.Discard, io.Discard)

	if !errors.Is(got, zip.ErrFormat) {
		t.Errorf("run() error = %v, want error matching %v", got, zip.ErrFormat)
	}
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
			if err := syscall.Mkfifo(path, 0o600); err != nil {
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

			// macOS temporary directories can be reached through /var, a symlink.
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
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
