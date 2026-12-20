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

func TestParseThemeFS(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		fsys         fs.FS
		want         Theme
		wantPath     string
		wantErr      bool
		wantNoHeader bool
		wantErrText  string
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
			name: "no-header",
			fsys: fstest.MapFS{
				"style.css": &fstest.MapFile{Data: []byte("body { }")},
			},
			wantNoHeader: true,
		},
		{
			name:         "empty-file",
			fsys:         fstest.MapFS{"style.css": &fstest.MapFile{Data: []byte{}}},
			wantNoHeader: true,
		},
		{
			name: "no-style-css",
			fsys: fstest.MapFS{
				"not-style.css": &fstest.MapFile{Data: []byte("body { }")},
			},
			wantNoHeader: true,
			wantErrText:  "style.css not found: no header found",
		},
		{
			name:         "no-files",
			fsys:         fstest.MapFS{},
			wantNoHeader: true,
			wantErrText:  "style.css not found: no header found",
		},
		{
			name:    "read-dir-error",
			fsys:    errReadDirFS{err: errors.New("boom")},
			wantErr: true,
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

			if wantErr := tt.wantErr || tt.wantNoHeader; (err != nil) != wantErr {
				t.Fatalf("ParseThemeFS() error = %v, want error = %t", err, wantErr)
			}

			if got := errors.Is(err, ErrNoHeader); got != tt.wantNoHeader {
				t.Errorf("ParseThemeFS() error = %v, matches ErrNoHeader = %t, want %t", err, got, tt.wantNoHeader)
			}

			if tt.wantErrText != "" && err.Error() != tt.wantErrText {
				t.Errorf("ParseThemeFS() error = %q, want %q", err, tt.wantErrText)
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
