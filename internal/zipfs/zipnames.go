package zipfs

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// zipArchiveNames returns nil when filename consistency checks fail.
// WordPress then retries with PclZip using the original archive names.
func zipArchiveNames(src *localReader, files []*zip.File) ([]string, error) {
	names := make([]string, len(files))
	seen := make(map[string]bool, len(files))
	for i, f := range files {
		raw, flags, extra, ok := src.localHeader(f)
		if !ok {
			// Both extractors need a readable local header, even after a duplicate.
			return nil, zip.ErrFormat
		}
		if names == nil {
			continue
		}
		name, valid := effectiveName(f.Name, f.Comment, f.Flags, f.Extra)
		local, localValid := effectiveName(raw, "", flags, extra)
		// libzip compares the stored bytes after Unicode Path overrides.
		// It decodes CP437 when indexing names for duplicate detection.
		decoded := decodeZipName(name)
		if !valid || !localValid || name != local || !src.consistent(f, extra) || seen[decoded] {
			names = nil
			continue
		}
		seen[decoded] = true
		names[i] = decoded
	}
	return names, nil
}

func effectiveName(raw, comment string, flags uint16, extra []byte) (string, bool) {
	const utf8Flag = 0x800
	raw = strings.ReplaceAll(raw, "\x00", " ")
	if flags&utf8Flag != 0 && (!libzipUTF8(raw) || !libzipUTF8(comment)) {
		return "", false
	}
	field, ok := extraField(extra, 0x7075)
	return zipHeaderName(raw, field), ok
}

// libzip 1.9.2 checks these local fields before WordPress can extract.
// https://github.com/nih-at/libzip/blob/v1.9.2/lib/zip_open.c#L482-L499
func (r *localReader) consistent(f *zip.File, extra []byte) bool {
	h := r.header[:]
	le := binary.LittleEndian
	// ModTime normalizes DOS overflow like libzip's mktime. Modified
	// can instead contain the extended timestamp from an extra field.
	local := zip.FileHeader{ModifiedTime: le.Uint16(h[10:]), ModifiedDate: le.Uint16(h[12:])} //nolint:staticcheck
	if le.Uint16(h[4:]) > f.ReaderVersion || le.Uint16(h[8:]) != f.Method || !local.ModTime().Equal(f.ModTime()) {
		return false
	}
	return consistentSizes(f, h, extra)
}

func consistentSizes(f *zip.File, h, extra []byte) bool {
	le := binary.LittleEndian
	// Writers can defer the CRC and sizes to a data descriptor.
	const descriptor = 8
	crc := le.Uint32(h[14:])
	size, compressed := localSizes(h, extra)
	if le.Uint16(h[6:])&descriptor != 0 && crc == 0 && size == 0 && compressed == 0 {
		return true
	}
	return crc == f.CRC32 && size == f.UncompressedSize64 && compressed == f.CompressedSize64
}

// A ZIP64 local header reserves both sizes, even when the central
// directory uses 32-bit sizes for the same entry.
func localSizes(h, extra []byte) (uint64, uint64) {
	le := binary.LittleEndian
	size, compressed := uint64(le.Uint32(h[22:])), uint64(le.Uint32(h[18:]))
	const sentinel = 1<<32 - 1
	if size != sentinel && compressed != sentinel {
		return size, compressed
	}
	if field, _ := extraField(extra, 1); len(field) >= 16 {
		if size == sentinel {
			size = le.Uint64(field)
		}
		if compressed == sentinel {
			compressed = le.Uint64(field[8:])
		}
	}
	return size, compressed
}

func zipHeaderName(raw string, field []byte) string {
	// Info-ZIP Unicode Path (APPNOTE 4.6.9) is authoritative only when
	// its checksum matches the original filename.
	if len(field) <= 5 || field[0] != 1 || binary.LittleEndian.Uint32(field[1:]) != crc32.ChecksumIEEE([]byte(raw)) {
		return raw
	}
	if !libzipUTF8(string(field[5:])) {
		return raw
	}
	return string(field[5:])
}

// Check every field, including those after the first matching ID.
// The libzip parser accepts up to three trailing zero bytes for alignment.
func extraField(extra []byte, want uint16) ([]byte, bool) {
	var field []byte
	for len(extra) >= 4 {
		id := binary.LittleEndian.Uint16(extra)
		size := int(binary.LittleEndian.Uint16(extra[2:]))
		if size > len(extra)-4 {
			return nil, false
		}
		if id == want && field == nil {
			field = extra[4 : 4+size]
		}
		extra = extra[4+size:]
	}
	return field, len(bytes.Trim(extra, "\x00")) == 0
}

