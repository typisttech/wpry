package wpry

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// ErrNoHeader indicates that no matching WordPress header was found.
var ErrNoHeader = errors.New("no header found")

// Plugin represents parsed [WordPress plugin headers].
//
// [WordPress plugin headers]: https://developer.wordpress.org/plugins/plugin-basics/header-requirements/
type Plugin struct {
	Name            string `json:"name,omitempty"`
	URI             string `json:"uri,omitempty"`
	Description     string `json:"description,omitempty"`
	Version         string `json:"version,omitempty"`
	RequiresWP      string `json:"requires_wp,omitempty"`
	RequiresPHP     string `json:"requires_php,omitempty"`
	Author          string `json:"author,omitempty"`
	AuthorURI       string `json:"author_uri,omitempty"`
	License         string `json:"license,omitempty"`
	LicenseURI      string `json:"license_uri,omitempty"`
	UpdateURI       string `json:"update_uri,omitempty"`
	TextDomain      string `json:"text_domain,omitempty"`
	DomainPath      string `json:"domain_path,omitempty"`
	RequiresPlugins string `json:"requires_plugins,omitempty"`
	Network         string `json:"network,omitempty"`
}

// ParsePlugin reads from r and attempts to extract WordPress plugin headers. If
// a plugin name is found, it returns a populated [Plugin] struct. If no
// plugin name is found, it returns [ErrNoHeader].
//
// The function mirrors WordPress [get_plugin_data] function:
//   - CR is normalized to LF
//   - best-effort encoding conversion is applied
//   - only the first 8 KiB is read
//
// [get_plugin_data]: https://developer.wordpress.org/reference/functions/get_plugin_data/
func ParsePlugin(r io.Reader) (Plugin, error) {
	s, err := read(r)
	if err != nil {
		return Plugin{}, err
	}

	name := extractHeader(s, "plugin_name")
	if name == "" || name == "0" {
		return Plugin{}, ErrNoHeader
	}

	return Plugin{
		Name:            name,
		URI:             extractHeader(s, "plugin_uri"),
		Description:     extractHeader(s, "description"),
		Version:         extractHeader(s, "version"),
		RequiresWP:      extractHeader(s, "requires_at_least"),
		RequiresPHP:     extractHeader(s, "requires_php"),
		Author:          extractHeader(s, "author"),
		AuthorURI:       extractHeader(s, "author_uri"),
		License:         extractHeader(s, "license"),
		LicenseURI:      extractHeader(s, "license_uri"),
		UpdateURI:       extractHeader(s, "update_uri"),
		TextDomain:      extractHeader(s, "text_domain"),
		DomainPath:      extractHeader(s, "domain_path"),
		RequiresPlugins: extractHeader(s, "requires_plugins"),
		Network:         extractHeader(s, "network"),
	}, nil
}

const headerLimit = 8 << 10 // 8 KiB

func read(r io.Reader) (string, error) {
	b, err := io.ReadAll(io.LimitReader(r, headerLimit))
	if err != nil {
		return "", fmt.Errorf("reading headers: %w", err)
	}

	if len(b) == headerLimit {
		b = trimPartialRune(b)
	}
	bUTF8 := convertToUTF8(b)

	// Normalize CR to LF like WordPress
	s := strings.ReplaceAll(string(bUTF8), "\r", "\n")

	return s, nil
}

const (
	patternHead = `(?m)^(?:[ \t]*<\?(?:[Pp][Hh][Pp])?)?[ \t\/*#@]*`
	patternTail = `:(.*)$`
)

var regexps = map[string]*regexp.Regexp{ //nolint:gochecknoglobals
	"plugin_name":       compileHeaderPattern("Plugin Name"),
	"plugin_uri":        compileHeaderPattern("Plugin URI"),
	"description":       compileHeaderPattern("Description"),
	"version":           compileHeaderPattern("Version"),
	"requires_at_least": compileHeaderPattern("Requires at least"),
	"requires_php":      compileHeaderPattern("Requires PHP"),
	"author":            compileHeaderPattern("Author"),
	"author_uri":        compileHeaderPattern("Author URI"),
	"license":           compileHeaderPattern("License"),
	"license_uri":       compileHeaderPattern("License URI"),
	"update_uri":        compileHeaderPattern("Update URI"),
	"text_domain":       compileHeaderPattern("Text Domain"),
	"domain_path":       compileHeaderPattern("Domain Path"),
	"requires_plugins":  compileHeaderPattern("Requires Plugins"),
	"network":           compileHeaderPattern("Network"),
	// Theme specific
	"theme_name":   compileHeaderPattern("Theme Name"),
	"theme_uri":    compileHeaderPattern("Theme URI"),
	"tags":         compileHeaderPattern("Tags"),
	"tested_up_to": compileHeaderPattern("Tested up to"),
	"template":     compileHeaderPattern("Template"),
}

// compileHeaderPattern folds ASCII letters in labels the same way as WordPress.
func compileHeaderPattern(label string) *regexp.Regexp {
	var pattern strings.Builder
	pattern.WriteString(patternHead)
	for _, letter := range strings.ToLower(label) {
		if letter >= 'a' && letter <= 'z' {
			pattern.WriteRune('[')
			pattern.WriteRune(letter - ('a' - 'A'))
			pattern.WriteRune(letter)
			pattern.WriteRune(']')
		} else {
			pattern.WriteString(regexp.QuoteMeta(string(letter)))
		}
	}
	pattern.WriteString(patternTail)
	return regexp.MustCompile(pattern.String())
}

// extractHeader searches s for a header using a regular expression and returns
// the trimmed captured value.
//
// It mirrors WordPress [get_file_data] function.
//
// Only default headers are supported.
//
// [get_file_data]: https://developer.wordpress.org/reference/functions/get_file_data/
func extractHeader(s, header string) string {
	re, ok := regexps[strings.ToLower(header)]
	if !ok {
		return ""
	}

	m := re.FindStringSubmatch(s)
	// PHP tests the raw capture before cleaning the comment.
	if len(m) < 2 || m[1] == "0" {
		return ""
	}
	return cleanupHeaderComment(m[1])
}

// cleanupHeaderComment removes comment terminators (*/ or ?>) and all following
// content on the same line, then trims surrounding whitespace.
//
// It mirrors WordPress [_cleanup_header_comment] function.
//
// [_cleanup_header_comment]: https://developer.wordpress.org/reference/functions/_cleanup_header_comment/
func cleanupHeaderComment(s string) string {
	for _, term := range []string{"*/", "?>"} {
		if before, _, found := strings.Cut(s, term); found {
			// PCRE's whitespace class includes form feed. PHP trim does not.
			s = strings.TrimRight(before, " \t\n\r\v\f")
		}
	}
	return strings.Trim(s, " \t\n\r\v\x00")
}
