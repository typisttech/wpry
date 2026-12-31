package zipfs

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/spf13/afero"
	"github.com/spf13/afero/zipfs"
)

// Open lets WPry read headers from the same file WordPress would
// extract. WPry reports paths relative to the selected package root.
// For example, ./example/main.php can appear as main.php when example/
// is the sole root entry. If several entries resolve to that file, its
// contents must come from the last entry WordPress writes.
//
// Call the returned cleanup function when the result is known. Closing
// the underlying [os.File] is safe during concurrent reads. A canceled
// parser may see [fs.ErrClosed] even for an entry it already opened.
func Open(filename string) (fs.FS, func() error, error) {
	//gosec:disable G304,G703 -- Obey users' intentions.
	file, err := os.Open(filename)
	if err != nil {
		return nil, nil, fmt.Errorf("opening zip: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, nil, fmt.Errorf("reading zip: %w", err)
	}
	fsys, err := readZipFS(file, info.Size())
	if err != nil {
		_ = file.Close()
		if errors.Is(err, zip.ErrFormat) {
			return nil, nil, fmt.Errorf("invalid zip: %w", err)
		}
		return nil, nil, fmt.Errorf("reading zip: %w", err)
	}
	return fsys, file.Close, nil
}

func readZipFS(file io.ReaderAt, size int64) (fs.FS, error) {
	// An out-of-range ZIP64 offset is malformed input. Keep it from
	// reaching the OS as a negative seek and looking like an I/O failure.
	src := &localReader{ReaderAt: io.NewSectionReader(file, 0, size), indexing: true}
	fsys, err := indexArchive(src, size)
	// Once published, the filesystem can serve concurrent file reads.
	src.indexing = false
	if src.readErr != nil {
		return nil, src.readErr
	}
	return fsys, err
}

func indexArchive(src *localReader, size int64) (fs.FS, error) {
	zr, err := zipReader(src, size)
	// WordPress retries the whole archive. Reopening it also discards
	// any names decoded before the first inconsistent entry.
	fallback := err != nil || !consistentDirectory(src, size, zr) || !decodeNames(src, zr.File)
	if src.readErr != nil {
		return nil, src.readErr
	}
	if fallback {
		zr, err = pclZipReader(src, size)
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			// Check the local header even for entries WordPress will skip.
			if _, err = f.DataOffset(); err != nil {
				return nil, zip.ErrFormat
			}
		}
	}
	zr.File, err = indexEntries(zr.File, fallback)
	if err != nil {
		return nil, err
	}
	return packageRoot(zr)
}

func packageRoot(zr *zip.Reader) (fs.FS, error) {
	if len(zr.File) == 0 {
		return nil, zip.ErrFormat
	}

	// Like WP_Upgrader::install_package(), descend only for a single directory.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L845-L861
	archive := zipfs.New(zr)
	entries, err := fs.ReadDir(afero.NewIOFS(archive), ".")
	if err != nil {
		return nil, fmt.Errorf("reading zip: %w", err)
	}
	if len(entries) == 1 && entries[0].IsDir() {
		// PclZip preserves the raw directory bytes, which may be CP437.
		// Select the root before io/fs requires valid UTF-8 paths.
		archive = afero.NewBasePathFs(archive, entries[0].Name())
	}
	return packageFS{afero.NewIOFS(archive)}, nil
}

// PclZip preserves filename bytes. Allow a raw basename returned by
// ReadDir even when io/fs would reject its encoding.
type packageFS struct{ archive afero.IOFS }

func (p packageFS) Open(name string) (fs.File, error) {
	if !utf8.ValidString(name) && !strings.Contains(name, "/") {
		f, err := p.archive.Fs.Open(name)
		if err != nil {
			return nil, fmt.Errorf("opening raw zip entry: %w", err)
		}
		return f, nil
	}
	f, err := p.archive.Open(name)
	if err != nil {
		return nil, fmt.Errorf("opening zip entry: %w", err)
	}
	return f, nil
}

func pclZipName(raw string) string {
	// PclZip reduces path components before WordPress filters metadata.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-pclzip.php#L3249-L3257
	// Clean relative to preserve unmatched parents. PclZip leaves a rooted
	// path unchanged if reduction would cross the root, so validation can
	// still reject it.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-pclzip.php#L5433-L5496
	name := path.Clean(strings.TrimLeft(raw, "/"))
	if strings.HasPrefix(raw, "/") {
		if name == ".." || strings.HasPrefix(name, "../") {
			return raw
		}
		name = "/" + name
	}
	base := path.Base(raw)
	if strings.HasSuffix(raw, "/") || base == "." || base == ".." {
		return name + "/"
	}
	return name
}

