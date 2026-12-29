package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const pinsFile = "versions.env"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := update(ctx)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func update(ctx context.Context) error {
	client := &http.Client{Timeout: 30 * time.Second}
	wordpress, err := latestWordPress(ctx, client)
	if err != nil {
		return err
	}
	phpBranch, php, err := latestCompatiblePHP(ctx, client, wordpress)
	if err != nil {
		return err
	}
	image, libzip, err := checkedImage(ctx, wordpress, phpBranch, php)
	if err != nil {
		return err
	}

	content := fmt.Sprintf(`# Updated by conformance/cmd/update.
WORDPRESS_VERSION=%s
PHP_VERSION=%s
LIBZIP_VERSION=%s
WORDPRESS_IMAGE=%s
`, wordpress, php, libzip, image)
	changed, err := updatePins(content)
	if err != nil {
		return err
	}
	if changed {
		fmt.Printf("Pinned WordPress %s, PHP %s and libzip %s.\n", wordpress, php, libzip)
	} else {
		fmt.Println("The WordPress environment pins are current.")
	}
	return nil
}

func updatePins(content string) (bool, error) {
	current, err := os.ReadFile(pinsFile)
	if err != nil {
		return false, fmt.Errorf("read pins: %w", err)
	}
	if string(current) == content {
		return false, nil
	}

	temp, err := os.MkdirTemp(".", ".update-pins-")
	if err != nil {
		return false, fmt.Errorf("stage pins: %w", err)
	}
	defer os.RemoveAll(temp)

	candidate := filepath.Join(temp, pinsFile)
	//gosec:disable G306 -- The pins are a public, tracked file.
	if err := os.WriteFile(candidate, []byte(content), 0o644); err != nil {
		return false, fmt.Errorf("write candidate pins: %w", err)
	}
	if err := os.Rename(candidate, pinsFile); err != nil {
		return false, fmt.Errorf("replace pins: %w", err)
	}
	return true, nil
}
