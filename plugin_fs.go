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

// ParseOption configures parse helpers.
type ParseOption func(*parseOptions)

type parseOptions struct {
	maxWorkers        int
	strictThemeErrors bool
}

// WithMaxWorkers sets the maximum number of worker goroutines will be used when
// scanning and parsing files.
//
// If n <= 0, defaults to [runtime.GOMAXPROCS].
func WithMaxWorkers(n int) ParseOption {
	return func(o *parseOptions) {
		o.maxWorkers = n
	}
}

// WithStrictThemeErrors preserves theme candidate I/O failures.
// Use for archive filesystems, where a read failure may indicate corruption.
func WithStrictThemeErrors() ParseOption {
	return func(o *parseOptions) { o.strictThemeErrors = true }
}

// ParsePluginFS scans the provided filesystem for PHP files and attempts to
// parse each file as a WordPress plugin main file. The first successfully
// parsed [Plugin] and its path are returned. Parsing is performed concurrently
// using worker goroutines. If no file parses successfully, cancellation or a
// directory read error is returned when applicable. Otherwise, the first
// candidate open or read error is returned with its path. If there are no
// such errors and no header is found, the error matches [ErrNoHeader].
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
