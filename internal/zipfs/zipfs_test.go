package zipfs_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/typisttech/wpry/internal/zipfs"
)

// The conformance fixtures cover header selection and overwrites. Check
// the paths visible through Open even when a parser would find no header.
func TestOpen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		file, other, want string
	}{
		{"foo.txt", "", "foo.txt"},
		{"foo.txt", "bar/baz.txt", "foo.txt"},
		{"foo/bar.txt", "foo/baz.txt", "bar.txt"},
		{"foo/bar.txt", "baz/qux.txt", "foo/bar.txt"},
		{"./foo/bar.txt", "./foo/baz.txt", "bar.txt"},
		{"foo/bar.txt", "extra/", "foo/bar.txt"},
		{"foo/bar.txt", "__MACOSX/._foo", "bar.txt"},
		{"foo/bar.txt", "/__MACOSX/._foo", "foo/bar.txt"},
		{"foo/bar.txt", "./__MACOSX/._foo", "foo/bar.txt"},
		{"foo/bar.txt", "__MACOSX", "foo/bar.txt"},
		{"foo/bar.txt", "__macosx/._foo", "foo/bar.txt"},
		{"foo/bar.txt", "__MACOSX-other/file", "foo/bar.txt"},
		{"foo/bar.txt", "extra/..//", "foo/bar.txt"},
		{"foo/bar.txt", `/../\`, "bar.txt"},
		{"foo/bar.txt", `foo/dir\/\/..`, "bar.txt"},
		{"foo/bar.txt", `foo/file\//.`, "bar.txt"},
		{"foo/bar.txt", `foo/file\/.`, "bar.txt"},
	} {
		t.Run(tc.file+"+"+tc.other, func(t *testing.T) {
			names := []string{tc.file}
			if tc.other != "" {
				names = append(names, tc.other)
			}
			for _, order := range orders(names) {
				fsys, closeZip, err := zipfs.Open(createZip(t, order...))
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = closeZip() })
				got, err := fs.ReadFile(fsys, tc.want)
				if err != nil || string(got) != tc.file {
					t.Errorf("%q: ReadFile(%q) = %q, %v, want %q", order, tc.want, got, err, tc.file)
				}
			}
		})
	}
}

func TestOpen_ConflictingPaths(t *testing.T) {
	t.Parallel()
	for _, pair := range [][]string{
		{"example/main.php", `example/main.php/../\`},
		{"example/main.php", `example/main.php\/.`},
		{"extra../.", "extra../."},
		{"example/main.php", "example/main.php/"},
		{"./example//style.css/", "example/style.css"},
		{"example", "example/main.php"},
		{"example/assets/icons/icon.svg", "example/assets"},
		{"example/main.php", "example/."},
		{"example/main.php", `example\/other.txt`},
	} {
		for _, order := range orders(pair) {
			fsys, closeZip, err := zipfs.Open(createZip(t, order...))
			if closeZip != nil {
				_ = closeZip()
			}
			if !errors.Is(err, zip.ErrFormat) || fsys != nil || closeZip != nil {
				t.Errorf("Open(%q) should return only a format error, got %v, %v", order, fsys, err)
			}
		}
	}
}

func orders(names []string) [][]string {
	if len(names) == 1 || names[0] == names[1] {
		return [][]string{names}
	}
	return [][]string{names, {names[1], names[0]}}
}

func createZip(t *testing.T, names ...string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "/") {
			if _, err := io.WriteString(w, name); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "test.zip")
	if err := os.WriteFile(filename, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return filename
}
