package main

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"testing"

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
