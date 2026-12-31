package dirfs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/typisttech/wpry"
)

// Open exposes regular files in the selected directory for header discovery.
// The caller must close the directory after both parsers finish.
func Open(path string) (fs.FS, func() error, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, nil, fmt.Errorf("reading directory: %w", candidateOpenError(".", err))
	}
	return directoryFS{root: root, absolutePrefix: absoluteRootPrefix(root)}, root.Close, nil
}

func absoluteRootPrefix(root *os.Root) string {
	resolved, err := filepath.EvalSymlinks(root.Name())
	if err != nil {
		return ""
	}
	absolute, err := filepath.Abs(resolved)
	if err != nil {
		return ""
	}
	//gosec:disable G703 -- This is the explicitly selected root path.
	current, err := os.Stat(absolute)
	if err != nil {
		return ""
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(current, opened) {
		return ""
	}
	return strings.TrimRight(absolute, string(filepath.Separator)) + string(filepath.Separator)
}

// directoryFS exposes only root-level candidates. Native [os.Root] methods
// accept Unix basenames with arbitrary bytes and keep link resolution confined.
type directoryFS struct {
	root           *os.Root
	absolutePrefix string
}

func (d directoryFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name != "." {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	entries, err := fs.ReadDir(d.root.FS(), name)
	if err != nil {
		return nil, err //nolint:wrapcheck // ReadDir already returns a path error for the requested directory.
	}

	candidates := entries[:0]
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			candidates = append(candidates, entry)
		} else if entry.Type()&fs.ModeSymlink != 0 {
			if _, err := d.regularPath(entry.Name()); err == nil {
				candidates = append(candidates, entry)
			}
		}
	}
	return candidates, nil
}

func (d directoryFS) Open(name string) (fs.File, error) {
	if name == "." {
		return d.root.FS().Open(name) //nolint:wrapcheck // Preserve the filesystem’s open error for the root.
	}
	if name == ".." || filepath.Base(name) != name {
		return nil, candidateOpenError(name, fs.ErrInvalid)
	}
	path, err := d.regularPath(name)
	if err != nil {
		return nil, candidateOpenError(name, err)
	}

	// The path may change after Stat. Open without blocking on Unix and
	// validate the opened file itself before handing it to a parser.
	f, err := d.root.OpenFile(path, os.O_RDONLY|nonblockFlag, 0)
	if err != nil {
		if _, checkErr := d.regularPath(name); errors.Is(checkErr, wpry.ErrNoHeader) {
			err = wpry.ErrNoHeader
		}
		return nil, candidateOpenError(name, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, candidateOpenError(name, err)
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, candidateOpenError(name, wpry.ErrNoHeader)
	}
	return f, nil
}

func (d directoryFS) regularPath(name string) (string, error) {
	info, err := d.root.Stat(name)
	if err != nil {
		target, linkErr := d.root.Readlink(name)
		if linkErr != nil {
			return "", err //nolint:wrapcheck // Open reports this error against the original candidate name.
		}
		// Root rejects absolute links. Resolve matching links through the same
		// rooted handle without cleaning away any path components.
		relative, withinRoot := strings.CutPrefix(target, d.absolutePrefix)
		if d.absolutePrefix == "" || !withinRoot || relative == "" {
			return "", wpry.ErrNoHeader
		}
		info, err = d.root.Stat(relative)
		if err != nil {
			return "", wpry.ErrNoHeader
		}
		name = relative
	}
	if !info.Mode().IsRegular() {
		return "", wpry.ErrNoHeader
	}
	return name, nil
}

func candidateOpenError(name string, err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		err = pathErr.Err
	}
	return &fs.PathError{Op: "open", Path: name, Err: err}
}
