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
	root, err := os.MkdirTemp("_artifacts", "cases-") //nolint:usetesting // Keep each extraction for inspection.
	check(t, err)
	t.Log(root)
	tests := fixtures(t, root)

	inputs, err := json.Marshal(tests)
	check(t, err)
	//gosec:disable G204 -- The test creates the case directory.
	cmd := exec.CommandContext(t.Context(), "node", "run.mjs", root)
	cmd.Stdin = bytes.NewReader(inputs)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	check(t, cmd.Run())

	for _, tc := range tests {
		t.Run(tc.ID, func(t *testing.T) {
			dir := filepath.Join(root, tc.ID)
			want := wordpress(t, dir, tc)
			compare(t, dir, tc, want.Result, want.Error)
		})
	}
}

type outcome struct {
	Result header `json:"result"`
	Error  string `json:"error"`
	PclZip bool   `json:"pcl_zip"`
}

func wordpress(t *testing.T, dir string, tc fixture) outcome {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(dir), "result.json")
	check(t, err)
	var wp outcome
	check(t, json.Unmarshal(data, &wp))
	expected := outcome{Result: tc.Expected, Error: tc.Error, PclZip: tc.PclZip}
	if diff := cmp.Diff(expected, wp); diff != "" {
		t.Fatalf("WordPress (-fixture +WordPress):\n%s", diff)
	}
	return wp
}
