package wpry

import (
	"fmt"
	"io"
	"strings"
	"sync"
)

const headerLimit = 8 << 10 // 8 KiB

// Reuse a fixed buffer for the bounded read.
// Only the converted string outlives the call.
var headerBuffers = sync.Pool{ //nolint:gochecknoglobals
	New: func() any { return new([headerLimit]byte) },
}

func read(r io.Reader) (string, error) {
	buf := headerBuffers.Get().(*[headerLimit]byte) //nolint:forcetypeassert
	// Short reads only expose the first 512 bytes. A reader can use all of
	// the space it receives as scratch, so clear the entire exposed window.
	window := buf[:512:512]
	defer func() {
		clear(window)
		headerBuffers.Put(buf)
	}()

	// Keep errors returned alongside the last bytes, even at the limit.
	b := buf[:0]
	for len(b) < headerLimit {
		if len(b) == len(window) {
			window = buf[:]
		}
		n, err := r.Read(window[len(b):])
		b = buf[:len(b)+n]
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading headers: %w", err)
		}
	}

	if len(b) == 0 {
		return "", nil
	}
	if len(b) == headerLimit {
		b = trimPartialRune(b)
	}
	// Normalize CR to LF like WordPress.
	return strings.ReplaceAll(string(convertToUTF8(b)), "\r", "\n"), nil
}

type header struct {
	name string
	dst  *string
}

// extractHeaders collects all requested fields in one pass after a quick
// check for a possible name. It consumes the supplied slice as it goes.
// The first field is the required name. The first occurrence of each
// field wins, even when its value is empty after cleanup.
func extractHeaders(s string, fields []header) {
	if !mayHaveName(s, fields[0].name) {
		return
	}
	required := fields[0].dst
	for len(fields) > 0 {
		before, after, ok := strings.Cut(s, ":")
		if !ok {
			return
		}
		// Skip lines without colons and keep the rest of the value intact.
		key := headerName(before[strings.LastIndexByte(before, '\n')+1:])
		value, rest, _ := strings.Cut(after, "\n")
		s = rest

		for i, field := range fields {
			if strings.EqualFold(key, field.name) {
				*field.dst = cleanupHeaderComment(value)
				if field.dst == required && *required == "" {
					return
				}
				fields[i] = fields[len(fields)-1]
				fields = fields[:len(fields)-1]
				break
			}
		}
	}
}

// Skip optional fields in unrelated files, especially CSS with many colons.
// All case variants of "Plugin Name" and "Theme Name" have the same byte
// length. Other fields can have Unicode variants of different lengths.
func mayHaveName(s, suffix string) bool {
	for {
		before, after, ok := strings.Cut(s, ":")
		if !ok {
			return false
		}
		if len(before) >= len(suffix) && strings.EqualFold(before[len(before)-len(suffix):], suffix) {
			return true
		}
		s = after
	}
}

// Only spaces and tabs may precede the optional PHP opening tag.
func headerName(key string) string {
	key = strings.TrimLeft(key, " \t")
	const tag = "<?php"
	if len(key) >= len(tag) && strings.EqualFold(key[:len(tag)], tag) {
		key = key[len(tag):]
	}
	return strings.TrimLeft(key, " \t/*#@")
}

// cleanupHeaderComment removes comment terminators (*/ or ?>) and all following
// content on the same line, then trims surrounding whitespace.
//
// It mirrors WordPress [_cleanup_header_comment] function.
//
// [_cleanup_header_comment]: https://developer.wordpress.org/reference/functions/_cleanup_header_comment/
func cleanupHeaderComment(s string) string {
	s = strings.TrimSpace(s)

	// Remove comment terminators (*/ or ?>) and all following content,
	// mirroring WordPress _cleanup_header_comment semantics.
	// Two passes: first */ then ?>. If */ precedes ?>, the second pass is a
	// no-op; if ?> precedes */, the first pass truncates at */ and the second
	// pass then removes the exposed ?>.
	for _, term := range []string{"*/", "?>"} {
		if before, _, found := strings.Cut(s, term); found {
			s = strings.TrimRight(before, " \t")
		}
	}

	return strings.TrimSpace(s)
}
