// Package update checks GitHub Releases for a newer Anvil and, for
// self-contained binaries, installs it in place.
//
// Two channels exist: "stable" follows tagged releases (vX.Y.Z), and
// "unstable" follows the moving `unstable` prerelease that CI rebuilds from
// every push to main. Releases carry manifest.json; the updater takes the
// version, commit and asset checksums from it and only falls back to tags and
// SHA256SUMS.txt for releases that predate the manifest. Installs are hybrid:
// raw binaries replace themselves after SHA256 verification, while packaged installs (.deb/.rpm, the Windows
// NSIS installer, a macOS .app bundle, Docker) only report that an update is
// available, because replacing the file would fight the package manager or
// container image.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/loopthread/anvil/internal/core/archive"
	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/download"
	"github.com/loopthread/anvil/internal/core/progress"
)

// Channels.
const (
	ChannelStable   = "stable"
	ChannelUnstable = "unstable"
)

// Build kinds, matching the release asset names
// anvil-<version>-<kind>-<os>-<arch>.*.
const (
	KindDesktop = "desktop"
	KindServer  = "server"
)

// DefaultRepo is the GitHub repository releases are fetched from.
const DefaultRepo = "loopthread/anvil"

// CheckTTL bounds how often a non-forced Check hits the GitHub API: startup
// checks reuse the cached result for this long.
const CheckTTL = 24 * time.Hour

// ErrNoRelease is returned when the channel has no release published yet
// (for example `unstable` before the first push-to-main build).
var ErrNoRelease = errors.New("no release published yet")

// ErrNotSelfInstall is returned by Apply when the running binary must not be
// replaced in place; Status.Method and Status.Reason say why.
var ErrNotSelfInstall = errors.New("this install is updated through its package manager or container image")

// Status is the result of a check: what is running, what is available, and
// how an available update may be installed.
type Status struct {
	// Current is the running build.
	CurrentVersion string
	CurrentCommit  string
	Channel        string
	Kind           string

	// Latest is the newest release on the channel ("" until checked).
	LatestVersion string
	LatestCommit  string
	LatestURL     string // release page, for packaged installs
	PublishedAt   time.Time

	// Asset is the download for this build's kind/OS/arch ("" when the
	// release has none).
	AssetName string
	AssetURL  string
	SHA256    string // checksum of AssetName from the release

	Available   bool
	CheckedAt   time.Time
	DevBuild    bool   // plain local build (no stamped version/commit)
	SelfInstall bool   // may replace the running binary in place
	Method      string // "self", "package", "docker", or "manual"
	Reason      string // why Method is not "self"
}

// Manager checks for and applies Anvil updates.
type Manager struct {
	Paths    config.Paths
	Progress *progress.Manager

	// CurrentVersion/CurrentCommit are the running build's identity,
	// stamped at release time (see internal/cli).
	CurrentVersion string
	CurrentCommit  string

	// Kind selects the release asset ("desktop" or "server"); empty uses
	// the build-tag default.
	Kind string

	apiBase string
	repo    string

	goos   string
	goarch string

	exeFn         func() (string, error)
	packagedProbe func(exe string) string // "" when not packaged
	dockerProbe   func() bool
	checkMu       sync.Mutex
	applyMu       sync.Mutex
}

// NewManager builds a Manager for the running build.
func NewManager(paths config.Paths, prog *progress.Manager, version, commit string) *Manager {
	return &Manager{
		Paths:          paths,
		Progress:       prog,
		CurrentVersion: version,
		CurrentCommit:  commit,
		Kind:           BuildKind,
		apiBase:        "https://api.github.com",
		repo:           DefaultRepo,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		exeFn:          func() (string, error) { return os.Executable() },
		packagedProbe:  defaultPackagedProbe,
		dockerProbe:    inDocker,
	}
}

// NormalizeChannel maps anything unknown to the stable channel.
func NormalizeChannel(channel string) string {
	if strings.EqualFold(strings.TrimSpace(channel), ChannelUnstable) {
		return ChannelUnstable
	}
	return ChannelStable
}

// DevBuild reports whether this is a plain local build without a stamped
// release version or commit. Dev builds still check manually, but automatic
// startup checks skip them so developing never prompts a self-replace.
func (m *Manager) DevBuild() bool {
	return strings.TrimSpace(m.CurrentVersion) == "0.1.0-dev" && strings.TrimSpace(m.CurrentCommit) == ""
}

type cacheEntry struct {
	CheckedAt     time.Time `json:"checkedAt"`
	Channel       string    `json:"channel"`
	LatestVersion string    `json:"latestVersion"`
	LatestCommit  string    `json:"latestCommit"`
	LatestURL     string    `json:"latestUrl"`
	PublishedAt   time.Time `json:"publishedAt"`
	AssetName     string    `json:"assetName"`
	AssetURL      string    `json:"assetUrl"`
	SHA256        string    `json:"sha256"`
}

