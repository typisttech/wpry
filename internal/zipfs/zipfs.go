package zipfs

import (
	"archive/zip"
	"fmt"
	"io/fs"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/afero/zipfs"
)

// Open returns the package filesystem and a function to close the archive.
func Open(path string) (fs.FS, func() error, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid zip: %w", err)
	}
	cleanup := zr.Close

	var root string
	for _, f := range zr.File {
		p := f.Name
		if strings.HasSuffix(p, "/") {
			continue
		}

		p = strings.TrimLeft(p, "/")
		dir, _, found := strings.Cut(p, "/")
		if !found {
			root = ""
			break
		}

		if root != "" && dir != root {
			root = ""
			break
		}

		root = dir
	}

	var fsys fs.FS

	afs := zipfs.New(&zr.Reader)
	fsys = afero.NewIOFS(afs)
	if root != "" {
		fsys, err = fs.Sub(fsys, root)
		if err != nil {
			_ = cleanup()
			return nil, nil, fmt.Errorf("invalid zip: %w", err)
		}
	}

	return fsys, cleanup, nil
}
