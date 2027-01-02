package wpry

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParsePlugin_HeaderSyntax(t *testing.T) {
	t.Parallel()

	const input = "Version: 1.0\r\n" +
		"/* <?php Plugin Name: misplaced tag\n" +
		"Plugin Name : space before colon\n" +
		"\t <?PHP/*#@ pLuGiN nAmE: Café: tools ?> trailing text\n" +
		"Author: */\nAuthor: ignored\n" +
		"Deſcription: Unicode folding\n" +
		"NetworK: true"
	got, err := ParsePlugin(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	want := Plugin{Name: "Café: tools", Version: "1.0", Description: "Unicode folding", Network: "true"}
	if got != want {
		t.Errorf("ParsePlugin() = %+v, want %+v", got, want)
	}
}

func TestParseTheme_MixedCaseName(t *testing.T) {
	t.Parallel()

	const input = "body { color: red; }\n/* tHeMe nAmE: Night */"
	got, err := ParseTheme(iotest.DataErrReader(strings.NewReader(input)))
	if err != nil || got != (Theme{Name: "Night"}) {
		t.Errorf("ParseTheme() = (%+v, %v), want theme Night and nil error", got, err)
	}
}

func TestParseTheme_EmptyFirstName(t *testing.T) {
	t.Parallel()

	const input = "Version: 1.0\nTheme Name: */\nTheme Name: ignored"
	got, err := ParseTheme(strings.NewReader(input))
	if !errors.Is(err, ErrNoHeader) || got != (Theme{}) {
		t.Errorf("ParseTheme() = (%+v, %v), want empty theme and ErrNoHeader", got, err)
	}
}

func TestParsePlugin_ReadErrorAtLimit(t *testing.T) {
	t.Parallel()

	const header = "Plugin Name: Example\n"
	data := header + strings.Repeat(" ", headerLimit-len(header))
	r := iotest.DataErrReader(io.MultiReader(strings.NewReader(data), iotest.ErrReader(io.ErrUnexpectedEOF)))
	got, err := ParsePlugin(r)
	if !errors.Is(err, io.ErrUnexpectedEOF) || got != (Plugin{}) {
		t.Errorf("ParsePlugin() = (%+v, %v), want empty plugin and io.ErrUnexpectedEOF", got, err)
	}
}

func TestParseTheme_ShortReads(t *testing.T) {
	t.Parallel()

	const header = "Theme Name: Midnight\rVersion: 1.0"
	input := strings.Repeat(" ", 510) + header
	got, err := ParseTheme(iotest.OneByteReader(strings.NewReader(input)))
	if err != nil || got != (Theme{Name: "Midnight", Version: "1.0"}) {
		t.Errorf("ParseTheme() = (%+v, %v), want Midnight version 1.0 and nil error", got, err)
	}
}
