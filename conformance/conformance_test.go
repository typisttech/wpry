package conformance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

const (
	oracleImage     = "wpry-conformance:local"
	oracleBaseLabel = "com.typisttech.wpry.wordpress-image"
	found           = "found"
	missing         = "missing"
	invalid         = "invalid"
)

type HeaderResult struct {
	Outcome string            `json:"outcome"`
	Headers map[string]string `json:"headers"`
}

type oracleResult struct {
	HeaderResult

	Root     string `json:"root"`
	File     string `json:"file"`
	Fallback bool   `json:"fallback"`
}

type cliResult struct {
	HeaderResult

	File  string
	Error string
}

type knownDifference struct {
	issue string
	want  cliResult
}

func TestWordPressConformance(t *testing.T) {
	binary := os.Getenv("WPRY_BIN")
	if !filepath.IsAbs(binary) {
		t.Fatal("set WPRY_BIN to the absolute path of the compiled WPry CLI")
	}
	//gosec:disable G703 -- WPRY_BIN deliberately selects the CLI under test.
	if _, err := os.Stat(binary); err != nil {
		t.Fatalf("stat WPry CLI: %v", err)
	}

	oracle := startOracle(t)
	for i, tc := range conformanceCases() {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()

			input := tc.createInput(t)
			wp := readOracle(ctx, t, oracle, tc, input, i)
			if diff := cmp.Diff(tc.wordpress, wp); diff != "" {
				t.Errorf("WordPress selection and headers (-want +got):\n%s", diff)
			}

			got := runWPry(ctx, t, binary, input, tc.kind)
			assertWPry(t, tc, wp, got)
		})
	}
}

func assertWPry(t *testing.T, tc conformanceCase, wordpress oracleResult, got cliResult) {
	t.Helper()

	want := cliResult{HeaderResult: wordpress.HeaderResult, File: tc.wpryPath}
	if tc.difference != nil {
		want = tc.difference.want
		t.Logf("known difference: %s", tc.difference.issue)
	}
	if diff := cmp.Diff(want.HeaderResult, got.HeaderResult); diff != "" {
		t.Errorf("WPry outcome and headers (-want +got):\n%s", diff)
	}
	if got.File != want.File {
		t.Errorf("WPry path = %q, want %q", got.File, want.File)
	}
	if got.Error != want.Error {
		t.Errorf("WPry error = %q, want %q", got.Error, want.Error)
	}
}

func startOracle(t *testing.T) *testcontainers.DockerContainer {
	t.Helper()

	pin, versions := readOraclePins(t)

	// The suite owns the container and cleans it up itself. Starting Ryuk
	// would otherwise require another image and network access.
	t.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	// Testcontainers joins this prefix with the image reference. A dot keeps
	// the inspected local image ID intact even with a configured registry.
	t.Setenv("TESTCONTAINERS_HUB_IMAGE_NAME_PREFIX", ".")
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	client, err := testcontainers.NewDockerClientWithOpts(ctx)
	if err != nil {
		t.Fatalf("connect to Docker: %v", err)
	}
	defer client.Close()
	imageID := inspectOracleImage(ctx, t, client, pin)

	oracle, err := testcontainers.Run(ctx, imageID,
		testcontainers.WithEntrypoint("sleep"),
		testcontainers.WithCmd("3600"),
		testcontainers.WithHostConfigModifier(func(config *container.HostConfig) {
			config.NetworkMode = "none"
		}),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath:      "oracle.php",
			ContainerFilePath: "/oracle.php",
			FileMode:          0o644,
		}),
	)
	t.Cleanup(func() {
		cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancelCleanup()
		if cleanupErr := testcontainers.TerminateContainer(oracle,
			testcontainers.StopContext(cleanupCtx), testcontainers.StopTimeout(0)); cleanupErr != nil {
			t.Errorf("remove WordPress container: %v", cleanupErr)
		}
	})
	if err != nil {
		t.Fatalf("start offline WordPress container: %v", err)
	}
	actual := oracleExec(ctx, t, oracle, "php", "-r", `
		require "/wordpress/wp-includes/version.php";
		echo "$wp_version ", PHP_VERSION, " ", ZipArchive::LIBZIP_VERSION;
	`)
	if string(actual) != versions {
		t.Fatalf("WordPress/PHP/libzip versions = %q, want %q from versions.env", actual, versions)
	}
	return oracle
}

func readOraclePins(t *testing.T) (string, string) {
	t.Helper()

	data, err := os.ReadFile("versions.env")
	if err != nil {
		t.Fatalf("read oracle pins: %v", err)
	}
	pins := make(map[string]string)
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || value == "" {
			t.Fatalf("invalid oracle pin in versions.env: %q", line)
		}
		pins[key] = value
	}
	for _, key := range []string{"WORDPRESS_IMAGE", "WORDPRESS_VERSION", "PHP_VERSION", "LIBZIP_VERSION"} {
		if pins[key] == "" {
			t.Fatalf("missing %s in versions.env", key)
		}
	}
	return pins["WORDPRESS_IMAGE"], strings.Join([]string{
		pins["WORDPRESS_VERSION"], pins["PHP_VERSION"], pins["LIBZIP_VERSION"],
	}, " ")
}

