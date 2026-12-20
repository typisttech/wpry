package main

import (
	"archive/zip"
	"io/fs"
	"strings"
)

func openZipFS(path string) (fs.FS, func() error, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		// zip.OpenReader can return an open reader with zip.ErrInsecurePath.
		if zr != nil {
			_ = zr.Close()
		}
		return nil, nil, err
	}

	var root string
	for _, f := range zr.File {
		p := f.Name
		if strings.HasSuffix(p, "/") {
			continue
		}

		p = strings.TrimLeft(p, "/")
		dir, _, found := strings.Cut(p, "/")
		if !found || (root != "" && dir != root) {
			return zr, zr.Close, nil
		}

		root = dir
	}

	if root == "" {
		return zr, zr.Close, nil
	}

	fsys, err := fs.Sub(zr, root)
	if err != nil {
		_ = zr.Close()
		return nil, nil, err
	}

	return fsys, zr.Close, nil
}
