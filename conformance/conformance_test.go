//go:build conformance

package conformance

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestConformance(t *testing.T) {
	site := os.Getenv("WPRY_NATIVE_WP")
	parent := "_artifacts"
	if site != "" {
		// A shared checkout can reject raw Linux filename bytes.
		parent = os.TempDir()
	}
	root, err := os.MkdirTemp(parent, "cases-") //nolint:usetesting // Keep each extraction for inspection.
	check(t, err)
	t.Log(root)
	tests := fixtures(t, root)

	if site == "" {
		inputs, err := json.Marshal(tests)
		check(t, err)
		//gosec:disable G204 -- The test creates the case directory.
		cmd := exec.CommandContext(t.Context(), "node", "run.mjs", root)
		cmd.Stdin = bytes.NewReader(inputs)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		check(t, cmd.Run())
	}
	for _, tc := range tests {
		t.Run(tc.ID, func(t *testing.T) {
			dir := filepath.Join(root, tc.ID)
			if site != "" {
				abs, err := filepath.Abs(dir)
				check(t, err)
				//gosec:disable G204 G702 -- PHP receives fixture paths as individual arguments.
				cmd := exec.CommandContext(t.Context(), "php", "native.php", site, abs, tc.Kind, tc.Filename)
				cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
				check(t, cmd.Run())
			}
			wordpress(t, dir, tc, site == "")
			compare(t, dir, tc, tc.Expected, tc.Error)
		})
	}
}

func wordpress(t *testing.T, dir string, tc fixture, playground bool) {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(dir), "result.json")
	check(t, err)
	var wp struct {
		outcome

		Libzip string `json:"libzip"`
		PHP    string `json:"php"`
	}
	check(t, json.Unmarshal(data, &wp))
	expected := outcome{Result: tc.Expected, Error: tc.Error, PclZip: tc.PclZip}
	if playground && wp.Libzip != "1.9.2" {
		t.Fatalf("recheck Playground expectations against libzip %s", wp.Libzip)
	}
	if alternate, ok := tc.Libzip[wp.Libzip]; ok {
		expected = alternate
		t.Logf("WordPress with libzip %s differs from WPry's 1.11.3 reference", wp.Libzip)
	}
	if !playground {
		t.Logf("PHP %s with libzip %s", wp.PHP, wp.Libzip)
	}
	if diff := cmp.Diff(expected, wp.outcome); diff != "" {
		t.Fatalf("WordPress (-fixture +WordPress):\n%s", diff)
	}
}
