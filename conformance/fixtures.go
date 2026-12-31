//go:build ignore

// Run with go run fixtures.go in an empty directory.
package main

import (
	"archive/zip"
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
)

//go:embed testdata/*.zip
var archives embed.FS

type header struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type fixture struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Filename string `json:"filename"`
	Expected any    `json:"expected"`
	Path     string `json:"path,omitempty"`
	Fallback bool   `json:"fallback"`
	Known    header `json:"known,omitzero"`
}

type entry struct {
	name string
	data string
}

func main() {
	tests := cases("plugin", "Plugin", "main.php", "z.php")
	tests = append(tests, cases("theme", "Theme", "style.css", "other.css")...)
	check(json.NewEncoder(os.Stdout).Encode(tests))
}

func cases(kind, label, mainFile, other string) []fixture {
	const (
		standalone = "custom.txt"
		zipName    = "input.zip"
		missing    = "missing"
		invalid    = "invalid"
	)
	first := header{"First " + kind, "1.0"}
	second := header{"Second " + kind, "2.0"}
	content := func(h header) string {
		return "/*\n" + label + " Name: " + h.Name + "\nVersion: " + h.Version + "\nAuthor: WPry\n*/\n"
	}

	var tests []fixture
	add := func(f fixture) string {
		f.ID = kind + "-" + f.ID
		f.Kind = kind
		check(os.Mkdir(f.ID, 0o700))
		tests = append(tests, f)
		return filepath.Join(f.ID, f.Filename)
	}

	write(add(fixture{ID: "file", Filename: standalone, Expected: first, Path: standalone}), content(first))
	write(add(fixture{ID: "missing", Filename: standalone, Expected: missing}), "/* Version: 1 */")
	dir := add(fixture{ID: "dir", Filename: "package", Expected: first, Path: mainFile})
	check(os.Mkdir(dir, 0o700))
	write(filepath.Join(dir, mainFile), content(first))
	write(filepath.Join(dir, other), content(second))
	write(filepath.Join(dir, "index.php"), "")

	packageZIP := func(id, prefix string, expected any, path string) {
		file := add(fixture{ID: id, Filename: zipName, Expected: expected, Path: path})
		archive(file, entry{prefix + mainFile, content(first)}, entry{prefix + "index.php", ""})
	}
	packageZIP("flat", "", first, mainFile)
	packageZIP("wrapper", "pkg/", first, mainFile)
	packageZIP("nested", "pkg/sub/", missing, "")

	// PclZip keeps the last entry. WPry currently reads the first (#285).
	duplicate := func(id string, a, b header) {
		file := add(fixture{
			ID: id, Filename: zipName, Expected: b, Path: mainFile, Fallback: true, Known: a,
		})
		archive(file, entry{mainFile, content(a)}, entry{mainFile, content(b)}, entry{"index.php", ""})
	}
	duplicate("forward", first, second)
	duplicate("reverse", second, first)

	write(add(fixture{ID: "invalid", Filename: zipName, Expected: invalid, Fallback: true}), "broken")

	existingZIP := func(filename string, f fixture) {
		data, err := archives.ReadFile("testdata/" + filename)
		check(err)
		f.Filename = zipName
		check(os.WriteFile(add(f), data, 0o600))
	}
	if kind == "plugin" {
		existingZIP("sample.zip", fixture{
			ID: "sample", Expected: header{"Sample", "2.3"}, Path: "sample.php",
		})
	}

	// The local file header and main.php are intact, but the central directory is missing.
	existingZIP("truncated.zip", fixture{ID: "truncated", Expected: invalid, Fallback: true})
	return tests
}

func archive(path string, entries ...entry) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := z.Create(e.name)
		check(err)
		_, err = io.WriteString(w, e.data)
		check(err)
	}
	check(z.Close())
	check(os.WriteFile(path, buf.Bytes(), 0o600))
}

func write(path, data string) {
	check(os.WriteFile(path, []byte(data), 0o600))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
