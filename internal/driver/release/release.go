// Package release talks to GitHub Releases: it resolves the latest tag and
// downloads, verifies and unpacks a zqstack release binary.
package release

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the GitHub web root; releases are served from it.
	DefaultBaseURL = "https://github.com"
	// DefaultRepo is the owner/name of the zq-stack repository.
	DefaultRepo = "zq-xu/zq-stack"

	binaryName   = "zqstack"
	maxArchive   = 512 << 20
	maxChecksums = 1 << 20
	maxBinary    = 1 << 30
)

var tagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$`)

// Asset identifies one platform archive of a release.
type Asset struct {
	Tag, OS, Arch string
}

func (a Asset) archiveName() string {
	return fmt.Sprintf("%s_%s_%s_%s.tar.gz", binaryName, a.Tag, a.OS, a.Arch)
}

// NormalizeTag trims s, adds the "v" prefix and validates the semver shape,
// so a tag can never alter the download URL it is spliced into.
func NormalizeTag(s string) (string, error) {
	tag := strings.TrimSpace(s)
	if !strings.HasPrefix(tag, "v") {
		tag = "v" + tag
	}
	if !tagPattern.MatchString(tag) {
		return "", fmt.Errorf("validate tag %q: want vMAJOR.MINOR.PATCH[-prerelease]", s)
	}
	return tag, nil
}

// Client downloads releases of one GitHub repository.
type Client struct {
	baseURL, repo string
	http          *http.Client
}

// New builds a Client; a nil hc gets a client with a sane overall timeout.
func New(baseURL, repo string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Minute}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), repo: repo, http: hc}
}

// Latest returns the tag of the latest non-prerelease. It follows no
// redirect: /releases/latest answers 302 to /releases/tag/<tag>, which
// avoids the rate-limited REST API.
func (c *Client) Latest(ctx context.Context) (string, error) {
	hc := *c.http
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	url := fmt.Sprintf("%s/%s/releases/latest", c.baseURL, c.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("resolve latest release: %w", err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("resolve latest release: %w", err)
	}
	defer resp.Body.Close()
	tag, err := NormalizeTag(path.Base(resp.Header.Get("Location")))
	if err != nil || resp.StatusCode < 300 || resp.StatusCode > 399 {
		return "", fmt.Errorf("resolve latest release: no published release found at %s", url)
	}
	return tag, nil
}

// get reads a response body of at most limit bytes.
func (c *Client) get(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("download %s: exceeds %d bytes", url, limit)
	}
	return data, nil
}

// Fetch downloads the archive of a, verifies it against the release's
// checksums.txt and returns the zqstack binary it contains.
func (c *Client) Fetch(ctx context.Context, a Asset) ([]byte, error) {
	base := fmt.Sprintf("%s/%s/releases/download/%s", c.baseURL, c.repo, a.Tag)
	archive, err := c.get(ctx, base+"/"+a.archiveName(), maxArchive)
	if err != nil {
		return nil, err
	}
	sums, err := c.get(ctx, base+"/checksums.txt", maxChecksums)
	if err != nil {
		return nil, err
	}
	if err := verifyChecksum(archive, sums, a.archiveName()); err != nil {
		return nil, err
	}
	return extractBinary(archive)
}
