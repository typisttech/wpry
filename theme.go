package wpry

import "io"

// Theme represents parsed [WordPress theme headers].
//
// [WordPress theme headers]: https://developer.wordpress.org/themes/classic-themes/basics/main-stylesheet-style-css/
type Theme struct {
	Name        string `json:"name,omitempty"`
	URI         string `json:"uri,omitempty"`
	Author      string `json:"author,omitempty"`
	AuthorURI   string `json:"author_uri,omitempty"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	RequiresWP  string `json:"requires_wp,omitempty"`
	TestedUpTo  string `json:"tested_up_to,omitempty"`
	RequiresPHP string `json:"requires_php,omitempty"`
	License     string `json:"license,omitempty"`
	LicenseURI  string `json:"license_uri,omitempty"`
	TextDomain  string `json:"text_domain,omitempty"`
	DomainPath  string `json:"domain_path,omitempty"`
	Tags        string `json:"tags,omitempty"`
	Template    string `json:"template,omitempty"`
}

// ParseTheme reads from r and attempts to extract WordPress theme headers. If a
// theme name is found it returns a populated [Theme] struct. If no theme name
// is found, it returns [ErrNoHeader].
//
// The function mirrors WordPress [wp_get_theme] function:
//   - CR is normalized to LF
//   - best-effort encoding conversion is applied
//   - only the first 8 KiB is read
//
// [wp_get_theme]: https://developer.wordpress.org/reference/functions/wp_get_theme/
func ParseTheme(r io.Reader) (Theme, error) {
	s, err := read(r)
	if err != nil {
		return Theme{}, err
	}

	var t Theme
	extractHeaders(s, []header{
		{"Theme Name", &t.Name},
		{"Theme URI", &t.URI},
		{"Description", &t.Description},
		{"Version", &t.Version},
		{"Requires at least", &t.RequiresWP},
		{"Requires PHP", &t.RequiresPHP},
		{"Author", &t.Author},
		{"Author URI", &t.AuthorURI},
		{"License", &t.License},
		{"License URI", &t.LicenseURI},
		{"Text Domain", &t.TextDomain},
		{"Domain Path", &t.DomainPath},
		{"Tested up to", &t.TestedUpTo},
		{"Tags", &t.Tags},
		{"Template", &t.Template},
	})
	if t.Name == "" {
		return Theme{}, ErrNoHeader
	}
	return t, nil
}
