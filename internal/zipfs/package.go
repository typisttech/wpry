package zipfs

import (
	"archive/zip"
	"hash/crc32"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode/utf8"
)

// Index by extraction path so later writes replace earlier ones. A nil
// value marks a directory, including implicit parents and empty siblings.
type packageFS struct {
	entries map[string]*zip.File
	root    string
}

func packageRoot(entries []*zip.File) (fs.FS, error) {
	tree, err := prepareDirectories(entries)
	if err != nil {
		return nil, err
	}
	for _, f := range entries {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		dest := path.Clean("/" + f.Name)
		prev, exists := tree[dest]
		base := path.Base(f.Name)
		if base == "." || base == ".." || (exists && prev == nil) {
			return nil, zip.ErrFormat
		}
		tree[dest] = f
	}
	p := packageFS{entries: tree, root: "/"}
	// Like WP_Upgrader::install_package(), descend only for a single directory.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L845-L861
	top := p.children()
	if len(top) == 1 && top[0].IsDir() {
		p.root += top[0].Name() + "/"
	}
	return p, nil
}

func prepareDirectories(entries []*zip.File) (map[string]*zip.File, error) {
	if len(entries) == 0 {
		return nil, zip.ErrFormat
	}
	// WordPress creates directories before writing files. A file cannot
	// replace an explicit directory or a parent needed by another entry.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1881-L1953
	tree := make(map[string]*zip.File, len(entries))
	for _, f := range entries {
		// Directory creation trims a trailing backslash, so the original
		// parent is unavailable when WordPress writes the file.
		if strings.Contains(f.Name, `\/`) {
			return nil, zip.ErrFormat
		}
		for dir := path.Dir("/" + f.Name); dir != "/"; dir = path.Dir(dir) {
			if _, exists := tree[dir]; exists {
				break
			}
			tree[dir] = nil
		}
	}
	return tree, nil
}

func (p packageFS) children() []fs.DirEntry {
	var entries []fs.DirEntry
	for key, f := range p.entries {
		name, ok := strings.CutPrefix(key, p.root)
		if !ok || strings.Contains(name, "/") {
			continue
		}
		if f == nil {
			f = &zip.File{FileHeader: zip.FileHeader{Name: name + "/"}}
		}
		entries = append(entries, fs.FileInfoToDirEntry(f.FileInfo()))
	}
	return entries
}

func (p packageFS) Open(name string) (fs.File, error) {
	const op = "open"
	// PclZip can return a basename with non-UTF-8 bytes.
	if !fs.ValidPath(name) && (utf8.ValidString(name) || strings.Contains(name, "/")) {
		return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrInvalid}
	}
	if name != "." {
		f, ok := p.entries[p.root+name]
		if !ok {
			return nil, &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
		}
		if f != nil {
			return openEntry(name, f)
		}
		p.root += name + "/"
	}
	return &directory{header: zip.FileHeader{Name: name + "/"}, entries: p.children()}, nil
}

func openEntry(name string, f *zip.File) (fs.File, error) {
	r, err := f.Open()
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return &entryFile{ReadCloser: r, header: &f.FileHeader}, nil
}

type entryFile struct {
	io.ReadCloser

	header *zip.FileHeader
	read   uint64
	crc    uint32
}

func (f *entryFile) Stat() (fs.FileInfo, error) { return f.header.FileInfo(), nil }

// PayloadError marks a failed ZIP entry read so a scan can stop before
// reporting a later candidate that WordPress would never reach.
type PayloadError struct{ cause error }

func (e *PayloadError) Error() string { return e.cause.Error() }
func (e *PayloadError) Unwrap() error { return e.cause }

// archive/zip checks nonzero CRCs at EOF. At the header limit the parser
// may never request EOF, so check even a zero CRC on the last payload byte.
func (f *entryFile) Read(p []byte) (int, error) {
	n, err := f.ReadCloser.Read(p)
	if n > 0 {
		f.read += uint64(n)
		f.crc = crc32.Update(f.crc, crc32.IEEETable, p[:n])
	}
	if err != nil && err != io.EOF {
		return n, &PayloadError{err}
	}
	if f.read == f.header.UncompressedSize64 && f.crc != f.header.CRC32 {
		return n, &PayloadError{zip.ErrChecksum}
	}
	return n, err //nolint:wrapcheck // io.Reader must return io.EOF unchanged.
}

type directory struct {
	header  zip.FileHeader
	entries []fs.DirEntry
}

func (d *directory) Stat() (fs.FileInfo, error) { return d.header.FileInfo(), nil }
func (d *directory) Close() error               { return nil }
func (d *directory) Read([]byte) (int, error)   { return 0, fs.ErrInvalid }

func (d *directory) ReadDir(n int) ([]fs.DirEntry, error) {
	if n > 0 && len(d.entries) == 0 {
		return nil, io.EOF
	}
	if n <= 0 || n > len(d.entries) {
		n = len(d.entries)
	}
	out := d.entries[:n]
	d.entries = d.entries[n:]
	return out, nil
}
