package main

import (
	"archive/zip"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/afero/zipfs"
)

func openZipFS(filename string) (_ fs.FS, _ func() error, err error) {
	zr, err := zip.OpenReader(filename)
	if zr != nil {
		// OpenReader can return a live reader alongside zip.ErrInsecurePath.
		defer func() {
			if err != nil {
				_ = zr.Close()
			}
		}()
	}
	if err != nil {
		return nil, nil, err
	}
	if err = validateZipPaths(zr.File); err != nil {
		return nil, nil, err
	}

	afs := zipfs.New(&zr.Reader)
	var fsys fs.FS = afero.NewIOFS(afs)
	if root := zipRoot(zr.File); root != "" {
		fsys, err = fs.Sub(fsys, root)
		if err != nil {
			return nil, nil, err
		}
	}

	return fsys, zr.Close, nil
}

func zipRoot(files []*zip.File) string {
	var root string
	for _, f := range files {
		p := f.Name
		if strings.HasSuffix(p, "/") {
			continue
		}

		dir, _, found := strings.Cut(p, "/")
		if !found {
			return ""
		}

		if root != "" && dir != root {
			return ""
		}

		root = dir
	}

	return root
}

// validateZipPaths checks the archive before Afero cleans paths and keeps the
// first entry at each resulting name.
func validateZipPaths(files []*zip.File) error {
	dirs := make(map[string]bool, len(files))
	for _, f := range files {
		name := strings.TrimSuffix(f.Name, "/")
		if !isCanonicalZipPath(f.Name, name) {
			return fmt.Errorf("%w: %q", zip.ErrInsecurePath, f.Name)
		}
		if _, exists := dirs[name]; exists {
			return fmt.Errorf("duplicate zip path %q", name)
		}
		dirs[name] = f.Mode().IsDir()
	}

	names := slices.Sorted(maps.Keys(dirs))
	for _, name := range names {
		if dirs[name] {
			continue
		}
		// Look for descendants that would turn this file into an implicit directory.
		prefix := name + "/"
		i, _ := slices.BinarySearch(names, prefix)
		if i < len(names) && strings.HasPrefix(names[i], prefix) {
			return fmt.Errorf("zip path %q is both a file and a directory", name)
		}
	}
	return nil
}

// isCanonicalZipPath permits a root directory record and legacy filename bytes.
func isCanonicalZipPath(raw, name string) bool {
	if raw == "./" {
		return true
	}
	driveQualified := len(name) > 1 && name[1] == ':'
	return name != "." && name != ".." && path.Clean(name) == name &&
		!strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "../") &&
		!driveQualified && !strings.ContainsAny(name, "\\\x00")
}
