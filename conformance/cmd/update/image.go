package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

func checkedImage(ctx context.Context, wordpress, phpBranch, php string) (string, string, error) {
	const probe = `require "/usr/src/wordpress/wp-includes/version.php";
echo "$wp_version ", PHP_VERSION, " ", ZipArchive::LIBZIP_VERSION;`

	tag := fmt.Sprintf("docker.io/library/wordpress:%s-php%s-fpm-alpine", wordpress, phpBranch)
	//gosec:disable G204 -- The image tag contains only validated version numbers.
	inspect := exec.CommandContext(
		ctx,
		"docker",
		"buildx",
		"imagetools",
		"inspect",
		"--format",
		"{{json .Manifest}}",
		tag,
	)
	inspect.Stderr = os.Stderr
	manifest, err := inspect.Output()
	if err != nil {
		return "", "", fmt.Errorf("inspect %s: %w", tag, err)
	}
	digest, err := manifestDigest(tag, manifest)
	if err != nil {
		return "", "", err
	}

	image := tag + "@" + digest
	//gosec:disable G204 -- The image reference contains the validated tag and digest.
	verify := exec.CommandContext(
		ctx,
		"docker",
		"run",
		"--rm",
		"--network",
		"none",
		"--entrypoint",
		"php",
		image,
		"-r",
		probe,
	)
	verify.Stderr = os.Stderr
	observed, err := verify.Output()
	if err != nil {
		return "", "", fmt.Errorf("check installed versions in %s: %w", image, err)
	}
	libzip, err := checkedLibzip(tag, wordpress, php, string(observed))
	if err != nil {
		return "", "", err
	}
	return image, libzip, nil
}

func manifestDigest(tag string, data []byte) (string, error) {
	var manifest struct {
		Digest    string `json:"digest"`
		Manifests []struct {
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", fmt.Errorf("decode the manifest for %s: %w", tag, err)
	}
	linux := make(map[string]bool)
	for _, entry := range manifest.Manifests {
		if entry.Platform.OS == "linux" {
			linux[entry.Platform.Architecture] = true
		}
	}
	if !linux["amd64"] || !linux["arm64"] {
		return "", fmt.Errorf("%s needs to support both Linux amd64 and arm64", tag)
	}
	if !regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(manifest.Digest) {
		return "", fmt.Errorf("%s did not resolve to a SHA-256 digest", tag)
	}
	return manifest.Digest, nil
}

func checkedLibzip(tag, wordpress, php, observed string) (string, error) {
	versions := strings.Fields(observed)
	if len(versions) != 3 {
		return "", fmt.Errorf("expected three version values from %s, got %q", tag, observed)
	}
	if versions[0] != wordpress || versions[1] != php {
		return "", fmt.Errorf("%s contains WordPress %s and PHP %s, expected WordPress %s and PHP %s",
			tag, versions[0], versions[1], wordpress, php)
	}
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(versions[2]) {
		return "", fmt.Errorf("unexpected libzip version %q in %s", versions[2], tag)
	}
	return versions[2], nil
}