func inspectOracleImage(ctx context.Context, t *testing.T, client *testcontainers.DockerClient, pin string) string {
	t.Helper()

	explicitID := os.Getenv("WPRY_ORACLE_IMAGE_ID")
	imageRef := oracleImage
	if explicitID != "" {
		imageRef = explicitID
	}
	image, err := client.ImageInspect(ctx, imageRef)
	if err != nil {
		t.Fatalf("prepare the local WordPress image before running conformance: %v", err)
	}
	if explicitID != "" && image.ID != explicitID {
		t.Fatalf("WPRY_ORACLE_IMAGE_ID must be the local image ID, got %q", explicitID)
	}
	if image.Config == nil || image.Config.Labels[oracleBaseLabel] != pin {
		t.Fatalf("image %s was not built from pinned WordPress image %s; run ./conformance/prepare.sh", image.ID, pin)
	}
	return image.ID
}

func readOracle(
	ctx context.Context, t *testing.T, oracle *testcontainers.DockerContainer, tc conformanceCase, input string, i int,
) oracleResult {
	t.Helper()

	oracleDir := fmt.Sprintf("/tmp/wpry-case-%d", i)
	oracleExec(ctx, t, oracle, "mkdir", oracleDir)
	oracleInput := path.Join(oracleDir, filepath.Base(input))
	if err := oracle.CopyFileToContainer(ctx, input, oracleInput, 0o755); err != nil {
		t.Fatalf("copy %s input to WordPress: %v", tc.mode, err)
	}

	output := oracleExec(ctx, t, oracle, "wp", "eval-file", "--skip-wordpress", "--use-include",
		"/oracle.php", tc.kind, tc.mode, oracleInput)
	var result oracleResult
	if err := json.Unmarshal(output, &result); err != nil {
		t.Fatalf("decode WordPress output %q: %v", output, err)
	}
	return result
}

func oracleExec(ctx context.Context, t *testing.T, oracle *testcontainers.DockerContainer, command ...string) []byte {
	t.Helper()

	status, stream, err := oracle.Exec(ctx, command, tcexec.Multiplexed())
	if err != nil {
		t.Fatalf("run %v in WordPress container: %v", command, err)
	}
	output, err := io.ReadAll(stream)
	if err != nil {
		t.Fatalf("read output from %v in WordPress container: %v", command, err)
	}
	if status != 0 {
		t.Fatalf("%v exited %d in WordPress container: %s", command, status, output)
	}
	return output
}

func runWPry(ctx context.Context, t *testing.T, binary, input, kind string) cliResult {
	t.Helper()

	// One worker makes same-kind discovery cases deterministic. Fixtures never
	// contain both a valid plugin and a valid theme at the selected level.
	//gosec:disable G204,G702 -- WPRY_BIN deliberately selects the CLI under test.
	command := exec.CommandContext(ctx, binary, "-parallel=1", input)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			t.Fatalf("run WPry: %v\nstdout: %s\nstderr: %s", err, output, &stderr)
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("unexpected WPry stderr: %s", &stderr)
	}

	var response cliResponse
	if decodeErr := json.Unmarshal(output, &response); decodeErr != nil {
		t.Fatalf("decode WPry output %q: %v", output, decodeErr)
	}
	if err != nil {
		return response.failure(t, output)
	}
	return response.success(t, output, kind)
}

type cliResponse struct {
	File   string            `json:"file"`
	Plugin map[string]string `json:"plugin"`
	Theme  map[string]string `json:"theme"`
	Error  string            `json:"error"`
}

func (response cliResponse) success(t *testing.T, output []byte, kind string) cliResult {
	t.Helper()

	if response.Error != "" {
		t.Fatalf("WPry exited successfully with an error response: %s", output)
	}
	headers, other := response.Plugin, response.Theme
	if kind == "theme" {
		headers, other = other, headers
	}
	if len(headers) == 0 || other != nil {
		t.Fatalf("WPry did not return only %s headers: %s", kind, output)
	}
	return cliResult{HeaderResult: HeaderResult{Outcome: found, Headers: headers}, File: response.File}
}

func (response cliResponse) failure(t *testing.T, output []byte) cliResult {
	t.Helper()

	if response.Error == "" || response.Plugin != nil || response.Theme != nil || response.File != "" {
		t.Fatalf("WPry exited with an invalid error response: %s", output)
	}

	switch {
	case response.Error == "no header found":
		return cliResult{HeaderResult: HeaderResult{Outcome: missing, Headers: map[string]string{}}}
	case strings.HasPrefix(response.Error, "invalid zip: "):
		return cliResult{HeaderResult: HeaderResult{Outcome: invalid, Headers: map[string]string{}}}
	default:
		return cliResult{
			HeaderResult: HeaderResult{Outcome: "error", Headers: map[string]string{}},
			Error:        response.Error,
		}
	}
}
