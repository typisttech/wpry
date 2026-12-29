package wpry

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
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

type caseInsensitiveFS struct{ fstest.MapFS }

func (f caseInsensitiveFS) Open(name string) (fs.File, error) {
	return f.MapFS.Open(strings.ToUpper(name))
}

func TestParseThemeFS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		fsys     fs.FS
		want     Theme
		wantPath string
		wantErr  error
		opts     []ParseOption
	}{
		{
			name: "finds-main-style-css",
			fsys: fstest.MapFS{
				"not-style.css": &fstest.MapFile{Data: []byte("/* Theme Name: Foo */")},
				"style.css":     &fstest.MapFile{Data: []byte("/* Theme Name: Bar */")},
				"readme.txt":    &fstest.MapFile{Data: []byte("/* Theme Name: Baz */")},
				"STYLE.CSS":     {Data: []byte("Theme Name: Uppercase")},
			},
			want:     Theme{Name: "Bar"},
			wantPath: "style.css",
		},
		{
			name: "no-header",
			fsys: fstest.MapFS{
				"style.css": &fstest.MapFile{Data: []byte("body { }")},
				"STYLE.CSS": {Data: []byte("Theme Name: Uppercase")},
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
			wantErr: ErrNoHeader,
		},
		{
			name:    "uppercase only",
			fsys:    caseInsensitiveFS{fstest.MapFS{"STYLE.CSS": {Data: []byte("Theme Name: Uppercase")}}},
			wantErr: ErrNoHeader,
		},
		{name: "mixed", fsys: fstest.MapFS{"Style.CSS": {Data: []byte("Theme Name: X")}}, wantErr: ErrNoHeader},
		{
			name:    "directory",
			fsys:    fstest.MapFS{"style.css": {Mode: fs.ModeDir}, "STYLE.CSS": {Data: []byte("Theme Name: X")}},
			wantErr: ErrNoHeader,
		},
		{name: "read error", fsys: candidateErrorFS{fstest.MapFS{"style.css": {}}}, wantErr: ErrNoHeader},
		{
			name:    "strict read error",
			fsys:    candidateErrorFS{fstest.MapFS{"style.css": {}}},
			wantErr: io.ErrUnexpectedEOF,
			opts:    []ParseOption{WithStrictThemeErrors()},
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

			got, gotPath, err := ParseThemeFS(t.Context(), tt.fsys, tt.opts...)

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

func TestParseThemeFS_Cancellation(t *testing.T) {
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
