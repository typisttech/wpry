package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/typisttech/wpry"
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
			res = runDir(ctx, os.DirFS(path), cfg)
		case filepath.Ext(path) == ".zip":
			fsys, cleanup, err := openZipFS(path)
			if err != nil {
				res = result{Err: fmt.Errorf("invalid zip: %w", err)}
				break
			}
			defer func() { _ = cleanup() }()

			res = runDir(ctx, fsys, cfg)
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

func runDir(ctx context.Context, fsys fs.FS, cfg config) result {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	out := make(chan result, 2)

	go func() {
		p, path, err := wpry.ParsePluginFS(ctx, fsys, wpry.WithMaxWorkers(cfg.parallel))
		out <- result{Plugin: p, File: path, Err: err}
	}()
	go func() {
		t, path, err := wpry.ParseThemeFS(ctx, fsys)
		out <- result{Theme: t, File: path, Err: err}
	}()
	return firstSuccess(ctx, out)
}

func runFile(ctx context.Context, path string) result {
	file := filepath.Base(path)
	out := make(chan result, 2)
	go func() {
		//gosec:disable G304,G703 -- Obey users' intentions.
		r, err := os.Open(path)
		if err != nil {
			out <- result{Err: err}
			return
		}
		defer r.Close()
		p, err := wpry.ParsePlugin(r)
		out <- result{Plugin: p, File: file, Err: err}
	}()
	go func() {
		//gosec:disable G304,G703 -- Obey users' intentions.
		r, err := os.Open(path)
		if err != nil {
			out <- result{Err: err}
			return
		}
		defer r.Close()
		t, err := wpry.ParseTheme(r)
		out <- result{Theme: t, File: file, Err: err}
	}()
	return firstSuccess(ctx, out)
}

// Each parser sends once. Buffer both results so neither parser blocks.
func firstSuccess(ctx context.Context, out <-chan result) result {
	failure := wpry.ErrNoHeader
	for range 2 {
		select {
		case re := <-out:
			if re.Err == nil {
				return re
			}
			if !errors.Is(re.Err, wpry.ErrNoHeader) {
				failure = re.Err
			}
		case <-ctx.Done():
			return result{Err: ctx.Err()}
		}
	}
	if err := ctx.Err(); err != nil {
		return result{Err: err}
	}
	return result{Err: failure}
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
