package zipfs

import (
	"archive/zip"
	"errors"
	"fmt"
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
func Open(filename string) (fs.FS, func() error, error) {
	//gosec:disable G304,G703 -- Obey users' intentions.
	file, err := os.Open(filename)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid zip: %w", err)
	}
	fsys, err := readZipFS(file)
	if err != nil {
		_ = file.Close()
		return nil, nil, fmt.Errorf("invalid zip: %w", err)
	}
	return fsys, file.Close, nil
}

func readZipFS(file *os.File) (fs.FS, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("reading zip: %w", err)
	}
	src := &localReader{ReaderAt: file}
	zr, err := zip.NewReader(src, info.Size())
	// No entries reach the host filesystem. Apply WordPress validation even
	// when Go flags a leading slash or a backslash as insecure.
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, fmt.Errorf("%w", err)
	}
	zr.File, err = extractedZipEntries(src, zr, info.Size())
	if err != nil {
		return nil, fmt.Errorf("reading zip: %w", err)
	}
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

func extractedZipEntries(src *localReader, zr *zip.Reader, size int64) ([]*zip.File, error) {
	files := zr.File
	// If decoded names fail ZipArchive's consistency check,
	// unzip_file() retries the entire archive with PclZip.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1770-L1781
	names, err := zipArchiveNames(src, files)
	if err != nil {
		return nil, err
	}
	fallback := names == nil
	if err := checkDirectory(src, size, zr.Comment, fallback); err != nil {
		return nil, err
	}
	entries := make([]*zip.File, 0, len(files))
	for i, f := range files {
		isDir := resolveEntry(f, names, i)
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

// resolveEntry sets the name WordPress validates and reports whether
// the extractor treats this entry as a directory.
func resolveEntry(f *zip.File, names []string, i int) bool {
	if names != nil {
		f.Name = names[i]
		return strings.HasSuffix(f.Name, "/")
	}
	// PclZip also honors the DOS directory flag before reducing paths.
	const dosDirectory = 0x10
	isDir := strings.HasSuffix(f.Name, "/") || f.ExternalAttrs&dosDirectory != 0
	f.Name = pclZipName(f.Name)
	return isDir
}

// prepareZipFile returns any extra directory created before the file write.
func prepareZipFile(f *zip.File, fallback bool) string {
	if !f.Mode().IsRegular() {
		f.SetMode(f.Mode().Perm())
	}
	// dirname() runs before the write path is cleaned. Even a parent
	// ending in ".." requires the preceding directory to exist.
	dir, _ := path.Split(f.Name)
	if strings.HasSuffix(strings.TrimRight(dir, "/"), "/..") {
		return zipDirectory(dir)
	}
	if fallback || (path.Base(f.Name) != "." && path.Base(f.Name) != "..") {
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
