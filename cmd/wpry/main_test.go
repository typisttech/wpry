package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"testing"
	"testing/fstest"

	testscript "github.com/rogpeppe/go-internal/testscript"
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

func TestRun_writeError(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"../../testdata/plugin-full.php", "missing.php"} {
		err := run(t.Context(), []string{"wpry", path}, brokenWriter{}, io.Discard)
		if !errors.Is(err, io.ErrClosedPipe) || (path == "missing.php" && !errors.Is(err, fs.ErrNotExist)) {
			t.Errorf("%s: %v", path, err)
		}
	}
}

type (
	brokenFS   struct{ fstest.MapFS }
	brokenFile struct{ fs.File }
)

func (brokenFile) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (f brokenFS) Open(name string) (fs.File, error) {
	file, err := f.MapFS.Open(name)
	if err != nil || name == "winner.php" {
		return file, err
	}
	return brokenFile{file}, nil
}

func TestRunDir_errors(t *testing.T) {
	t.Parallel()
	cfg := config{parallel: 1}
	if err := runDir(t.Context(), fstest.MapFS{}, cfg).Err; err == nil || err.Error() != "no header found" {
		t.Errorf("empty directory: %v", err)
	}
	for _, name := range []string{"bad.php", "style.css"} {
		f := brokenFS{fstest.MapFS{name: {}}}
		if err := runDir(t.Context(), f, cfg).Err; !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f := brokenFS{fstest.MapFS{"bad.php": {}, "winner.php": {Data: []byte("Plugin Name: Winner")}}}
	if got := runDir(t.Context(), f, cfg); got.Err != nil || got.File != "winner.php" {
		t.Errorf("got %+v", got)
	}
}
