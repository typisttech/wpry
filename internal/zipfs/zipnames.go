package zipfs

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// decodeNames applies ZipArchive names in place. A failed check
// invalidates this reader, including previously decoded names.
func decodeNames(src *localReader, files []*zip.File) bool {
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		raw, flags, extra, ok := src.localHeader(f)
		if !ok {
			return false
		}
		name, valid := effectiveName(f.Name, f.Comment, f.Flags, f.Extra)
		local, localValid := effectiveName(raw, "", flags, extra)
		if !valid || !localValid || name.raw != local.raw {
			return false
		}
		// libzip compares the stored bytes after Unicode Path overrides.
		// It decodes CP437 when indexing names for duplicate detection.
		decoded := decodeZipName(name.raw, name.utf8)
		decoded, _, _ = strings.Cut(decoded, "\x00")
		if seen[decoded] {
			return false
		}
		seen[decoded] = true
		f.Name = decoded
	}
	return true
}

const (
	descriptorFlag = 8
	utf8Flag       = 0x800
)

type headerName struct {
	raw  string
	utf8 bool
}

func effectiveName(raw, comment string, flags uint16, extra []byte) (headerName, bool) {
	raw = strings.ReplaceAll(raw, "\x00", " ")
	if flags&utf8Flag != 0 && (!libzipUTF8(raw) || !libzipUTF8(comment)) {
		return headerName{}, false
	}
	if comment != "" {
		if _, ok := unicodeOverride(comment, extra, 0x6375); !ok {
			return headerName{}, false
		}
	}
	name, ok := unicodeOverride(raw, extra, 0x7075)
	name.utf8 = name.utf8 || flags&utf8Flag != 0
	return name, ok
}

// libzip applies the same consistency rule to Unicode Path and Comment.
// A valid ASCII override must agree with the original bytes.
// https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_dirent.c#L666-L705
func unicodeOverride(raw string, extra []byte, id uint16) (headerName, bool) {
	field, ok := extraField(extra, id)
	if len(field) <= 5 || field[0] != 1 || binary.LittleEndian.Uint32(field[1:]) != crc32.ChecksumIEEE([]byte(raw)) {
		return headerName{raw: raw}, ok
	}
	override := string(field[5:])
	if !libzipUTF8(override) {
		return headerName{raw: raw}, ok
	}
	return headerName{raw: override, utf8: true}, ok && (override == raw || !asciiOnly(override))
}

// libzip 1.11.3 checks these local fields before WordPress can extract.
// https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_open.c#L599-L628
func (r *localReader) consistent(f *zip.File, extra []byte, dataOffset int64) bool {
	h := r.header[:]
	le := binary.LittleEndian
	// Compare the stored DOS fields before time normalization.
	if le.Uint16(h[4:]) > f.ReaderVersion || le.Uint16(h[8:]) != f.Method ||
		le.Uint16(h[10:]) != f.ModifiedTime || le.Uint16(h[12:]) != f.ModifiedDate {
		return false
	}
	size, compressed, ok := localSizes(h, extra)
	if !ok {
		return false
	}
	crc := le.Uint32(h[14:])
	if le.Uint16(h[6:])&descriptorFlag == 0 {
		return crc == f.CRC32 && size == f.UncompressedSize64 && compressed == f.CompressedSize64
	}
	wide := le.Uint32(h[18:]) == math.MaxUint32 || le.Uint32(h[22:]) == math.MaxUint32
	return r.checkDescriptor(f, dataOffset, wide, crc, size, compressed)
}

