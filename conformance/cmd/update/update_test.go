package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type fixtureResponses map[string]string

func (f fixtureResponses) RoundTrip(req *http.Request) (*http.Response, error) {
	body, ok := f[req.URL.String()]
	if !ok {
		return nil, fmt.Errorf("unexpected request for %s", req.URL)
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestLatestWordPress(t *testing.T) {
	t.Parallel()
	client := &http.Client{Transport: fixtureResponses{
		wordPressReleases: `{"offers":[
			{"response":"upgrade","version":"7.3-RC1"},
			{"response":"autoupdate","version":"7.2.1"},
			{"response":"upgrade","version":"7.2"}
		]}`,
	}}
	const want = "7.2"
	got, err := latestWordPress(t.Context(), client)
	if err != nil || got != want {
		t.Fatalf("latestWordPress() = %q, %v; want %q, nil", got, err, want)
	}
}

func TestLatestCompatiblePHP(t *testing.T) {
	t.Parallel()
	const matrix = `
<table>
  <tr><th>WP / PHP Version</th><th>9.8</th><th>9.7</th><th>9.6</th><th>9.5</th></tr>
  <tr><td>6.2</td><td>Y</td><td>Y</td><td>Y</td><td>Y</td></tr>
</table>
<table>
  <tr><th>WP / PHP Version</th><th><a>8.9</a></th><th><a>8.10</a></th><th>9.0</th><th>9.1</th></tr>
  <tr><td><a>7.2</a></td><td>Y</td><td><strong>Y</strong></td><td>Y*</td><td>Y</td></tr>
</table>`
	const releases = `{"8":{"supported_versions":["8.9","8.10"]},"9":{"supported_versions":["9.0"]}}`
	const branch = "8.10"
	for _, tc := range []struct {
		name    string
		version string
		wantErr bool
	}{
		{name: "stable", version: "8.10.4"},
		{name: "prerelease", version: "8.10.5RC1", wantErr: true},
		{name: "other branch", version: "8.9.4", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &http.Client{Transport: fixtureResponses{
				phpCompatibility:                   matrix,
				phpReleases:                        releases,
				phpReleases + "&version=" + branch: fmt.Sprintf(`{"version":%q}`, tc.version),
			}}
			gotBranch, gotVersion, err := latestCompatiblePHP(t.Context(), client, "7.2.1")
			if (err != nil) != tc.wantErr {
				t.Fatalf("latestCompatiblePHP() error = %v; want error %t", err, tc.wantErr)
			}
			if err == nil && (gotBranch != branch || gotVersion != tc.version) {
				t.Fatalf("latestCompatiblePHP() = %q, %q; want %q, %q", gotBranch, gotVersion, branch, tc.version)
			}
		})
	}
}

func TestManifestDigest(t *testing.T) {
	t.Parallel()
	const template = `{"digest":%q,"manifests":[
		{"platform":{"os":"linux","architecture":"amd64"}},
		{"platform":{"os":%q,"architecture":"arm64"}},
		{"platform":{"os":"unknown","architecture":"unknown"}}
	]}`
	digest := "sha256:" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name    string
		digest  string
		os      string
		wantErr bool
	}{
		{name: "valid", os: "linux", digest: digest},
		{name: "missing Linux arm64", os: "windows", digest: digest, wantErr: true},
		{name: "invalid digest", os: "linux", digest: "sha256:abc", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := manifestDigest("wordpress:test", fmt.Appendf(nil, template, tc.digest, tc.os))
			if (err != nil) != tc.wantErr {
				t.Fatalf("manifestDigest() error = %v; want error %t", err, tc.wantErr)
			}
			if err == nil && got != digest {
				t.Errorf("manifestDigest() = %q; want %q", got, digest)
			}
		})
	}
}

func TestCheckedLibzip(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		observed string
		want     string
	}{
		{observed: "7.2 8.6.1 1.12.1\n", want: "1.12.1"},
		{observed: "7.1 8.6.1 1.12.1"},
		{observed: "7.2 8.6.0 1.12.1"},
		{observed: "7.2 8.6.1 1.12.1-dev"},
		{observed: "7.2 8.6.1"},
	} {
		t.Run(strings.TrimSpace(tc.observed), func(t *testing.T) {
			t.Parallel()
			got, err := checkedLibzip("wordpress:test", "7.2", "8.6.1", tc.observed)
			if got != tc.want || (err != nil) != (tc.want == "") {
				t.Errorf("checkedLibzip() = %q, %v; want %q and error %t", got, err, tc.want, tc.want == "")
			}
		})
	}
}

func TestUpdatePins(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(pinsFile, []byte("WORDPRESS_VERSION=7.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const content = "WORDPRESS_VERSION=7.2\n"
	changed, err := updatePins(content)
	if err != nil || !changed {
		t.Fatalf("updatePins() = %t, %v; want true, nil", changed, err)
	}
	got, err := os.ReadFile(pinsFile)
	if err != nil || string(got) != content {
		t.Fatalf("os.ReadFile() = %q, %v; want %q, nil", got, err, content)
	}
	changed, err = updatePins(content)
	if err != nil || changed {
		t.Errorf("updatePins() = %t, %v; want false, nil", changed, err)
	}
}
