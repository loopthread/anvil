package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/httpx"
)

// ghAsset is one downloadable file attached to a GitHub release.
type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest,omitempty"` // "sha256:<hex>" when the API provides it
	Size               int64  `json:"size"`
}

// ghRelease is the subset of the GitHub releases API the updater needs.
type ghRelease struct {
	TagName         string    `json:"tag_name"`
	Name            string    `json:"name"`
	HTMLURL         string    `json:"html_url"`
	Prerelease      bool      `json:"prerelease"`
	TargetCommitish string    `json:"target_commitish"`
	Body            string    `json:"body"`
	PublishedAt     time.Time `json:"published_at"`
	Assets          []ghAsset `json:"assets"`

	// Version and Commit are normalised from the manifest (preferred) or
	// the fields above.
	Version  string
	Commit   string
	Manifest *ghManifest
}

// ManifestAssetName is the machine-readable release manifest attached by the
// shared loopthread/workflows publish workflow.
const ManifestAssetName = "manifest.json"

// ghManifest is the release manifest: the authoritative version, commit and
// asset checksums for a release. Updaters must not parse release titles or
// tags when a manifest is present.
type ghManifest struct {
	SchemaVersion int               `json:"schemaVersion"`
	App           string            `json:"app"`
	Version       string            `json:"version"`
	Channel       string            `json:"channel"`
	Tag           string            `json:"tag"`
	Commit        string            `json:"commit"`
	PublishedAt   time.Time         `json:"publishedAt"`
	Assets        []ghManifestAsset `json:"assets"`
}

type ghManifestAsset struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// assetSHA256 returns the manifest checksum for name ("" when absent).
func (m *ghManifest) assetSHA256(name string) string {
	for _, a := range m.Assets {
		if a.Name == name {
			return strings.ToLower(strings.TrimSpace(a.SHA256))
		}
	}
	return ""
}

// assetSize returns the manifest size for name (0 when absent).
func (m *ghManifest) assetSize(name string) int64 {
	for _, a := range m.Assets {
		if a.Name == name {
			return a.Size
		}
	}
	return 0
}

// fetchRelease loads the channel's current release: the latest stable
// release, or the moving `unstable` prerelease built from main.
func (m *Manager) fetchRelease(ctx context.Context, channel string) (ghRelease, error) {
	endpoint := "latest"
	if channel == ChannelUnstable {
		endpoint = "tags/unstable"
	}
	url := fmt.Sprintf("%s/repos/%s/releases/%s", m.apiBase, m.repo, endpoint)
	req, err := httpx.NewRequest(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ghRelease{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := httpx.API.Do(req)
	if err != nil {
		return ghRelease{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		if channel == ChannelUnstable {
			return ghRelease{}, fmt.Errorf("%w: the unstable channel has not published a build yet", ErrNoRelease)
		}
		return ghRelease{}, fmt.Errorf("%w: no stable release exists yet", ErrNoRelease)
	}
	if resp.StatusCode != http.StatusOK {
		return ghRelease{}, fmt.Errorf("github releases api status %d", resp.StatusCode)
	}
	var rel ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return ghRelease{}, err
	}
	if isHexCommit(rel.TargetCommitish) {
		rel.Commit = strings.ToLower(strings.TrimSpace(rel.TargetCommitish))
	}
	// The manifest is authoritative when present. Older releases predate it,
	// so fall back to the tag/title and SHA256SUMS.txt for those.
	for i := range rel.Assets {
		if rel.Assets[i].Name != ManifestAssetName {
			continue
		}
		manifest, err := m.fetchManifest(ctx, rel.Assets[i].BrowserDownloadURL)
		if err != nil {
			return ghRelease{}, fmt.Errorf("read release manifest: %w", err)
		}
		rel.Manifest = manifest
		if v := strings.TrimSpace(strings.TrimPrefix(manifest.Version, "v")); v != "" {
			rel.Version = v
		}
		if commit := strings.TrimSpace(manifest.Commit); commit != "" {
			if !isHexCommit(commit) {
				return ghRelease{}, fmt.Errorf("release manifest has invalid commit %q", commit)
			}
			rel.Commit = strings.ToLower(commit)
		}
		break
	}
	if rel.Version == "" {
		rel.Version = releaseVersion(channel, rel)
	}
	return rel, nil
}

// fetchManifest downloads and validates a release's manifest.json.
func (m *Manager) fetchManifest(ctx context.Context, url string) (*ghManifest, error) {
	req, err := httpx.NewRequest(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	var manifest ghManifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&manifest); err != nil {
		return nil, err
	}
	if manifest.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported manifest schema %d", manifest.SchemaVersion)
	}
	if strings.TrimSpace(manifest.Version) == "" {
		return nil, fmt.Errorf("manifest has no version")
	}
	return &manifest, nil
}

// releaseVersion derives the stamped build version of a release. Stable
// releases carry it in the tag (v0.2.0). The moving `unstable` prerelease is
// titled with the stamped version identifier, so the title is authoritative;
// its tag alone ("unstable") says nothing about the build.
func releaseVersion(channel string, rel ghRelease) string {
	if channel == ChannelUnstable {
		if name := strings.TrimSpace(rel.Name); looksLikeVersion(name) {
			return strings.TrimPrefix(name, "v")
		}
	}
	return strings.TrimPrefix(rel.TagName, "v")
}

// looksLikeVersion reports whether s (with an optional leading "v") starts
// with a digit and contains a dot, i.e. plausibly is a stamped version.
func looksLikeVersion(s string) bool {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if s == "" || s[0] < '0' || s[0] > '9' {
		return false
	}
	return strings.Contains(s, ".")
}

func isHexCommit(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) < 7 || len(s) > 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// assetDigestSHA256 extracts the hex digest from a GitHub asset digest
// ("sha256:<hex>"), returning "" for other algorithms or absence.
func assetDigestSHA256(digest string) string {
	algo, hexDigest, ok := strings.Cut(strings.TrimSpace(digest), ":")
	if !ok || !strings.EqualFold(algo, "sha256") {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(hexDigest))
}

// fetchChecksum downloads a SHA256SUMS.txt and returns the digest recorded
// for name ("" when the file has no entry for it).
func (m *Manager) fetchChecksum(ctx context.Context, sumsURL, name string) (string, error) {
	req, err := httpx.NewRequest(ctx, http.MethodGet, sumsURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return ParseSHA256SUMS(string(data), name), nil
}

// ParseSHA256SUMS reads a SHA256SUMS.txt body ("<hex>  <name>" per line, as
// written by scripts/release.sh) and returns the digest for name.
func ParseSHA256SUMS(body, name string) string {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		entry := strings.TrimPrefix(fields[1], "*") // tolerate binary-mode marker
		if entry == name {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}
