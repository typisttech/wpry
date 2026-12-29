package wpry

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"slices"
	"testing"
	"testing/fstest"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

type errReadDirFS struct{ err error }

func (e errReadDirFS) ReadDir(_ string) ([]fs.DirEntry, error) {
	return nil, e.err
}

func (e errReadDirFS) Open(_ string) (fs.File, error) {
	return nil, fs.ErrNotExist
}

var (
	_ fs.FS        = errReadDirFS{}
	_ fs.ReadDirFS = errReadDirFS{}
)

func TestParsePluginFS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fsys     fs.FS
		opts     []ParseOption
		want     Plugin
		wantPath string
		wantErr  error
	}{
		{
			name: "finds-main-plugin-file",
			fsys: fstest.MapFS{
				"not-plugin.php": &fstest.MapFile{Data: []byte("<?php // no header")},
				"index.php":      &fstest.MapFile{Data: []byte("<?php // Plugin Name: Foo")},
				"readme.txt":     &fstest.MapFile{Data: []byte("<?php // Plugin Name: Bar")},
			},
			want:     Plugin{Name: "Foo"},
			wantPath: "index.php",
		},
		{
			name: "no-header",
			fsys: fstest.MapFS{
				"index.php": &fstest.MapFile{Data: []byte("<?php // no header")},
			},
			wantErr: ErrNoHeader,
		},
		{
			name: "empty-file",
			fsys: fstest.MapFS{
				"index.php": &fstest.MapFile{Data: []byte{}},
			},
			wantErr: ErrNoHeader,
		},
		{
			name: "no-php-files",
			fsys: fstest.MapFS{
				"readme.txt": &fstest.MapFile{Data: []byte("<?php // Plugin Name: Foo")},
			},
			wantErr: ErrNoHeader,
		},
		{
			name:    "no-files",
			fsys:    fstest.MapFS{},
			wantErr: ErrNoHeader,
		},
		{
			name:    "read-dir-error",
			fsys:    errReadDirFS{err: fs.ErrPermission},
			wantErr: fs.ErrPermission,
		},
		{
			name: "with-max-workers-option",
			fsys: fstest.MapFS{
				"index.php": &fstest.MapFile{Data: []byte("<?php // Plugin Name: My Plugin")},
			},
			opts:     []ParseOption{WithMaxWorkers(1)},
			want:     Plugin{Name: "My Plugin"},
			wantPath: "index.php",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, gotPath, err := ParsePluginFS(t.Context(), tt.fsys, tt.opts...)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParsePluginFS() error = %v, want %v", err, tt.wantErr)
			}

			if gotPath != tt.wantPath {
				t.Errorf("ParsePluginFS() path = %q, want %q", gotPath, tt.wantPath)
			}

			if diff := cmp.Diff(tt.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParsePluginFS() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

type candidateErrorFS struct{ fstest.MapFS }

func (f candidateErrorFS) Open(name string) (fs.File, error) {
	if name == "open-denied.php" {
		return nil, fs.ErrPermission
	}
	file, err := f.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	switch name {
	case "incomplete-read.php", "style.css":
		return candidateReadErrorFile{file, io.ErrUnexpectedEOF}, nil
	case "read-path-error.php":
		return candidateReadErrorFile{file, &fs.PathError{Op: "read", Path: name, Err: io.ErrUnexpectedEOF}}, nil
	}
	return file, nil
}

type candidateReadErrorFile struct {
	fs.File

	err error
}

func (f candidateReadErrorFile) Read([]byte) (int, error) {
	return 0, f.err
}

func TestParsePluginFS_CandidateErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		fsys        fs.FS
		wantPath    string
		wantName    string
		wantErr     error
		wantErrPath string
	}{
		{
			name: "open failure",
			fsys: candidateErrorFS{fstest.MapFS{
				"missing-header.php": {},
				"open-denied.php":    {},
			}},
			wantErr:     fs.ErrPermission,
			wantErrPath: "open-denied.php",
		},
		{
			name: "first failure retained",
			fsys: candidateErrorFS{fstest.MapFS{
				"incomplete-read.php": {},
				"open-denied.php":     {},
			}},
			wantErr:     io.ErrUnexpectedEOF,
			wantErrPath: "incomplete-read.php",
		},
		{
			name:        "existing open path",
			fsys:        errOpenFS{fstest.MapFS{"open-path-error.php": {}}},
			wantErr:     fs.ErrPermission,
			wantErrPath: "open-path-error.php",
		},
		{
			name:        "existing read path",
			fsys:        candidateErrorFS{fstest.MapFS{"read-path-error.php": {}}},
			wantErr:     io.ErrUnexpectedEOF,
			wantErrPath: "read-path-error.php",
		},
		{
			name: "later success",
			fsys: candidateErrorFS{fstest.MapFS{
				"incomplete-read.php": {},
				"open-denied.php":     {},
				"valid-plugin.php":    {Data: []byte("Plugin Name: Winner")},
			}},
			wantPath: "valid-plugin.php",
			wantName: "Winner",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, path, err := ParsePluginFS(t.Context(), tt.fsys, WithMaxWorkers(1))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParsePluginFS() error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErrPath != "" {
				pathErr, ok := errors.AsType[*fs.PathError](err)
				if !ok || pathErr.Path != tt.wantErrPath {
					t.Fatalf("ParsePluginFS() error = %v, want *fs.PathError with path %q", err, tt.wantErrPath)
				}
				if _, ok := errors.AsType[*fs.PathError](pathErr.Err); ok {
					t.Errorf("duplicate path error for %q", pathErr.Path)
				}
			}
			if path != tt.wantPath {
				t.Errorf("ParsePluginFS() path = %q, want %q", path, tt.wantPath)
			}
			if got.Name != tt.wantName {
				t.Errorf("ParsePluginFS() name = %q, want %q", got.Name, tt.wantName)
			}
		})
	}
}