func (m *Manager) cachePath() string {
	if m.Paths.Cache == "" {
		return ""
	}
	return filepath.Join(m.Paths.Cache, "update-check.json")
}

func (m *Manager) loadCache() (cacheEntry, bool) {
	path := m.cachePath()
	if path == "" {
		return cacheEntry{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, false
	}
	var e cacheEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return cacheEntry{}, false
	}
	return e, true
}

func (m *Manager) saveCache(e cacheEntry) {
	path := m.cachePath()
	if path == "" {
		return
	}
	data, err := json.Marshal(e)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, path)
}

func (m *Manager) clearCache() {
	if path := m.cachePath(); path != "" {
		_ = os.Remove(path)
	}
}

// baseStatus fills in everything that does not depend on the network.
func (m *Manager) baseStatus(channel string) Status {
	st := Status{
		CurrentVersion: strings.TrimSpace(m.CurrentVersion),
		CurrentCommit:  strings.TrimSpace(m.CurrentCommit),
		Channel:        channel,
		Kind:           m.kind(),
		DevBuild:       m.DevBuild(),
	}
	if exe, err := m.exeFn(); err == nil && exe != "" {
		st.SelfInstall, st.Method, st.Reason = m.installMethod(exe)
	} else {
		st.Method = "manual"
		st.Reason = "could not locate the running executable"
	}
	return st
}

func (m *Manager) kind() string {
	if m.Kind == KindServer || m.Kind == KindDesktop {
		return m.Kind
	}
	return BuildKind
}

// Snapshot returns the current status using only the cached check result
// (when it matches channel); it never touches the network. App startup uses
// it to decide whether a check (or a dev-build skip) applies.
func (m *Manager) Snapshot(channel string) Status {
	channel = NormalizeChannel(channel)
	st := m.baseStatus(channel)
	if e, ok := m.loadCache(); ok && e.Channel == channel {
		m.applyEntry(&st, e)
	}
	return st
}

// Check looks up the newest release on channel. Unless force is set, a
// result cached within CheckTTL is reused so app startup stays quiet and
// GitHub's unauthenticated rate limit is respected.
func (m *Manager) Check(ctx context.Context, channel string, force bool) (Status, error) {
	channel = NormalizeChannel(channel)
	m.checkMu.Lock()
	defer m.checkMu.Unlock()

	st := m.baseStatus(channel)
	if !force {
		if e, ok := m.loadCache(); ok && e.Channel == channel && time.Since(e.CheckedAt) < CheckTTL {
			m.applyEntry(&st, e)
			return st, nil
		}
	}

	rel, err := m.fetchRelease(ctx, channel)
	if err != nil {
		return st, err
	}
	st.LatestVersion = rel.Version
	st.LatestCommit = rel.Commit
	st.LatestURL = rel.HTMLURL
	st.PublishedAt = rel.PublishedAt
	st.Available = updateAvailable(channel, st.CurrentVersion, st.CurrentCommit, rel.Version, rel.Commit)

	assetName := AssetName(m.kind(), m.goos, m.goarch, rel.Version)
	var asset *ghAsset
	var sums *ghAsset
	for i := range rel.Assets {
		switch rel.Assets[i].Name {
		case assetName:
			asset = &rel.Assets[i]
		case "SHA256SUMS.txt":
			sums = &rel.Assets[i]
		}
	}
	if asset == nil {
		return st, fmt.Errorf("release %s has no asset for %s %s/%s", rel.Version, m.kind(), m.goos, m.goarch)
	}
	st.AssetName = asset.Name
	st.AssetURL = asset.BrowserDownloadURL
	if rel.Manifest != nil {
		// The manifest is authoritative: it names the exact asset and its
		// checksum. Never fall back to weaker sources when it is present.
		st.SHA256 = rel.Manifest.assetSHA256(asset.Name)
		if st.SHA256 == "" {
			return st, fmt.Errorf("release manifest has no checksum for %s", asset.Name)
		}
		if size := rel.Manifest.assetSize(asset.Name); size > 0 && asset.Size > 0 && size != asset.Size {
			return st, fmt.Errorf("release manifest size %d does not match asset size %d for %s", size, asset.Size, asset.Name)
		}
	} else {
		st.SHA256 = assetDigestSHA256(asset.Digest)
	}
	if st.SHA256 == "" && sums != nil {
		sum, err := m.fetchChecksum(ctx, sums.BrowserDownloadURL, asset.Name)
		if err != nil {
			// Without a checksum the update can be announced but never
			// self-installed; surface the failure to manual checks.
			return st, fmt.Errorf("read release checksums: %w", err)
		}
		st.SHA256 = sum
	}
	if st.SHA256 == "" {
		st.SelfInstall = false
		st.Method = "manual"
		st.Reason = "release carries no SHA256 checksum for the asset; refusing to self-install an unverified download"
	}

	e := cacheEntry{
		CheckedAt:     time.Now().UTC(),
		Channel:       channel,
		LatestVersion: st.LatestVersion,
		LatestCommit:  st.LatestCommit,
		LatestURL:     st.LatestURL,
		PublishedAt:   st.PublishedAt,
		AssetName:     st.AssetName,
		AssetURL:      st.AssetURL,
		SHA256:        st.SHA256,
	}
	st.CheckedAt = e.CheckedAt
	m.saveCache(e)
	return st, nil
}

