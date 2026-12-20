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
