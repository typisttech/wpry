package zipfs

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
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
	return indexEntries(zr.File, fallback)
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

func indexEntries(files []*zip.File, fallback bool) (fs.FS, error) {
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

	return packageRoot(entries)
}

// prepareZipFile returns any extra directory created before the file write.
func prepareZipFile(f *zip.File, fallback bool) string {
	// Descriptor checks already determined which extractor to use. Do not
	// let archive/zip reject the selected file over the same metadata at EOF.
	f.Flags &^= descriptorFlag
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
