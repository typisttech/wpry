package wpry

import (
	"context"
	"errors"
	"io/fs"
	"testing"
	"testing/fstest"
	"testing/synctest"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

type errOpenFS struct{ fstest.MapFS }

func (errOpenFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

func TestParseThemeFS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fsys     fs.FS
		want     Theme
		wantPath string
		wantErr  error
	}{
		{
			name: "finds-main-style-css",
			fsys: fstest.MapFS{
				"not-style.css": &fstest.MapFile{Data: []byte("/* Theme Name: Foo */")},
				"style.css":     &fstest.MapFile{Data: []byte("/* Theme Name: Bar */")},
				"readme.txt":    &fstest.MapFile{Data: []byte("/* Theme Name: Baz */")},
			},
			want:     Theme{Name: "Bar"},
			wantPath: "style.css",
		},
		{
			name: "prefers-exact-style-css",
			fsys: fstest.MapFS{
				"STYLE.CSS": {Data: []byte("/* Theme Name: Uppercase */")},
				"style.css": {Data: []byte("/* Theme Name: Exact */")},
			},
			want:     Theme{Name: "Exact"},
			wantPath: "style.css",
		},
		{
			name: "uses-first-case-insensitive-match",
			fsys: fstest.MapFS{
				"STYLE.CSS":        {Data: []byte("/* Theme Name: Uppercase */")},
				"Style.css":        {Data: []byte("/* Theme Name: Mixed case */")},
				"style.css/nested": {},
			},
			want:     Theme{Name: "Uppercase"},
			wantPath: "STYLE.CSS",
		},
		{
			name: "no-header",
			fsys: fstest.MapFS{
				"style.css": &fstest.MapFile{Data: []byte("body { }")},
			},
			wantErr: ErrNoHeader,
		},
		{
			name:    "empty-file",
			fsys:    fstest.MapFS{"style.css": &fstest.MapFile{Data: []byte{}}},
			wantErr: ErrNoHeader,
		},
		{
			name: "no-style-css",
			fsys: fstest.MapFS{
				"not-style.css": &fstest.MapFile{Data: []byte("body { }")},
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
			name:    "open-style-css-error",
			fsys:    errOpenFS{MapFS: fstest.MapFS{"style.css": &fstest.MapFile{}}},
			wantErr: fs.ErrPermission,
		},
		{
			name: "with-max-workers-option",
			fsys: fstest.MapFS{
				"style.css": &fstest.MapFile{Data: []byte("/* Theme Name: My Theme */")},
			},
			want:     Theme{Name: "My Theme"},
			wantPath: "style.css",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, gotPath, err := ParseThemeFS(t.Context(), tt.fsys)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseThemeFS() error = %v, want %v", err, tt.wantErr)
			}

			if gotPath != tt.wantPath {
				t.Errorf("ParseThemeFS() path = %q, want %q", gotPath, tt.wantPath)
			}

			if diff := cmp.Diff(tt.want, got, cmpopts.EquateEmpty()); diff != "" {
				t.Errorf("ParseThemeFS() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestParseThemeFS_cancellation(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		fsys := &blockingFS{
			MapFS: fstest.MapFS{
				"not-style.css": &fstest.MapFile{Data: []byte("/* Theme Name: Not My Theme */")},
				"style.css":     &fstest.MapFile{Data: []byte("/* Theme Name: My Theme */")},
			},
			blocks: map[string]chan struct{}{},
		}
		t.Cleanup(func() {
			fsys.unblockAll()
		})

		fsys.block("style.css")

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		type result struct {
			theme Theme
			path  string
			err   error
		}
		out := make(chan result, 1)

		go func() {
			defer close(out)

			theme, path, err := ParseThemeFS(ctx, fsys)
			out <- result{theme: theme, path: path, err: err}
		}()

		// Ensure the ParseThemeFS goroutine is being blocked.
		synctest.Wait()

		cancel()
		got := <-out

		if !errors.Is(got.err, context.Canceled) {
			t.Errorf("ParseThemeFS() error = %v, want %v", got.err, context.Canceled)
		}
	})
}
