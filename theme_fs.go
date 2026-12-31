package wpry

import (
	"context"
	"fmt"
	"io/fs"
	"strings"
)

// ParseThemeFS reads the first file in the root of fsys whose name matches
// style.css without regard to case. It returns the theme and the filename
// with its original spelling. The error matches [ErrNoHeader] if the listing
// has no matching entry or the stylesheet lacks a nonempty theme name.
// If opening or reading the selected entry fails, the error wraps that failure.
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

		var name string
		for _, ent := range ents {
			if ent.IsDir() {
				continue
			}
			if strings.EqualFold(ent.Name(), "style.css") {
				name = ent.Name()
				break
			}
		}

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
