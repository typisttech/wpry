package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/typisttech/wpry"
	"github.com/typisttech/wpry/internal/dirfs"
	"github.com/typisttech/wpry/internal/zipfs"
)

func main() {
	ctx := context.Background()

	err := run(ctx, os.Args, os.Stdout, os.Stderr)
	if err != nil {
		os.Exit(1)
	}
}

type result struct {
	File   string      `json:"file,omitzero"`
	Plugin wpry.Plugin `json:"plugin,omitzero"`
	Theme  wpry.Theme  `json:"theme,omitzero"`
	Err    error       `json:"-"`
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	path, cfg := mustParseInput(args, stderr)

	ctx, cancel := context.WithTimeout(ctx, cfg.timeout)
	defer cancel()

	//gosec:disable G703 -- Obey users' intentions.
	fi, err := os.Stat(path)
	if err != nil {
		return render(stdout, result{Err: err})
	}

	out := make(chan result, 1)

	go func() {
		var res result

		switch {
		case fi.IsDir():
			res = runFS(ctx, path, cfg, dirfs.Open)
		case strings.EqualFold(filepath.Ext(path), ".zip"):
			res = runFS(ctx, path, cfg, zipfs.Open)
		default:
			res = runFile(ctx, path)
		}

		select {
		case out <- res:
		case <-ctx.Done():
			out <- result{Err: ctx.Err()}
		}
	}()

	var re result
	select {
	case re = <-out:
	case <-ctx.Done():
		re = result{Err: ctx.Err()}
	}

	return render(stdout, re)
}

// runFS returns the first successful result without waiting for blocked I/O.
// Cancellation signals the other parser to stop, but its workers may still
// be reading. Cleanup must be safe to call concurrently with those reads.
// Errors from the canceled parser cannot change the selected result.
func runFS(ctx context.Context, path string, cfg config, open func(string) (fs.FS, func() error, error)) result {
	fsys, closeFS, err := open(path)
	if err != nil {
		return result{Err: err}
	}
	defer func() { _ = closeFS() }()

	plugin := func(ctx context.Context) result {
		p, pp, err := wpry.ParsePluginFS(ctx, fsys, wpry.WithMaxWorkers(cfg.parallel))
		return result{Plugin: p, File: pp, Err: err}
	}
	theme := func(ctx context.Context) result {
		t, tp, err := wpry.ParseThemeFS(ctx, fsys)
		return result{Theme: t, File: tp, Err: err}
	}

	return runParsers(ctx, plugin, theme)
}

func runFile(ctx context.Context, path string) result {
	file := filepath.Base(path)

	plugin := func(context.Context) result {
		//gosec:disable G304,G703 -- Obey users' intentions.
		r, err := os.Open(path)
		if err != nil {
			return result{Err: err}
		}
		defer r.Close()

		p, err := wpry.ParsePlugin(r)
		return result{Plugin: p, File: file, Err: err}
	}
	theme := func(context.Context) result {
		//gosec:disable G304,G703 -- Obey users' intentions.
		r, err := os.Open(path)
		if err != nil {
			return result{Err: err}
		}
		defer r.Close()

		t, err := wpry.ParseTheme(r)
		return result{Theme: t, File: file, Err: err}
	}

	return runParsers(ctx, plugin, theme)
}

func runParsers(ctx context.Context, parsers ...func(context.Context) result) result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	out := make(chan result, len(parsers))
	for _, parse := range parsers {
		go func() {
			re := parse(ctx)
			select {
			case out <- re:
			case <-ctx.Done():
			}
		}()
	}

	return firstSuccess(ctx, out, len(parsers))
}

func firstSuccess(ctx context.Context, out <-chan result, parserCount int) result {
	var err error
	for range parserCount {
		select {
		case re := <-out:
			if re.Err != nil {
				if err == nil && !errors.Is(re.Err, wpry.ErrNoHeader) {
					err = re.Err
				}
				continue
			}

			return re
		case <-ctx.Done():
			return result{Err: ctx.Err()}
		}
	}

	// No successful results nor errors.
	if err == nil {
		err = wpry.ErrNoHeader
	}

	return result{Err: err}
}

func render(out io.Writer, re result) error {
	var v any = re
	if re.Err != nil {
		type erratum struct {
			Msg string `json:"error,omitzero"`
		}

		v = erratum{Msg: re.Err.Error()}
	}

	if err := json.NewEncoder(out).Encode(v); err != nil {
		return errors.Join(re.Err, err)
	}
	return re.Err
}
