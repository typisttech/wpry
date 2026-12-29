package wpry

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
	"golang.org/x/text/encoding/unicode/utf32"
	"golang.org/x/text/transform"
)

// encoders returns a map of encoders used by tests.
func encoders() map[string]encoding.Encoding {
	return map[string]encoding.Encoding{
		"UTF-8":       encoding.Nop, // Original should be in UTF-8.
		"UTF-16BE":    unicode.UTF16(unicode.BigEndian, unicode.UseBOM),
		"UTF-16LE":    unicode.UTF16(unicode.LittleEndian, unicode.UseBOM),
		"UTF-32BE":    utf32.UTF32(utf32.BigEndian, utf32.UseBOM),
		"UTF-32LE":    utf32.UTF32(utf32.LittleEndian, utf32.UseBOM),
		"Windows1252": charmap.Windows1252,
		"ISO8859_1":   charmap.ISO8859_1,
	}
}

func encodeReader(t *testing.T, r io.Reader, charset string) io.Reader {
	t.Helper()

	enc, ok := encoders()[charset]
	if !ok {
		t.Fatalf("unknown charset %q", charset)
	}
	return transform.NewReader(r, enc.NewEncoder())
}

func TestConvertToUTF8(t *testing.T) {
	t.Parallel()

	for cs := range encoders() {
		t.Run(cs, func(t *testing.T) {
			t.Parallel()

			want := []byte("foo bar baz qux")
			r := encodeReader(t, bytes.NewReader(want), cs)
			b, err := io.ReadAll(r)
			if err != nil {
				t.Fatalf("io.ReadAll() unexpected error = %v", err)
			}

			got := convertToUTF8(b)

			if !reflect.DeepEqual(got, want) {
				t.Errorf("convertToUTF8() = %q, want %q", got, want)
			}
		})
	}
}

func TestConvertToUTF8_UnrecognizedEncoding(t *testing.T) {
	t.Parallel()

	// Create an input that's invalid UTF-8 and unlikely to be decoded into
	// valid UTF-8 by Windows-1252 / ISO-8859-1. Use a short sequence of
	// control bytes including NUL and uncommon sequences.
	want := []byte{0x00, 0x80, 0x81, 0xFF}

	got := convertToUTF8(want)

	if !bytes.Equal(got, want) {
		t.Errorf("convertToUTF8() = %q, want %q", got, want)
	}
}

func TestTryDecode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		content string
		wantOK  bool
	}{
		{name: "valid Unicode and whitespace", content: "Café 😀\t\r\n", wantOK: true},
		{name: "invalid UTF-8", content: "\xff\xfe\xff"},
		{name: "replacement rune", content: "Caf\uFFFD"},
		{name: "NUL", content: "foo\x00bar"},
		{name: "noncharacter range beginning", content: "\uFDD0"},
		{name: "noncharacter range end", content: "\uFDEF"},
		{name: "plane-end noncharacter", content: "\U0001FFFE"},
		{name: "final noncharacter", content: "\U0010FFFF"},
		{name: "unexpected control", content: "foo\x01bar"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, ok := tryDecode(encoding.Nop.NewDecoder(), []byte(tt.content))
			if ok != tt.wantOK {
				t.Fatalf("tryDecode() = (%q, %t), want success %t", got, ok, tt.wantOK)
			}
			if ok && string(got) != tt.content {
				t.Errorf("tryDecode() = %q, want %q", got, tt.content)
			}
			if !ok && got != nil {
				t.Errorf("tryDecode() = %q on failure, want nil", got)
			}
		})
	}
}

func TestRead_HeaderBoundary(t *testing.T) { //nolint:gocognit,gocyclo
	t.Parallel()

	for _, kind := range []string{"Plugin", "Theme"} {
		for _, tc := range []struct {
			charset string
			width   int
			end     string
		}{
			{"UTF-8", 1, "😀"},
			{"UTF-16LE", 2, "😀"},
			{"UTF-16BE", 2, "😀"},
			{"UTF-32LE", 4, "😀"},
			{"UTF-32BE", 4, "\U0001D800"},
			{"Windows1252", 1, "é"},
		} {
			t.Run(kind+"/"+tc.charset, func(t *testing.T) {
				t.Parallel()

				header := kind + " Name: Café\nDescription: "
				encoded, err := io.ReadAll(encodeReader(t, strings.NewReader(header), tc.charset))
				if err != nil {
					t.Fatal(err)
				}

				size := 4
				if tc.charset == "Windows1252" {
					size = 1
				}

				for remaining := tc.width; remaining <= size; remaining += tc.width {
					input := header + strings.Repeat(" ", (8192-len(encoded)-remaining)/tc.width) + tc.end
					data, err := io.ReadAll(encodeReader(t, strings.NewReader(input), tc.charset))
					if err != nil {
						t.Fatal(err)
					}
					r := io.MultiReader(bytes.NewReader(data[:8192]), iotest.ErrReader(io.ErrUnexpectedEOF))
					var name, desc string

					if kind == "Plugin" {
						p, e := ParsePlugin(r)
						name, desc, err = p.Name, p.Description, e
					} else {
						th, e := ParseTheme(r)
						name, desc, err = th.Name, th.Description, e
					}

					want := ""
					if len(data) == 8192 {
						want = tc.end
					}

					if err != nil || name != "Café" || desc != want {
						t.Errorf("%d bytes left: got %q, %q, %v", remaining, name, desc, err)
					}
				}
			})
		}
	}
}

func TestRead_AmbiguousFinalByte(t *testing.T) {
	t.Parallel()
	// With an ASCII prefix, Windows-1252 é could start a split UTF-8 rune.
	data := strings.Repeat(" ", 8191) + "\xe9"
	got, err := read(strings.NewReader(data))
	if err != nil || got != data[:8191] {
		t.Errorf("read returned %d bytes, %v", len(got), err)
	}
}
