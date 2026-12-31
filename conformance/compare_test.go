package conformance

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/typisttech/wpry"
	"github.com/typisttech/wpry/internal/dirfs"
	"github.com/typisttech/wpry/internal/zipfs"
)

func TestFixtures(t *testing.T) {
	root := t.TempDir()
	for _, tc := range fixtures(t, root) {
		t.Run(tc.ID, func(t *testing.T) { compare(t, filepath.Join(root, tc.ID), tc) })
	}
}

func fixtures(t *testing.T, root string) []fixture {
	t.Helper()
	tests := cases(t, root, "plugin", "Plugin", "main.php", "z.php")
	return append(tests, cases(t, root, "theme", "Theme", "style.css", "other.css")...)
}

func compare(t *testing.T, dir string, tc fixture) {
	t.Helper()
	got, path, err := parse(t, filepath.Join(dir, tc.Filename), tc.Kind)
	if path != tc.Path {
		t.Errorf("path = %q, want %q", path, tc.Path)
	}
	if tc.Error != "" {
		target := map[string]error{
			"invalid": zip.ErrFormat, "missing": wpry.ErrNoHeader,
			"extract_failed_ziparchive": zip.ErrChecksum,
		}[tc.Error]
		if target == nil || !errors.Is(err, target) {
			t.Errorf("error = %v, want %v", err, target)
		}
		return
	}
	check(t, err)
	if diff := cmp.Diff(tc.Expected, fields(t, got)); diff != "" {
		t.Errorf("header (-want +got):\n%s", diff)
	}
}

func parse(t *testing.T, path, kind string) (any, string, error) {
	t.Helper()
	info, err := os.Stat(path)
	check(t, err)
	if !info.IsDir() && filepath.Ext(path) != ".zip" {
		file, openErr := os.DirFS(filepath.Dir(path)).Open(filepath.Base(path))
		check(t, openErr)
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
	open := zipfs.Open
	if info.IsDir() {
		open = dirfs.Open
	}
	fsys, closeFS, err := open(path)
	if err != nil {
		return nil, "", err
	}
	defer closeFS()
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
