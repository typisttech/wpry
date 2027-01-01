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
	headers, err := parseHeaders(r)
	if err != nil {
		return Plugin{}, err
	}

	name := headers["plugin name"]
	if name == "" || name == "0" {
		return Plugin{}, ErrNoHeader
	}

	return Plugin{
		Name:            name,
		URI:             headers["plugin uri"],
		Description:     headers["description"],
		Version:         headers["version"],
		RequiresWP:      headers["requires at least"],
		RequiresPHP:     headers["requires php"],
		Author:          headers["author"],
		AuthorURI:       headers["author uri"],
		License:         headers["license"],
		LicenseURI:      headers["license uri"],
		UpdateURI:       headers["update uri"],
		TextDomain:      headers["text domain"],
		DomainPath:      headers["domain path"],
		RequiresPlugins: headers["requires plugins"],
		Network:         headers["network"],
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

// WordPress ignores ASCII case in labels. Restrict the capture before
// lowercasing so Unicode lookalikes cannot claim a field such as Version.
var headerLine = regexp.MustCompile(`(?m)^(?:[ \t]*<\?(?:[Pp][Hh][Pp])?)?[ \t/*#@]*([A-Za-z ]+):(.*)$`)

func parseHeaders(r io.Reader) (map[string]string, error) {
	s, err := read(r)
	if err != nil {
		return nil, err
	}

	headers := make(map[string]string)
	for _, match := range headerLine.FindAllStringSubmatch(s, -1) {
		label := strings.ToLower(match[1])
		if _, seen := headers[label]; seen {
			continue
		}
		// The first occurrence wins even if PHP treats its raw value as empty.
		value := match[2]
		if value == "0" {
			value = ""
		}
		headers[label] = cleanupHeaderComment(value)
	}
	return headers, nil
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
