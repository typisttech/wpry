package wpry

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
)

// ParseThemeFS scans the exact style.css entry in fsys. If successful, a
// [Theme] struct and its path are returned. A missing, invalid or unreadable
// stylesheet matches [ErrNoHeader], unless [WithStrictThemeErrors] is set
// for candidate I/O failures.
func ParseThemeFS(ctx context.Context, fsys fs.FS, opts ...ParseOption) (Theme, string, error) {
	var po parseOptions
	for _, opt := range opts {
		opt(&po)
	}
	return parseThemeFS(ctx, fsys, po)
}

func parseThemeFS(ctx context.Context, fsys fs.FS, po parseOptions) (Theme, string, error) {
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
			if ent.Name() == "style.css" {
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
			out <- result{err: themeCandidateError(po, fmt.Errorf("opening %s: %w", name, err))}
			return
		}
		defer f.Close()

		t, err := ParseTheme(f)
		if err != nil {
			out <- result{err: themeCandidateError(po, err)}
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

func themeCandidateError(po parseOptions, err error) error {
	if po.strictThemeErrors || errors.Is(err, ErrNoHeader) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNoHeader, err)
}
