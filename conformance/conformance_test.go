//go:build conformance

package conformance

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/typisttech/wpry"
	"github.com/typisttech/wpry/internal/zipfs"
)

func TestConformance(t *testing.T) {
	root, err := os.MkdirTemp("_artifacts", "cases-") //nolint:usetesting // Keep each extraction for inspection.
	check(t, err)
	t.Log(root)
	tests := cases(t, root, "plugin", "Plugin", "main.php", "z.php")
	tests = append(tests, cases(t, root, "theme", "Theme", "style.css", "other.css")...)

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
			got, path, err := parse(t, filepath.Join(dir, tc.Filename), tc.Kind)
			if path != tc.Path {
				t.Errorf("path = %q, want %q", path, tc.Path)
			}
			if want.Error != "" {
				target := map[string]error{"invalid": zip.ErrFormat, "missing": wpry.ErrNoHeader}[want.Error]
				if target == nil || !errors.Is(err, target) {
					t.Errorf("error = %v, want %v", err, target)
				}
				return
			}
			check(t, err)
			if tc.Known != nil {
				t.Log("known difference #285")
				want.Result = tc.Known
			}
			if diff := cmp.Diff(want.Result, fields(t, got)); diff != "" {
				t.Errorf("header (-want +got):\n%s", diff)
			}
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

func parse(t *testing.T, path, kind string) (any, string, error) {
	t.Helper()
	var fsys fs.FS
	info, err := os.Stat(path)
	check(t, err)
	switch {
	case filepath.Ext(path) == ".zip":
		opened, closeZip, err := zipfs.Open(path)
		if err != nil {
			return nil, "", err
		}
		defer closeZip()
		fsys = opened
	case info.IsDir():
		fsys = os.DirFS(path)
	default:
		file, err := os.DirFS(filepath.Dir(path)).Open(filepath.Base(path))
		check(t, err)
		defer file.Close()
		var got any
		if kind == "plugin" {
			got, err = wpry.ParsePlugin(file)
		} else {
			got, err = wpry.ParseTheme(file)
		}
		if err != nil {
			return nil, "", err
		}
		return got, filepath.Base(path), nil
	}
	if kind == "plugin" {
		return wpry.ParsePluginFS(t.Context(), fsys, wpry.WithMaxWorkers(1))
	}
	return wpry.ParseThemeFS(t.Context(), fsys)
}

func fields(t *testing.T, got any) header {
	t.Helper()
	data, err := json.Marshal(got)
	check(t, err)
	var values header
	check(t, json.Unmarshal(data, &values))
	return values
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
