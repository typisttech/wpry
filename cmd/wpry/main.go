package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/typisttech/wpry"
)

func main() {
	os.Exit(run(context.Background(), os.Args, os.Stdout, os.Stderr))
}

type result struct {
	File   string      `json:"file,omitzero"`
	Plugin wpry.Plugin `json:"plugin,omitzero"`
	Theme  wpry.Theme  `json:"theme,omitzero"`
	Err    error       `json:"-"`
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cfg config
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = flagUsage(flags)
	flags.IntVar(
		&cfg.parallel,
		"parallel",
		0,
		"run `n` workers simultaneously."+`
If n is 0 or less, GOMAXPROCS is used. Setting -parallel to values higher
 than GOMAXPROCS may cause degraded performance due to CPU contention.
(default GOMAXPROCS)`,
	)
	flags.DurationVar(
		&cfg.timeout,
		"timeout",
		time.Minute,
		"If the parser runs longer than duration `d`, abort.",
	)
	version := flags.Bool("version", false, "Print version")
	flags.BoolVar(version, "v", false, "Print version")

	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	if *version {
		printVersion(flags.Output())
		return 0
	}

	if flags.NArg() != 1 {
		fmt.Fprintf(stderr, "invalid positional arguments count: got %d, want %d\n", flags.NArg(), 1)
		flags.Usage()
		return 2
	}

	path := flags.Arg(0)
	if path == "" {
		fmt.Fprintf(stderr, "invalid value %q for path\n", path)
		flags.Usage()
		return 2
	}

	if cfg.parallel < 1 {
		cfg.parallel = runtime.GOMAXPROCS(0)
	}

	if err := runPath(ctx, path, cfg, stdout); err != nil {
		return 1
	}
	return 0
}

func runPath(ctx context.Context, path string, cfg config, stdout io.Writer) error {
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
		case strings.EqualFold(filepath.Ext(path), ".zip"):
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
