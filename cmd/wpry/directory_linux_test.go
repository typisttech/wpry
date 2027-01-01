package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/typisttech/wpry"
)

// PclZip preserves filename bytes when WordPress extracts a ZIP. The CLI
// must find the same plugin in the ZIP and the extracted directory, even
// when the filename contains invalid UTF-8.
func TestRun_RawDirectoryCandidate(t *testing.T) {
	t.Parallel()

	// This test runs only on Linux because the directory scan needs a real
	// file with a lone 0x82 byte in its name. On macOS, APFS can reject
	// that invalid UTF-8 when creating the file, before WPry runs.
	const name = "caf\x82.php"
	const contents = "<?php\n/* Plugin Name: First plugin */\n"

	// JSON replaces 0x82 with U+FFFD. Doing that before opening the file
	// would make the CLI look for a different name on disk.
	want := result{File: "caf\ufffd.php", Plugin: wpry.Plugin{Name: "First plugin"}}

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "asset"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	zipPath := writeRawCandidateZIP(t, name, contents)
	for _, path := range []string{zipPath, dir} {
		var out, stderr bytes.Buffer
		if err := run(t.Context(), []string{"wpry", path}, &out, &stderr); err != nil {
			t.Errorf("run(%q) error = %v", path, err)
		}
		var got result
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Errorf("run(%q) stdout = %q, cannot decode JSON: %v", path, &out, err)
		}
		if got != want {
			t.Errorf("run(%q) stdout = %q, want %+v", path, &out, want)
		}
		if stderr.Len() != 0 {
			t.Errorf("run(%q) stderr = %q, want empty", path, &stderr)
		}
	}
}

func writeRawCandidateZIP(t *testing.T, name, contents string) string {
	t.Helper()

	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	// Duplicate asset names make WordPress retry with PclZip, which keeps the raw basename.
	for _, entry := range []struct{ name, contents string }{
		{"example/" + name, contents},
		{"example/asset", ""},
		{"example/asset", ""},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, entry.contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(t.TempDir(), "plugin.zip")
	if err := os.WriteFile(zipPath, archive.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return zipPath
}
