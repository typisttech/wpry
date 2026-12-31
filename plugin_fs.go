package wpry

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// ParseOption configures [ParsePluginFS].
type ParseOption func(*parseOptions)

type parseOptions struct {
	maxWorkers int
}

// WithMaxWorkers limits the number of PHP files [ParsePluginFS] parses
// concurrently. A nonpositive n uses [runtime.GOMAXPROCS]. Pass 1 to check
// candidates in directory listing order.
func WithMaxWorkers(n int) ParseOption {
	return func(o *parseOptions) {
		o.maxWorkers = n
	}
}

// ParsePluginFS scans the root of fsys for PHP files. It accepts dotfiles
// and matches the .php extension without regard to case. It returns the
// first successful result and its filename. With multiple workers, the
// result can depend on which file finishes first.
//
// If no file succeeds, cancellation and directory read errors take precedence.
// Otherwise ParsePluginFS returns the first candidate open or read error.
// Use [errors.As] to find the *[fs.PathError] in the error chain. If all
// candidates lack a plugin name or there are no candidates, the error
// matches [ErrNoHeader].
func ParsePluginFS( //nolint:cyclop,gocognit,gocyclo
	ctx context.Context,
	fsys fs.FS,
	opts ...ParseOption,
) (Plugin, string, error) {
	var po parseOptions
	for _, opt := range opts {
		opt(&po)
	}
	if po.maxWorkers <= 0 {
		po.maxWorkers = runtime.GOMAXPROCS(0)
	}

	wgCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type result struct {
		plugin Plugin
		path   string
		err    error
	}
	out := make(chan result, 1)

	var wg sync.WaitGroup
	var candidateOnce sync.Once
	var candidateErr error

	paths := make(chan string)

	wg.Go(func() {
		defer close(paths)

		ents, err := fs.ReadDir(fsys, ".")
		if err != nil {
			out <- result{err: fmt.Errorf("reading directory: %w", err)}
			return
		}
		var found bool
		for _, ent := range ents {
			if ent.IsDir() {
				continue
			}
			name := ent.Name()
			if !strings.EqualFold(filepath.Ext(name), ".php") {
				continue
			}
			found = true

			select {
			case paths <- name:
			case <-wgCtx.Done():
				return
			}
		}

		if !found {
			out <- result{err: fmt.Errorf("PHP files not found: %w", ErrNoHeader)}
		}
	})

	for range po.maxWorkers {
		wg.Go(func() {
			for {
				select {
				case path, ok := <-paths:
					if !ok {
						return
					}

					p, err := parsePluginFile(fsys, path)
					if err != nil {
						if !errors.Is(err, ErrNoHeader) {
							candidateOnce.Do(func() { candidateErr = err })
						}
						continue
					}

					select {
					case out <- result{plugin: p, path: path}:
						// Signal other WaitGroup routines to stop.
						cancel()
						return
					case <-wgCtx.Done():
						return
					}
				case <-wgCtx.Done():
					return
				}
			}
		})
	}

	go func() {
		wg.Wait()
		close(out)
	}()

	select {
	case re, ok := <-out:
		if !ok {
			// Cancellation can also cause the workers to finish and out to close.
			if err := ctx.Err(); err != nil {
				return Plugin{}, "", err
			}
			if candidateErr != nil {
				return Plugin{}, "", candidateErr
			}
			return Plugin{}, "", fmt.Errorf("main plugin PHP file not found: %w", ErrNoHeader)
		}
		return re.plugin, re.path, re.err
	case <-ctx.Done():
		return Plugin{}, "", ctx.Err()
	}
}

func parsePluginFile(fsys fs.FS, path string) (Plugin, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return Plugin{}, pluginCandidateError("open", path, err)
	}
	defer f.Close()
	p, err := ParsePlugin(f)
	if err != nil && !errors.Is(err, ErrNoHeader) {
		return Plugin{}, pluginCandidateError("parse", path, err)
	}
	return p, err
}

func pluginCandidateError(op, path string, err error) error {
	if pe, ok := errors.AsType[*fs.PathError](err); ok && pe.Path == path {
		return err
	}
	return &fs.PathError{Op: op, Path: path, Err: err}
}
