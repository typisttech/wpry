package main

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

func TestRun_Usage(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		args     []string
		wantErr  error
		wantText string
	}{
		{"help", []string{"--help"}, nil, "USAGE:"},
		{"version", []string{"--version"}, nil, "Built with"},
		{"short-version", []string{"-v"}, nil, "Built with"},
		{"missing-path", nil, errUsage, "invalid positional arguments count"},
		{"extra-path", []string{"a", "b"}, errUsage, "invalid positional arguments count"},
		{"empty-path", []string{""}, errUsage, "invalid value"},
		{"unknown-flag", []string{"--unknown"}, errUsage, "flag provided but not defined"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			for range 2 {
				var stdout, stderr bytes.Buffer
				err := run(t.Context(), append([]string{"wpry"}, tt.args...), &stdout, &stderr)
				if !errors.Is(err, tt.wantErr) {
					t.Errorf("run() error = %v, want %v", err, tt.wantErr)
				}
				if stdout.Len() != 0 {
					t.Errorf("stdout = %q, want empty", stdout.String())
				}
				if !strings.Contains(stderr.String(), tt.wantText) {
					t.Errorf("stderr = %q, want %q", stderr.String(), tt.wantText)
				}
			}
		})
	}
}