// With bit 3 set, libzip reads the descriptor after the compressed data,
// even for files that WordPress will skip. Its signature is optional.
// https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_dirent.c#L559-L587
func (r *localReader) checkDescriptor(f *zip.File, start int64, wide bool, crc uint32, size, compressed uint64) bool {
	var buf [24]byte
	if f.CompressedSize64 > math.MaxInt64 {
		return false
	}
	offset := start + int64(f.CompressedSize64)
	if offset < start {
		return false
	}
	if _, err := r.ReadAt(buf[:], offset); err != nil {
		return false
	}
	data := bytes.TrimPrefix(buf[:], []byte("PK\x07\x08"))
	le := binary.LittleEndian
	storedCRC := le.Uint32(data)
	storedCompressed, storedSize := uint64(le.Uint32(data[4:])), uint64(le.Uint32(data[8:]))
	if wide {
		storedCompressed, storedSize = le.Uint64(data[4:]), le.Uint64(data[12:])
	}
	// Nonzero local values must match the descriptor. The descriptor
	// then replaces them for comparison with the central directory.
	return matchesOrZero(crc, storedCRC) && matchesOrZero(storedCRC, f.CRC32) &&
		matchesOrZero(compressed, storedCompressed) && matchesOrZero(storedCompressed, f.CompressedSize64) &&
		matchesOrZero(size, storedSize) && matchesOrZero(storedSize, f.UncompressedSize64)
}

func matchesOrZero[T uint32 | uint64](value, expected T) bool {
	return value == 0 || value == expected
}

// libzip consumes the first ZIP64 slot even if only the compressed
// size uses a sentinel. It reads the second slot only for that sentinel.
func localSizes(h, extra []byte) (uint64, uint64, bool) {
	le := binary.LittleEndian
	size, compressed := uint64(le.Uint32(h[22:])), uint64(le.Uint32(h[18:]))
	const sentinel = 1<<32 - 1
	if size != sentinel && compressed != sentinel {
		return size, compressed, true
	}
	field, _ := extraField(extra, 1)
	used := 8
	if compressed == sentinel {
		used = 16
	}
	if len(field) < used {
		return 0, 0, false
	}
	if size == sentinel {
		size = le.Uint64(field)
	}
	if compressed == sentinel {
		compressed = le.Uint64(field[8:])
	}
	return size, compressed, len(field) == used || matchingZip64Fields(field, size, compressed)
}

// libzip also accepts a full record if both sizes agree and the local
// header's offset and optional disk number are zero.
func matchingZip64Fields(field []byte, size, compressed uint64) bool {
	le := binary.LittleEndian
	return (len(field) == 24 || len(field) == 28) && le.Uint64(field) == size &&
		le.Uint64(field[8:]) == compressed && len(bytes.Trim(field[16:], "\x00")) == 0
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

func asciiOnly(s string) bool {
	for i := range len(s) {
		if s[i] >= 128 {
			return false
		}
	}
	return true
}

func legacyControl(r rune) bool {
	return r < 32 && r != '\t' && r != '\r' && r != '\n'
}

func decodeZipName(raw string, explicit bool) string {
	if explicit || libzipUTF8(raw) && (!asciiOnly(raw) || strings.IndexFunc(raw, legacyControl) < 0) {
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

// libzip 1.11.3 checks lead and continuation bytes, even for overlong
// sequences that Go rejects. Use this only to select the ZIP encoding.
// https://github.com/nih-at/libzip/blob/v1.11.3/lib/zip_utf-8.c#L100-L198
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
		case b < 128:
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

	indexing bool
	readErr  error
	capture  bool
	offset   int64
	header   [30]byte
}

func (r *localReader) ReadAt(p []byte, off int64) (int, error) {
	if r.readErr != nil {
		return 0, r.readErr
	}
	n, err := r.ReaderAt.ReadAt(p, off)
	// Some archive/zip probes ignore read errors. Preserve the first I/O
	// failure across all checks, including the fallback directory scan.
	if r.indexing && err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		r.readErr = err
	}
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
	if _, err := r.ReadAt(fields, start); err != nil {
		return "", 0, nil, false
	}
	return string(fields[:size]), le.Uint16(r.header[6:]), fields[size:], r.consistent(f, fields[size:], end)
}
