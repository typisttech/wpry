package conformance

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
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
	if tc.ID == "plugin-deflate-before-valid" {
		if _, ok := errors.AsType[flate.CorruptInputError](err); !ok {
			t.Errorf("error = %v, want flate.CorruptInputError", err)
		}
		return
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

// WordPress extracts the whole entry. WPry reads only the first 8 KiB,
// so a bad checksum on a larger file must not affect header discovery.
func TestZIPHeaderLimit(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	check(t, err)
	defer root.Close()
	path := filepath.Join(root.Name(), "input.zip")
	const prefix = "Plugin Name: First\n"
	archive(t, path, entry{name: "main.php", store: true, data: prefix + strings.Repeat(" ", 8193-len(prefix))})
	data, err := root.ReadFile("input.zip")
	check(t, err)
	data[bytes.Index(data, []byte(prefix))+len(prefix)] = 'x'
	check(t, root.WriteFile("input.zip", data, 0o600))
	got, name, err := parse(t, path, "plugin")
	check(t, err)
	if name != "main.php" || fields(t, got)["name"] != "First" {
		t.Fatalf("got %q, %v", name, got)
	}
}
