package main

import (
	"archive/zip"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/spf13/afero"
	"github.com/spf13/afero/zipfs"
)

// openZipFS lets WPry read headers from the same file WordPress would
// extract. WPry reports paths relative to the selected package root.
// For example, ./example/main.php can appear as main.php when example/
// is the sole root entry. If several entries resolve to that file, its
// contents must come from the last entry WordPress writes.
func openZipFS(filename string) (fs.FS, func() error, error) {
	//gosec:disable G304,G703 -- Obey users' intentions.
	file, err := os.Open(filename)
	if err != nil {
		return nil, nil, err
	}
	fsys, err := readZipFS(file)
	if err != nil {
		_ = file.Close()
		return nil, nil, err
	}
	return fsys, file.Close, nil
}

func readZipFS(file *os.File) (fs.FS, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(file, info.Size())
	if err != nil {
		return nil, err
	}
	zr.File, err = extractedZipEntries(file, zr.File)
	if err != nil {
		return nil, err
	}
	if len(zr.File) == 0 {
		// Afero's ZIP filesystem has no root directory for an empty archive.
		return zr, nil
	}

	// Like WP_Upgrader::install_package(), descend only for a single directory.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/class-wp-upgrader.php#L845-L861
	archive := zipfs.New(zr)
	entries, err := fs.ReadDir(afero.NewIOFS(archive), ".")
	if err != nil {
		return nil, err
	}
	if len(entries) == 1 && entries[0].IsDir() {
		// PclZip preserves the raw directory bytes, which may be CP437.
		// Select the root before io/fs requires valid UTF-8 paths.
		archive = afero.NewBasePathFs(archive, entries[0].Name())
	}
	return afero.NewIOFS(archive), nil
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

func extractedZipEntries(src io.ReaderAt, files []*zip.File) ([]*zip.File, error) {
	// If decoded names fail ZipArchive's consistency check,
	// unzip_file() retries the entire archive with PclZip.
	// https://github.com/WordPress/wordpress-develop/blob/680ea1425b8004e8df3e10adf0fa62f8a12489b8/src/wp-admin/includes/file.php#L1770-L1781
	names := zipArchiveNames(src, files)
	fallback := names == nil
	entries := make([]*zip.File, 0, len(files))
	for i, f := range files {
		if !fallback {
			f.Name = names[i]
		}
		isDir := strings.HasSuffix(f.Name, "/")
		if fallback {
			// PclZip reports the DOS directory flag separately from the name.
			const dosDirectory = 0x10
			isDir = isDir || f.ExternalAttrs&dosDirectory != 0
			f.Name = pclZipName(f.Name)
		}
		if skipZipEntry(f) {
			continue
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
