package wpry

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"testing"
)

func BenchmarkParsePlugin(b *testing.B) {
	benchmarkParse(b, ParsePlugin, "Plugin", "plugin-inline.php", "plugin-wp-org-1.php",
		"add_action( 'init', 'my_plugin_init' );\n")
}

func BenchmarkParseTheme(b *testing.B) {
	benchmarkParse(b, ParseTheme, "Theme", "theme-inline.css", "theme-wp-org-1.css",
		".entry-title { color: #333; font-size: 2rem; }\n")
}

func benchmarkParse[T any](b *testing.B, parse func(io.Reader) (T, error), kind, small, full, line string) {
	b.Helper()

	fixture := func(name string) []byte {
		data, err := testdata.ReadFile("testdata/" + name)
		if err != nil {
			b.Fatal(err)
		}
		return data
	}

	header := fixture(full)
	body := bytes.Repeat([]byte(line), headerLimit/len(line)+1)
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"Inline", fixture(small), nil},
		{"WordPress", header, nil},
		{"Large", slices.Concat(header, body), nil},
		{"NoHeader", body, ErrNoHeader},
		{"EmptyName", slices.Concat([]byte("/* "+kind+" Name: */\n"), body), ErrNoHeader},
		{"Empty", nil, ErrNoHeader},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var r bytes.Reader
			b.ReportAllocs()
			b.SetBytes(int64(min(len(tc.data), headerLimit)))
			for b.Loop() {
				r.Reset(tc.data)
				if _, err := parse(&r); !errors.Is(err, tc.want) {
					b.Fatalf("parse() error = %v, want %v", err, tc.want)
				}
			}
		})
	}
}