func indexEntries(files []*zip.File, fallback bool) ([]*zip.File, error) {
	entries := make([]*zip.File, 0, len(files))
	for _, f := range files {
		isDir := strings.HasSuffix(f.Name, "/")
		if fallback {
			// PclZip also honors the DOS directory bit before reducing paths.
			const dosDirectory = 0x10
			isDir = isDir || f.ExternalAttrs&dosDirectory != 0
			f.Name = pclZipName(f.Name)
		}
		if skipZipEntry(f) {
			continue
		}
		// PclZip retains NUL bytes that PHP refuses in filesystem paths.
		if strings.IndexByte(f.Name, 0) >= 0 {
			return nil, zip.ErrFormat
		}
		if isDir {
			f.Name = zipDirectory(f.Name)
			if f.Name == "" {
				continue
			}
		} else if strings.HasSuffix(f.Name, "/") {
			// PclZip reduced a file write to a directory. Only reject it
			// after WordPress has validated the reduced name.
			return nil, zip.ErrFormat
		} else if dir := prepareZipFile(f, fallback); dir != "" {
			entries = append(entries, &zip.File{FileHeader: zip.FileHeader{Name: dir}})
		}
		entries = append(entries, f)
	}

	// WordPress overwrites files in archive order. Afero keeps the first
	// entry at each normalized path, so present the last write first.
	slices.Reverse(entries)
	return entries, validateZipPaths(entries)
}

// prepareZipFile returns any extra directory created before the file write.
func prepareZipFile(f *zip.File, fallback bool) string {
	if !f.Mode().IsRegular() {
		f.SetMode(f.Mode().Perm())
	}
	// dirname() runs before the write path is cleaned. Even a parent
	// ending in ".." requires the preceding directory to exist.
	dir, base := path.Split(f.Name)
	if strings.HasSuffix(strings.TrimRight(dir, "/"), "/..") {
		return zipDirectory(dir)
	}
	if fallback || (base != "." && base != "..") {
		return ""
	}

	// PHP resolves terminal dot components for the file write. WordPress
	// also trims trailing backslashes when preparing the directory, so
	// the write can land beside it. Keep both paths for conflict checks.
	dest := path.Clean(f.Name)
	if !strings.HasSuffix(dest, `\`) || zipDirectory(dir) != zipDirectory(dest) {
		return ""
	}
	f.Name = dest
	return zipDirectory(dir)
}

func zipDirectory(name string) string {
	// untrailingslashit() trims both separators.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-includes/formatting.php#L2901-L2903
	dir := strings.TrimRight(name, `/\`)
	// WordPress creates parents first, so "extra/../" leaves an empty "extra/".
	dir = path.Clean("/" + strings.TrimSuffix(dir, "/.."))
	if dir == "/" {
		return ""
	}
	return strings.TrimPrefix(dir, "/") + "/"
}

func validateZipPaths(entries []*zip.File) error {
	// WordPress creates directories before writing any files. A file cannot
	// replace an explicit directory or a parent needed by another entry.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1881-L1953
	dirs := make(map[string]bool)
	for _, f := range entries {
		// A backslash at the end of a parent name is trimmed during
		// directory creation, leaving the original write path unavailable.
		if strings.Contains(f.Name, `\/`) {
			return zip.ErrFormat
		}
		for dir := path.Dir("/" + f.Name); dir != "/" && !dirs[dir]; dir = path.Dir(dir) {
			dirs[dir] = true
		}
	}
	for _, f := range entries {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		base := path.Base(f.Name)
		if base == "." || base == ".." || dirs[path.Clean("/"+f.Name)] {
			return zip.ErrFormat
		}
	}
	return nil
}

func skipZipEntry(f *zip.File) bool {
	// _unzip_file_ziparchive() checks the raw name before validate_file().
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1803-L1953
	if strings.HasPrefix(f.Name, "__MACOSX/") {
		return true
	}

	// validate_file() rejects drive and UNC paths and allows a single ../
	// only at the end of a longer path.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-includes/functions.php#L6624-L6672
	name := strings.ReplaceAll(f.Name, `\`, "/")
	if strings.HasPrefix(name, "//") || (len(name) > 1 && name[1] == ':') {
		return true
	}
	before, after, found := strings.Cut(name, "../")
	if !found {
		return false
	}
	if before == "" || strings.Trim(after, "/") != "" {
		return true
	}

	// Only entries inside the extracted package can affect its root.
	// Keep unmatched parents visible instead of cleaning against "/".
	return strings.HasPrefix(path.Clean(strings.TrimLeft(f.Name, "/")), "../")
}
