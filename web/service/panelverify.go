package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Verifying a downloaded panel binary.
//
// The architecture check only proves the file is SOME Linux binary. This proves it
// is the released one: a truncated transfer, a caching proxy's stale copy or a
// half-uploaded asset would otherwise be renamed over the running panel. It is not a
// defence against whoever controls the release itself.

var sha256Line = regexp.MustCompile(`(?i)^\s*([0-9a-f]{64})\b`)

// verifyPanelDownload checks the file at path against the digest published for
// url, and fails when there is none to check against.
func verifyPanelDownload(ctx context.Context, path, url string) error {
	want, err := publishedSHA256(ctx, url)
	if err != nil {
		return fmt.Errorf("the update could not be verified, so it was not installed: %w", err)
	}
	have, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if have != want {
		return fmt.Errorf("the downloaded update does not match its published SHA-256 (published %s, downloaded %s), so it was not installed", want, have)
	}
	return nil
}

func publishedSHA256(ctx context.Context, url string) (string, error) {
	sum, err := fetchSHA256File(ctx, url+".sha256")
	if err == nil {
		return sum, nil
	}
	// A release older than the .sha256 files: GitHub's own record of the asset, only
	// when url is that release's asset and not an operator's own download address.
	if url == releaseDownloadURL(PanelRepo) {
		if rel, fromAPI, relErr := fetchLatestPanelRelease(PanelRepo); relErr == nil && fromAPI && rel != nil {
			for _, asset := range rel.Assets {
				if asset.Name == PanelAsset {
					if hash, ok := strings.CutPrefix(strings.ToLower(asset.Digest), "sha256:"); ok && len(hash) == 64 {
						return hash, nil
					}
				}
			}
		}
	}
	return "", err
}

func fetchSHA256File(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "vpn-ui")
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("no SHA-256 is published at %s (HTTP %d)", url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	if err != nil {
		return "", err
	}
	m := sha256Line.FindSubmatch(body)
	if m == nil {
		return "", fmt.Errorf("%s does not hold a SHA-256", url)
	}
	return strings.ToLower(string(m[1])), nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
