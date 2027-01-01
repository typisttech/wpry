package zipfs

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"syscall"
	"testing"
)

type failingReader struct {
	io.ReaderAt

	failAt int
	reads  int
}

func (r *failingReader) ReadAt(p []byte, off int64) (int, error) {
	r.reads++
	if r.failAt == 0 || r.reads == r.failAt {
		return 0, syscall.EIO
	}
	return r.ReaderAt.ReadAt(p, off)
}

func TestZIPReadFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		entries []string
	}{
		{"ordinary", []string{"example/main.php"}},
		{"duplicate triggers fallback", []string{"example/main.php", "example/asset", "example/asset"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			for _, name := range tc.entries {
				if _, err := zw.Create(name); err != nil {
					t.Fatal(err)
				}
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			checkReadFailures(t, buf.Bytes())
		})
	}
}

func checkReadFailures(t *testing.T, data []byte) {
	t.Helper()
	// Fail persistently, then once at every read until a full scan succeeds.
	for failAt := 0; ; failAt++ {
		src := &failingReader{ReaderAt: bytes.NewReader(data), failAt: failAt}
		fsys, err := readZipFS(src, int64(len(data)))
		if failAt > src.reads {
			if err != nil || fsys == nil {
				t.Fatalf("healthy archive: got %v, %v", fsys, err)
			}
			break
		}
		if fsys != nil || !errors.Is(err, syscall.EIO) || errors.Is(err, zip.ErrFormat) {
			t.Errorf("failure at read %d: got %v, %v, want no filesystem and an I/O error", failAt, fsys, err)
		}
	}
}
