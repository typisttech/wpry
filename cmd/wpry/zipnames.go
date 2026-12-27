package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// zipArchiveNames returns nil when filename consistency checks fail.
// WordPress then retries with PclZip using the original archive names.
func zipArchiveNames(src io.ReaderAt, files []*zip.File) []string {
	names := make([]string, len(files))
	seen := make(map[string]bool, len(files))
	for i, f := range files {
		local, ok := localZipExtra(src, f)
		if !ok || (f.Flags&0x800 != 0 && !utf8.ValidString(f.Name)) {
			return nil
		}
		name := zipHeaderName(f.Name, f.Extra)
		if name != zipHeaderName(f.Name, local) {
			return nil
		}
		// ZipArchive rejects conflicting ASCII names in the Unicode Path
		// field, but accepts a non-ASCII UTF-8 spelling.
		if name != f.Name && utf8.RuneCountInString(name) == len(name) {
			return nil
		}
		name = decodeZipName(name)
		if seen[name] {
			return nil
		}
		seen[name] = true
		names[i] = name
	}
	return names
}

func zipHeaderName(raw string, extra []byte) string {
	// Info-ZIP Unicode Path (APPNOTE 4.6.9) is authoritative only when
	// its checksum matches the original filename.
	for len(extra) >= 4 {
		id := binary.LittleEndian.Uint16(extra)
		size := int(binary.LittleEndian.Uint16(extra[2:]))
		if size > len(extra)-4 {
			break
		}
		field := extra[4 : 4+size]
		extra = extra[4+size:]
		if id == 0x7075 && len(field) > 5 && field[0] == 1 &&
			binary.LittleEndian.Uint32(field[1:]) == crc32.ChecksumIEEE([]byte(raw)) && utf8.Valid(field[5:]) {
			return string(field[5:])
		}
	}
	return raw
}

func decodeZipName(raw string) string {
	if utf8.ValidString(raw) && strings.IndexFunc(raw, legacyControl) < 0 {
		return raw
	}
	// libzip also uses the original IBM display glyphs for control bytes.
	// Tab, newline and carriage return retain their usual meanings.
	const glyphs = "\x00☺☻♥♦♣♠•◘\t\n♂♀\r♫☼►◄↕‼¶§▬↨↑↓→←∟↔▲▼"
	var name strings.Builder
	for i := range len(raw) {
		if raw[i] < 32 {
			name.WriteRune([]rune(glyphs)[raw[i]])
		} else {
			name.WriteRune(charmap.CodePage437.DecodeByte(raw[i]))
		}
	}
	return name.String()
}

func legacyControl(r rune) bool {
	return r < 32 && r != '\t' && r != '\n' && r != '\r'
}

// localZipExtra finds the local header ending at DataOffset. Its extra
// fields can differ in length from the central directory's (APPNOTE 4.3.7).
func localZipExtra(src io.ReaderAt, f *zip.File) ([]byte, bool) {
	offset, err := f.DataOffset()
	if err != nil {
		return nil, false
	}
	const fixed = 30
	const maxExtra = 1<<16 - 1
	size := fixed + len(f.Name)
	if offset < int64(size) {
		return nil, false
	}
	// Try the central directory's extra length before reading a full window.
	for _, length := range []int{len(f.Extra), maxExtra} {
		n := min(offset, int64(size+length))
		buf := make([]byte, n)
		if _, err := src.ReadAt(buf, offset-n); err != nil {
			return nil, false
		}
		for end := len(buf) - size + 4; end >= 4; {
			i := bytes.LastIndex(buf[:end], []byte("PK\x03\x04"))
			if i < 0 {
				break
			}
			h := buf[i:]
			if int(binary.LittleEndian.Uint16(h[26:])) == len(f.Name) &&
				int(binary.LittleEndian.Uint16(h[28:])) == len(h)-size &&
				string(h[fixed:size]) == f.Name {
				return h[size:], true
			}
			end = i
		}
	}
	return nil, false
}
