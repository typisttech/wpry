package wpry

import (
	"errors"
	"io"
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

	var p Plugin
	extractHeaders(s, []header{
		{"Plugin Name", &p.Name},
		{"Plugin URI", &p.URI},
		{"Description", &p.Description},
		{"Version", &p.Version},
		{"Requires at least", &p.RequiresWP},
		{"Requires PHP", &p.RequiresPHP},
		{"Author", &p.Author},
		{"Author URI", &p.AuthorURI},
		{"License", &p.License},
		{"License URI", &p.LicenseURI},
		{"Update URI", &p.UpdateURI},
		{"Text Domain", &p.TextDomain},
		{"Domain Path", &p.DomainPath},
		{"Requires Plugins", &p.RequiresPlugins},
		{"Network", &p.Network},
	})
	if p.Name == "" {
		return Plugin{}, ErrNoHeader
	}
	return p, nil
}
