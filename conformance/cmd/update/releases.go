package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	wordPressReleases = "https://api.wordpress.org/core/version-check/1.7/"
	phpCompatibility  = "https://make.wordpress.org/core/handbook/references/php-compatibility-and-wordpress-versions/"
	phpReleases       = "https://www.php.net/releases/index.php?json=1"
)

type wordPressOffer struct {
	Response string `json:"response"`
	Version  string `json:"version"`
}

type phpRelease struct {
	SupportedVersions []string `json:"supported_versions"`
	Version           string   `json:"version"`
}

func latestWordPress(ctx context.Context, client *http.Client) (string, error) {
	response, err := fetchJSON[struct {
		Offers []wordPressOffer `json:"offers"`
	}](ctx, client, wordPressReleases)
	if err != nil {
		return "", err
	}
	return stableWordPressOffer(response.Offers)
}

func stableWordPressOffer(offers []wordPressOffer) (string, error) {
	stable := regexp.MustCompile(`^\d+\.\d+(?:\.\d+)?$`)
	for _, offer := range offers {
		if offer.Response == "upgrade" && stable.MatchString(offer.Version) {
			return offer.Version, nil
		}
	}
	return "", errors.New("the WordPress release API did not offer a stable upgrade")
}

func latestCompatiblePHP(ctx context.Context, client *http.Client, wordpress string) (string, string, error) {
	matrix, err := fetch(ctx, client, phpCompatibility)
	if err != nil {
		return "", "", err
	}
	releases, err := fetchJSON[map[string]phpRelease](ctx, client, phpReleases)
	if err != nil {
		return "", "", err
	}
	wpBranch := strings.Join(strings.SplitN(wordpress, ".", 3)[:2], ".")
	branch, err := compatiblePHPBranch(bytes.NewReader(matrix), wpBranch, releases)
	if err != nil {
		return "", "", err
	}
	release, err := fetchJSON[phpRelease](ctx, client, phpReleases+"&version="+branch)
	if err != nil {
		return "", "", err
	}
	stablePatch := regexp.MustCompile(`^` + regexp.QuoteMeta(branch) + `\.\d+$`)
	if !stablePatch.MatchString(release.Version) {
		return "", "", fmt.Errorf("the PHP release API did not return a stable patch for PHP %s", branch)
	}
	return branch, release.Version, nil
}

func compatiblePHPBranch(matrix io.Reader, wpBranch string, releases map[string]phpRelease) (string, error) {
	page, err := html.Parse(matrix)
	if err != nil {
		return "", fmt.Errorf("parse the PHP compatibility table: %w", err)
	}
	columns, support := phpCompatibilityRow(page, wpBranch)
	if len(columns) == 0 {
		return "", fmt.Errorf("the PHP compatibility table has no matching row for WordPress %s", wpBranch)
	}

	stable := make(map[string]bool)
	for _, release := range releases {
		for _, branch := range release.SupportedVersions {
			stable[branch] = true
		}
	}

	branch := newestSupportedPHP(columns, support, stable)
	if branch == "" {
		return "", fmt.Errorf("no stable PHP branch is listed as supported by WordPress %s", wpBranch)
	}
	return branch, nil
}

func phpCompatibilityRow(page *html.Node, wpBranch string) ([]string, []string) {
	for table := range page.Descendants() {
		if table.DataAtom != atom.Table {
			continue
		}
		columns, support := phpTableRows(table, wpBranch)
		if len(columns) > 1 && len(columns) == len(support) {
			return columns[1:], support[1:]
		}
	}
	return nil, nil
}

func phpTableRows(table *html.Node, wpBranch string) ([]string, []string) {
	var columns, support []string
	for row := range table.Descendants() {
		if row.DataAtom != atom.Tr {
			continue
		}
		cells := cellTexts(row)
		if len(cells) == 0 {
			continue
		}
		switch cells[0] {
		case "WP / PHP Version":
			columns = cells
		case wpBranch:
			support = cells
		}
	}
	return columns, support
}

func cellTexts(row *html.Node) []string {
	var cells []string
	for cell := range row.ChildNodes() {
		if cell.DataAtom != atom.Th && cell.DataAtom != atom.Td {
			continue
		}
		var content strings.Builder
		for node := range cell.Descendants() {
			if node.Type == html.TextNode {
				content.WriteString(node.Data)
			}
		}
		cells = append(cells, strings.TrimSpace(content.String()))
	}
	return cells
}

func newestSupportedPHP(columns, support []string, stable map[string]bool) string {
	var best string
	var bestMajor, bestMinor uint64
	for i, branch := range columns {
		if support[i] != "Y" || !stable[branch] {
			continue
		}
		majorText, minorText, _ := strings.Cut(branch, ".")
		major, majorErr := strconv.ParseUint(majorText, 10, 64)
		minor, minorErr := strconv.ParseUint(minorText, 10, 64)
		if majorErr != nil || minorErr != nil {
			continue
		}
		if major > bestMajor || major == bestMajor && minor > bestMinor || best == "" {
			best, bestMajor, bestMinor = branch, major, minor
		}
	}
	return best
}

func fetchJSON[T any](ctx context.Context, client *http.Client, url string) (T, error) {
	var value T
	body, err := fetch(ctx, client, url)
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(body, &value); err != nil {
		return value, fmt.Errorf("decode JSON from %s: %w", url, err)
	}
	return value, nil
}

func fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	const maxResponseSize = 4 << 20
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("prepare request for %s: %w", url, err)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxResponseSize+1))
	if err != nil {
		return nil, fmt.Errorf("read response from %s: %w", url, err)
	}
	if res.StatusCode != http.StatusOK {
		detail := strings.TrimSpace(string(body[:min(len(body), 4096)]))
		return nil, fmt.Errorf("fetch %s: %s: %s", url, res.Status, detail)
	}
	if len(body) > maxResponseSize {
		return nil, fmt.Errorf("response from %s exceeds %d bytes", url, maxResponseSize)
	}
	return body, nil
}