func decodeZipName(raw string) string {
	if libzipUTF8(raw) {
		return raw
	}
	// libzip also uses the original IBM display glyphs for control bytes.
	// Tab, newline and carriage return become glyphs only in legacy names.
	const glyphs = "\x00☺☻♥♦♣♠•◘○◙♂♀♪♫☼►◄↕‼¶§▬↨↑↓→←∟↔▲▼"
	var name strings.Builder
	for i := range len(raw) {
		switch {
		case raw[i] < 32:
			name.WriteRune([]rune(glyphs)[raw[i]])
		case raw[i] == 0x7f:
			name.WriteRune('⌂')
		default:
			name.WriteRune(charmap.CodePage437.DecodeByte(raw[i]))
		}
	}
	return name.String()
}

// libzip 1.9.2 checks lead and continuation bytes, even for overlong
// sequences that Go rejects. Use this only to select the ZIP encoding.
// https://github.com/nih-at/libzip/blob/v1.9.2/lib/zip_utf-8.c#L112-L147
func libzipUTF8(s string) bool {
	remaining := 0
	for i := range len(s) {
		b := s[i]
		if remaining > 0 {
			if b&0xc0 != 0x80 {
				return false
			}
			remaining--
			continue
		}
		switch {
		case b >= 32 && b < 128, b == '\t', b == '\n', b == '\r':
		case b&0xe0 == 0xc0:
			remaining = 1
		case b&0xf0 == 0xe0:
			remaining = 2
		case b&0xf8 == 0xf0:
			remaining = 3
		default:
			return false
		}
	}
	return remaining == 0
}

// archive/zip exposes central fields only. DataOffset reads the fixed
// local header at the offset resolved by archive/zip, including ZIP64 and
// self-extracting prefixes. Record that read during indexing so signatures
// embedded in payloads or extra fields cannot masquerade as local headers.
type localReader struct {
	io.ReaderAt

	capture bool
	offset  int64
	header  [30]byte
}

func (r *localReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := r.ReaderAt.ReadAt(p, off)
	if r.capture && n >= len(r.header) {
		r.offset = off
		copy(r.header[:], p)
	}
	return n, err //nolint:wrapcheck // archive/zip compares io.EOF directly.
}

func (r *localReader) localHeader(f *zip.File) (string, uint16, []byte, bool) {
	r.offset = -1
	r.capture = true
	end, err := f.DataOffset()
	r.capture = false
	start := r.offset + int64(len(r.header))
	le := binary.LittleEndian
	size := int(le.Uint16(r.header[26:]))
	total := size + int(le.Uint16(r.header[28:]))
	if err != nil || r.offset < 0 || end-start != int64(total) {
		return "", 0, nil, false
	}
	fields := make([]byte, total)
	if _, err := r.ReaderAt.ReadAt(fields, start); err != nil {
		return "", 0, nil, false
	}
	return string(fields[:size]), le.Uint16(r.header[6:]), fields[size:], true
}

// Go compensates for prepended bytes when it locates the central directory.
// WordPress needs the recorded offset to work. Only ZipArchive can follow
// a ZIP64 locator when the ordinary offset is a sentinel.
func checkDirectory(src io.ReaderAt, size int64, comment string, fallback bool) error {
	const endSize = 22
	var end [endSize]byte
	pos := size - endSize - int64(len(comment))
	if _, err := src.ReadAt(end[:], pos); err != nil {
		return zip.ErrFormat
	}
	if string(end[:4]) != "PK\x05\x06" {
		// Some archives have trailing data. Locate the same record as Go.
		tail := make([]byte, min(size, 65535+endSize))
		if _, err := src.ReadAt(tail, size-int64(len(tail))); err != nil {
			return zip.ErrFormat
		}
		i := bytes.LastIndex(tail[:len(tail)-endSize+4], []byte("PK\x05\x06"))
		if i < 0 {
			return zip.ErrFormat
		}
		copy(end[:], tail[i:])
	}
	offset := binary.LittleEndian.Uint32(end[16:])
	if offset == 1<<32-1 && !fallback {
		return nil
	}
	var signature [4]byte
	if _, err := src.ReadAt(signature[:], int64(offset)); err != nil || string(signature[:]) != "PK\x01\x02" {
		return zip.ErrFormat
	}
	return nil
}
