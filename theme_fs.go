package wpry

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
)

// ParseThemeFS parses the headers of style.css at the root of fsys. If no file
// is named exactly style.css, it uses the first case-insensitive match in
// directory order. If successful, it returns a [Theme] struct and its path. If
// no header is found, the error matches [ErrNoHeader].
func ParseThemeFS(ctx context.Context, fsys fs.FS) (Theme, string, error) {
	type result struct {
		theme Theme
		path  string
		err   error
	}
	out := make(chan result, 1)

	go func() {
		defer close(out)

		ents, err := fs.ReadDir(fsys, ".")
		if err != nil {
			out <- result{err: fmt.Errorf("reading directory: %w", err)}
			return
		}

		name := findThemeStylesheet(ents)
		if name == "" {
			out <- result{err: fmt.Errorf("style.css not found: %w", ErrNoHeader)}
			return
		}

		f, err := fsys.Open(name)
		if err != nil {
			out <- result{err: fmt.Errorf("opening %s: %w", name, err)}
			return
		}
		defer f.Close()

		t, err := ParseTheme(f)
		if err != nil {
			out <- result{err: err}
			return
		}

		out <- result{theme: t, path: name}
	}()

	select {
	case r := <-out:
		return r.theme, r.path, r.err
	case <-ctx.Done():
		var zero Theme
		return zero, "", ctx.Err()
	}
}

func findThemeStylesheet(entries []fs.DirEntry) string {
	var fallback string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == "style.css" {
			return name
		}
		if fallback == "" && strings.EqualFold(name, "style.css") {
			fallback = name
		}
	}
	return fallback
}