func TestParsePluginFS_MultipleMatch(t *testing.T) {
	t.Parallel()

	fsys := fstest.MapFS{
		"not-plugin.php": &fstest.MapFile{Data: []byte("<?php // no header")},
		"foo.php":        &fstest.MapFile{Data: []byte("<?php // Plugin Name: Foo")},
		"bar.php":        &fstest.MapFile{Data: []byte("<?php // Plugin Name: Bar")},
		"baz.php":        &fstest.MapFile{Data: []byte("<?php // Plugin Name: Baz")},
		"qux.php":        &fstest.MapFile{Data: []byte("<?php // Plugin Name: Qux")},
	}

	got, gotPath, err := ParsePluginFS(t.Context(), fsys, WithMaxWorkers(1))
	if err != nil {
		t.Fatalf("ParsePluginFS() unexpected error: %v", err)
	}

	wants := map[string]Plugin{
		"foo.php": {Name: "Foo"},
		"bar.php": {Name: "Bar"},
		"baz.php": {Name: "Baz"},
		"qux.php": {Name: "Qux"},
	}

	want, ok := wants[gotPath]
	if !ok {
		t.Fatalf("ParsePluginFS() unexpected path: %q, want one of %q", gotPath, slices.Sorted(maps.Keys(wants)))
	}

	if diff := cmp.Diff(want, got, cmpopts.EquateEmpty()); diff != "" {
		t.Errorf("ParsePluginFS() mismatch (-want +got):\n%s", diff)
	}
}

type blockingFS struct {
	MapFS fstest.MapFS

	blocks map[string]chan struct{}
}

func (b blockingFS) Open(name string) (fs.File, error) {
	ch, ok := b.blocks[name]
	if ok {
		<-ch
	}

	return b.MapFS.Open(name)
}

func (b blockingFS) block(name string) {
	_, ok := b.blocks[name]
	if ok {
		return
	}

	b.blocks[name] = make(chan struct{})
}

func (b blockingFS) unblockAll() {
	for _, ch := range b.blocks {
		close(ch)
	}
}

var _ fs.FS = blockingFS{}

func TestParsePluginFS_Cancellation(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		fsys := &blockingFS{
			MapFS: fstest.MapFS{
				"not-plugin.php": &fstest.MapFile{Data: []byte("<?php // no header")},
				"foo.php":        &fstest.MapFile{Data: []byte("<?php // Plugin Name: Foo")},
			},
			blocks: map[string]chan struct{}{},
		}
		t.Cleanup(func() {
			fsys.unblockAll()
		})

		fsys.block("foo.php")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		type result struct {
			plugin Plugin
			path   string
			err    error
		}

		out := make(chan result, 1)
		go func() {
			defer close(out)

			plugin, path, err := ParsePluginFS(ctx, fsys)
			out <- result{plugin: plugin, path: path, err: err}
		}()

		// Ensure the ParsePluginFS goroutine is being blocked.
		synctest.Wait()

		cancel()
		got := <-out

		if !errors.Is(got.err, context.Canceled) {
			t.Errorf("ParsePluginFS() error = %v, want %v", got.err, context.Canceled)
		}
	})
}

type trackingFS struct {
	fstest.MapFS

	events []string
}

func (f *trackingFS) Open(name string) (fs.File, error) {
	file, err := f.MapFS.Open(name)
	if err != nil {
		return nil, err
	}
	f.events = append(f.events, "open "+name)
	return &trackedFile{file, func() { f.events = append(f.events, "close "+name) }}, nil
}

type trackedFile struct {
	fs.File

	closed func()
}

func (f *trackedFile) Close() error {
	f.closed()
	return f.File.Close()
}

func TestParsePluginFS_Close(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		f := &trackingFS{MapFS: fstest.MapFS{"a.php": {}, "b.php": {Data: []byte("Plugin Name: Winner")}}}
		_, path, err := ParsePluginFS(t.Context(), f, WithMaxWorkers(1))
		if err != nil || path != "b.php" {
			t.Fatalf("got %q, %v", path, err)
		}
		want := []string{"open a.php", "close a.php", "open b.php", "close b.php"}
		if !slices.Equal(f.events, want) {
			t.Errorf("at delivery: %v", f.events)
		}
		synctest.Wait()
		if !slices.Equal(f.events, want) {
			t.Errorf("after workers exited: %v", f.events)
		}
	})
}
