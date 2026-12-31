package zipfs

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
)

const endSize = 22

// No entries reach the host filesystem. Apply WordPress validation even
// when Go flags a leading slash or a backslash as insecure.
func zipReader(src io.ReaderAt, size int64) (*zip.Reader, error) {
	zr, err := zip.NewReader(src, size)
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, zip.ErrFormat
	}
	return zr, nil
}

// unzip_file retries the entire archive when ZipArchive cannot open it.
func packageReader(src *localReader, size int64) (*zip.Reader, []string, error) {
	zr, err := zipReader(src, size)
	if err == nil && consistentDirectory(src, size, zr) {
		if names := zipArchiveNames(src, zr.File); names != nil {
			return zr, names, nil
		}
	}
	fallback, err := pclZipReader(src, size)
	if err != nil {
		return nil, nil, err
	}
	for _, f := range fallback.File {
		if _, err := f.DataOffset(); err != nil {
			return nil, nil, zip.ErrFormat
		}
	}
	return fallback, nil, nil
}

func readRecord(src io.ReaderAt, pos int64, record []byte, signature string) bool {
	_, err := src.ReadAt(record, pos)
	return err == nil && string(record[:4]) == signature
}

// Go can compensate for a prefix or ignore trailing data. ZipArchive
// checks the recorded position and expects the comment to end at EOF.
func consistentDirectory(src io.ReaderAt, size int64, zr *zip.Reader) bool {
	var end [endSize]byte
	pos := size - endSize - int64(len(zr.Comment))
	if !readRecord(src, pos, end[:], "PK\x05\x06") {
		return false
	}
	// A conflicting ordinary size can include the ZIP64 records and look
	// consistent on its own. Check the locator before trusting that size.
	var locator [20]byte
	loc := pos - int64(len(locator))
	if loc >= 0 && readRecord(src, loc, locator[:], "PK\x06\x07") {
		return consistentZIP64(src, loc, locator[:], end[:], uint64(len(zr.File)))
	}
	le := binary.LittleEndian
	offset, length := le.Uint32(end[16:]), le.Uint32(end[12:])
	return int64(offset)+int64(length) == pos && le.Uint32(end[4:]) == 0 &&
		le.Uint16(end[8:]) == le.Uint16(end[10:]) && int(le.Uint16(end[10:])) == len(zr.File)
}

// Even when only the count overflows, the central directory ends at
// the ZIP64 end record. Its locator precedes the ordinary end record.
func consistentZIP64(src io.ReaderAt, loc int64, locator, end []byte, count uint64) bool {
	var wide [56]byte
	le := binary.LittleEndian
	if loc < int64(len(wide)) || le.Uint32(locator[16:]) != 1 {
		return false
	}
	at := le.Uint64(locator[8:])
	if at > math.MaxInt64 || at > uint64(loc)-uint64(len(wide)) {
		return false
	}
	if !readRecord(src, int64(at), wide[:], "PK\x06\x06") {
		return false
	}
	if le.Uint64(wide[4:]) != uint64(loc)-at-12 || le.Uint64(wide[16:]) != 0 {
		return false
	}
	if le.Uint64(wide[24:]) != count || le.Uint64(wide[32:]) != count {
		return false
	}
	return matchingDirectoryFields(end, at, count, le.Uint64(wide[40:]), le.Uint64(wide[48:]))
}

// A ZIP64 end record replaces only sentinel values. All other fields
// must agree with the ordinary record before ZipArchive can open it.
// https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_open.c#L931-L934
func matchingDirectoryFields(end []byte, at, count, size, offset uint64) bool {
	le := binary.LittleEndian
	if offset > at || size != at-offset {
		return false
	}
	for i, expected := range []uint64{0, 0, count, count} {
		if field := le.Uint16(end[4+2*i:]); field != math.MaxUint16 && uint64(field) != expected {
			return false
		}
	}
	for i, expected := range []uint64{size, offset} {
		if field := le.Uint32(end[12+4*i:]); field != math.MaxUint32 && uint64(field) != expected {
			return false
		}
	}
	return true
}

// PclZip first tries the final 22 bytes. Otherwise it searches forward
// through the last 65,557 bytes. The first signature can belong to a
// different directory than the one archive/zip selected by searching back.
func pclZipEnd(src io.ReaderAt, size int64) ([]byte, error) {
	if size < endSize {
		return nil, zip.ErrFormat
	}
	tail := make([]byte, min(size, 65535+endSize))
	if _, err := src.ReadAt(tail, size-int64(len(tail))); err != nil {
		return nil, zip.ErrFormat
	}
	const signature = "PK\x05\x06"
	end := tail[len(tail)-endSize:]
	if string(end[:4]) == signature {
		return end, nil
	}
	i := bytes.Index(tail, []byte(signature))
	if i < 0 || i > len(tail)-endSize {
		return nil, zip.ErrFormat
	}
	return tail[i : i+endSize], nil
}

// PclZip reads exactly count records at the 32-bit offset. Present
// archive/zip with an end record immediately after those records so it
// cannot include later entries or rebase an invalid directory offset.
func pclZipReader(src io.ReaderAt, size int64) (*zip.Reader, error) {
	end, err := pclZipEnd(src, size)
	if err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	count := le.Uint16(end[10:])
	start := int64(le.Uint32(end[16:]))
	pos := start
	var h [46]byte
	for range count {
		if !readRecord(src, pos, h[:], "PK\x01\x02") {
			return nil, zip.ErrFormat
		}
		// PclZip seeks to the raw 32-bit local offset. A ZIP64
		// replacement can make an unreadable entry appear valid to Go.
		var signature [4]byte
		if !readRecord(src, int64(le.Uint32(h[42:])), signature[:], "PK\x03\x04") {
			return nil, zip.ErrFormat
		}
		pos += int64(len(h)) + int64(le.Uint16(h[28:])) + int64(le.Uint16(h[30:])) + int64(le.Uint16(h[32:]))
	}
	length := pos - start
	if count == 0 || pos > size || length < 0 || length > 1<<32-1 {
		return nil, zip.ErrFormat
	}
	view := &directoryView{src: src, pos: pos}
	copy(view.end[:], end)
	le.PutUint32(view.end[12:], uint32(length))
	le.PutUint16(view.end[20:], 0)
	zr, err := zipReader(view, pos+endSize)
	// File reads must see the original bytes, including any data beyond
	// the selected directory.
	view.indexed = true
	return zr, err
}

type directoryView struct {
	indexed bool
	src     io.ReaderAt
	pos     int64
	end     [endSize]byte
}

func (v *directoryView) ReadAt(p []byte, off int64) (int, error) {
	if v.indexed {
		return v.src.ReadAt(p, off) //nolint:wrapcheck // Preserve io.EOF.
	}
	if off >= v.pos+endSize {
		return 0, io.EOF
	}
	n := 0
	if off < v.pos {
		var err error
		n, err = v.src.ReadAt(p[:min(int64(len(p)), v.pos-off)], off)
		if err != nil || n == len(p) {
			return n, err //nolint:wrapcheck // archive/zip compares io.EOF directly.
		}
	}
	n += copy(p[n:], v.end[off+int64(n)-v.pos:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