func (m *Manager) applyEntry(st *Status, e cacheEntry) {
	st.LatestVersion = e.LatestVersion
	st.LatestCommit = e.LatestCommit
	st.LatestURL = e.LatestURL
	st.PublishedAt = e.PublishedAt
	st.AssetName = e.AssetName
	st.AssetURL = e.AssetURL
	st.SHA256 = e.SHA256
	st.CheckedAt = e.CheckedAt
	st.Available = updateAvailable(st.Channel, st.CurrentVersion, st.CurrentCommit, e.LatestVersion, e.LatestCommit)
	if st.SHA256 == "" && st.SelfInstall {
		st.SelfInstall = false
		st.Method = "manual"
		st.Reason = "release carries no SHA256 checksum for the asset; refusing to self-install an unverified download"
	}
}

// updateAvailable decides whether latest beats current on a channel. Stable
// compares semver; unstable builds are identified by their stamped version
// and commit, so any difference counts as an update.
func updateAvailable(channel, curVersion, curCommit, latestVersion, latestCommit string) bool {
	latestVersion = strings.TrimSpace(strings.TrimPrefix(latestVersion, "v"))
	if latestVersion == "" {
		return false
	}
	if NormalizeChannel(channel) == ChannelUnstable {
		cur := strings.TrimSpace(strings.TrimPrefix(curVersion, "v"))
		if cur != latestVersion {
			return true
		}
		curCommit = strings.TrimSpace(curCommit)
		latestCommit = strings.TrimSpace(latestCommit)
		return curCommit != "" && latestCommit != "" && curCommit != latestCommit
	}
	return compareSemver(latestVersion, strings.TrimPrefix(strings.TrimSpace(curVersion), "v")) > 0
}

// Apply downloads the available update, verifies it, and replaces the
// running binary. Packaged installs return the Status with ErrNotSelfInstall
// so the caller can point at LatestURL instead. A restart is required to run
// the new binary; that is up to the caller/UI.
func (m *Manager) Apply(ctx context.Context, channel string) (st Status, err error) {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()

	st, err = m.Check(ctx, channel, false)
	if err != nil {
		return st, err
	}
	if !st.Available {
		return st, nil
	}
	if !st.SelfInstall {
		return st, fmt.Errorf("%w: %s", ErrNotSelfInstall, st.Reason)
	}
	if st.SHA256 == "" || st.AssetURL == "" {
		return st, errors.New("update has no verified download to install")
	}
	exe, err := m.exeFn()
	if err != nil {
		return st, fmt.Errorf("locate running executable: %w", err)
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}

	task := m.Progress.Start(ctx, progress.KindAppUpdate, fmt.Sprintf("Updating Anvil to %s", st.LatestVersion), "")
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)

	workDir, err := os.MkdirTemp(m.downloadDir(), ".update-*")
	if err != nil {
		return st, err
	}
	defer os.RemoveAll(workDir)

	task.Stage("Downloading " + st.AssetName)
	archivePath := filepath.Join(workDir, st.AssetName)
	if err := download.ToFileVerified(ctx, nil, st.AssetURL, archivePath, nil, task, "sha256", st.SHA256); err != nil {
		m.clearCache() // a stale checksum must not poison the next attempt
		return st, fmt.Errorf("download update: %w", err)
	}

	task.Stage("Extracting update")
	stageDir := filepath.Join(workDir, "extracted")
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return st, err
	}
	if err := archive.Extract(ctx, archivePath, stageDir, "Extracting update", task); err != nil {
		return st, err
	}
	binName := BinaryName(m.kind(), m.goos)
	newBin, err := findBinary(stageDir, binName)
	if err != nil {
		return st, err
	}

	task.Stage("Installing update")
	if err := swapBinary(exe, newBin); err != nil {
		return st, fmt.Errorf("replace %s: %w", filepath.Base(exe), err)
	}
	m.clearCache()
	return st, nil
}

func (m *Manager) downloadDir() string {
	dir := filepath.Join(m.Paths.Cache, "downloads")
	_ = os.MkdirAll(dir, 0o700)
	return dir
}

// AssetName is the release asset for a build kind and platform, matching
// scripts/release.sh: anvil-<version>-<kind>-<os>-<arch>.<ext>.
func AssetName(kind, goos, goarch, version string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("anvil-%s-%s-%s-%s%s", version, kind, goos, goarch, ext)
}

// BinaryName is the executable inside the asset archive.
func BinaryName(kind, goos string) string {
	name := "anvil"
	if kind == KindServer {
		name = "anvil-server"
	}
	if goos == "windows" {
		name += ".exe"
	}
	return name
}
