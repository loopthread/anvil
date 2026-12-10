package java

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/loopthread/anvil/internal/core/archive"
	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/download"
	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/progress"
)

// Runtime represents an installed Java runtime. There is one runtime per Java
// major version, stored in a stable slot under <data>/java/runtimes/<ID>, so
// patch updates never invalidate instance references.
type Runtime struct {
	ID      string // stable slot id, e.g. "temurin-21"
	Vendor  string
	Version string // full release name, e.g. "21.0.13.1+2"
	Major   int
	Arch    string
	Path    string
}

// metadata is persisted as runtime.json inside each runtime slot.
type metadata struct {
	ID          string    `json:"id"`
	Vendor      string    `json:"vendor"`
	Major       int       `json:"major"`
	Version     string    `json:"version"`
	Arch        string    `json:"arch"`
	OS          string    `json:"os"`
	Source      string    `json:"source,omitempty"`
	SHA256      string    `json:"sha256,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
}

func (md metadata) runtime(dir string) Runtime {
	return Runtime{
		ID:      md.ID,
		Vendor:  md.Vendor,
		Version: md.Version,
		Major:   md.Major,
		Arch:    md.Arch,
		Path:    dir,
	}
}

// Manager downloads and manages Temurin JREs.
type Manager struct {
	Paths    config.Paths
	Progress *progress.Manager

	// apiBase overrides the Adoptium endpoint in tests.
	apiBase string

	mu    sync.Mutex
	locks map[int]chan struct{}

	releaseMu sync.Mutex
	releases  map[int]cachedRelease
}

// releaseTTL keeps periodic update checks from hitting Adoptium constantly.
const releaseTTL = 10 * time.Minute

// javaCacheTTL is how long a downloaded Temurin archive is kept in the cache.
// It is only reused when the same release is installed again, so an old one is
// reclaimed instead of accumulating forever.
const javaCacheTTL = 14 * 24 * time.Hour

type cachedRelease struct {
	rel release
	at  time.Time
}

func NewManager(paths config.Paths, prog *progress.Manager) *Manager {
	return &Manager{
		Paths:    paths,
		Progress: prog,
		locks:    map[int]chan struct{}{},
		releases: map[int]cachedRelease{},
	}
}

func (m *Manager) adoptiumBase() string {
	if m.apiBase != "" {
		return m.apiBase
	}
	return "https://api.adoptium.net"
}

// acquireLock takes exclusive access to a Java major version's runtime slot.
// It is context aware, so a cancelled operation stops waiting instead of
// blocking behind another install.
func (m *Manager) acquireLock(ctx context.Context, major int, task *progress.Task) (func(), error) {
	m.mu.Lock()
	l := m.locks[major]
	if l == nil {
		l = make(chan struct{}, 1)
		m.locks[major] = l
	}
	m.mu.Unlock()
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	default:
	}
	task.Stage(fmt.Sprintf("Waiting for another Java %d install", major))
	select {
	case l <- struct{}{}:
		return func() { <-l }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// SlotID is the stable runtime id for a Java major version.
func SlotID(major int) string { return fmt.Sprintf("temurin-%d", major) }

func (m *Manager) runtimesDir() string { return filepath.Join(m.Paths.Java, "runtimes") }

func binaryName() string {
	if runtime.GOOS == "windows" {
		return "java.exe"
	}
	return "java"
}

// BinaryPath returns the java executable inside a runtime.
func BinaryPath(rt Runtime) string { return filepath.Join(rt.Path, "bin", binaryName()) }

func (m *Manager) JavaBinary(rt Runtime) string { return BinaryPath(rt) }

// Ensure makes sure a Temurin runtime of the given major version is installed,
// downloading it if necessary. Returns the runtime.
func (m *Manager) Ensure(ctx context.Context, major int) (Runtime, error) {
	return m.EnsureWith(ctx, major, nil)
}

// EnsureWith is Ensure but reports into an existing task when one is given
// (for example while creating an instance). It creates its own task when task
// is nil.
func (m *Manager) EnsureWith(ctx context.Context, major int, task *progress.Task) (rt Runtime, err error) {
	if rt, ok := m.lookup(major); ok {
		return rt, nil
	}
	release, err := m.acquireLock(ctx, major, task)
	if err != nil {
		return Runtime{}, err
	}
	defer release()
	// Another install may have completed while waiting.
	if rt, ok := m.lookup(major); ok {
		return rt, nil
	}
	own := false
	if task == nil {
		task = m.Progress.Start(ctx, progress.KindJavaInstall, fmt.Sprintf("Installing Java %d", major), "")
		own = true
	}
	if own {
		defer func() { task.End(err) }()
	}
	ctx = task.Ctx(ctx)
	rel, err := m.latestRelease(ctx, major, task, false)
	if err != nil {
		return Runtime{}, err
	}
	return m.download(ctx, major, rel, task)
}

// UpdateInfo describes the update state of one installed runtime.
type UpdateInfo struct {
	RuntimeID string
	Major     int
	Current   string
	Latest    string
	Available bool
}

// CheckUpdates compares installed runtimes with the latest Temurin releases.
// Results are cached briefly, so it is cheap to call periodically. If some
// majors cannot be checked (for example offline) the others are still
// returned; an error is only reported when nothing could be checked.
func (m *Manager) CheckUpdates(ctx context.Context) ([]UpdateInfo, error) {
	rts, err := m.List()
	if err != nil {
		return nil, err
	}
	out := make([]UpdateInfo, 0, len(rts))
	var firstErr error
	for _, rt := range rts {
		rel, err := m.latestRelease(ctx, rt.Major, nil, false)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		out = append(out, UpdateInfo{
			RuntimeID: rt.ID,
			Major:     rt.Major,
			Current:   rt.Version,
			Latest:    rel.version,
			Available: rel.version != rt.Version,
		})
	}
	if firstErr != nil && len(out) == 0 {
		return nil, firstErr
	}
	return out, nil
}

// Update checks the latest Temurin release for major and reinstalls the runtime
// slot only when it differs. The boolean reports whether anything changed.
func (m *Manager) Update(ctx context.Context, major int) (rt Runtime, updated bool, err error) {
	task := m.Progress.Start(ctx, progress.KindJavaInstall, fmt.Sprintf("Checking Java %d updates", major), "")
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	release, err := m.acquireLock(ctx, major, task)
	if err != nil {
		return Runtime{}, false, err
	}
	defer release()
	rel, err := m.latestRelease(ctx, major, task, true)
	if err != nil {
		return Runtime{}, false, err
	}
	if current, ok := m.lookup(major); ok && current.Version == rel.version {
		return current, false, nil
	}
	task.Detail(fmt.Sprintf("Updating Java %d to %s", major, rel.version))
	rt, err = m.download(ctx, major, rel, task)
	if err != nil {
		return Runtime{}, false, err
	}
	return rt, true, nil
}

// Remove deletes an installed runtime by ID.
func (m *Manager) Remove(id string) (err error) {
	rts, err := m.List()
	if err != nil {
		return err
	}
	var target Runtime
	found := false
	for _, r := range rts {
		if r.ID == id {
			target, found = r, true
			break
		}
	}
	if !found {
		return fmt.Errorf("runtime %s not found", id)
	}
	title := fmt.Sprintf("Removing Java %d", target.Major)
	task := m.Progress.Start(context.Background(), progress.KindJavaRemove, title, "")
	task.Cancelable(false)
	defer func() { task.End(err) }()
	release, err := m.acquireLock(task.Ctx(context.Background()), target.Major, task)
	if err != nil {
		return err
	}
	defer release()
	return progress.RemoveAll(task.Ctx(context.Background()), target.Path, task)
}

func (m *Manager) lookup(major int) (Runtime, bool) {
	rts, _ := m.List()
	for _, r := range rts {
		if r.Major == major && r.Vendor == "temurin" {
			if _, err := os.Stat(BinaryPath(r)); err == nil {
				return r, true
			}
		}
	}
	return Runtime{}, false
}

// List discovers runtime slots on disk under <data>/java/runtimes.
func (m *Manager) List() ([]Runtime, error) {
	root := m.runtimesDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]Runtime, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		md, err := readMetadata(dir)
		if err != nil {
			continue
		}
		rt := md.runtime(dir)
		if _, err := os.Stat(BinaryPath(rt)); err != nil {
			continue
		}
		out = append(out, rt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Major < out[j].Major })
	return out, nil
}

func readMetadata(dir string) (metadata, error) {
	b, err := os.ReadFile(filepath.Join(dir, "runtime.json"))
	if err != nil {
		return metadata{}, err
	}
	var md metadata
	if err := json.Unmarshal(b, &md); err != nil {
		return metadata{}, err
	}
	if md.ID == "" || md.Major <= 0 {
		return metadata{}, fmt.Errorf("invalid runtime metadata in %s", dir)
	}
	return md, nil
}

func writeMetadata(dir string, md metadata) error {
	b, err := json.MarshalIndent(md, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".runtime.json.tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "runtime.json"))
}

func findJavaRoot(dir string) (string, error) {
	var found string
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info != nil && !info.IsDir() {
			base := filepath.Base(path)
			if base == "java" || base == "java.exe" {
				found = filepath.Dir(filepath.Dir(path))
				return io.EOF
			}
		}
		return nil
	})
	if err != nil && err != io.EOF {
		return "", err
	}
	return found, nil
}

// release describes one downloadable Temurin JRE release.
type release struct {
	version  string // normalised, e.g. "21.0.13.1+2"
	file     string // archive file name, used as the download cache key
	link     string
	checksum string
}

// cleanVersion strips Adoptium's "jdk" prefix: JRE releases are named
// "jdk-21.0.13.1+2" and Java 8 ones "jdk8u462-b08".
func cleanVersion(name string) string {
	name = strings.TrimPrefix(name, "jdk-")
	return strings.TrimPrefix(name, "jdk")
}

// latestRelease resolves the newest Temurin JRE for major from Adoptium.
// Results are cached for releaseTTL unless force is set.
func (m *Manager) latestRelease(ctx context.Context, major int, task *progress.Task, force bool) (release, error) {
	if !force {
		m.releaseMu.Lock()
		cached, ok := m.releases[major]
		m.releaseMu.Unlock()
		if ok && time.Since(cached.at) < releaseTTL {
			return cached.rel, nil
		}
	}
	osName := runtime.GOOS
	if osName == "darwin" {
		osName = "mac"
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	if arch == "arm64" {
		arch = "aarch64"
	}

	task.Stage(fmt.Sprintf("Resolving Temurin Java %d", major))
	url := fmt.Sprintf("%s/v3/assets/feature_releases/%d/ga?architecture=%s&image_type=jre&os=%s&page=0&page_size=1&sort_method=DEFAULT&sort_order=DESC&vendor=adoptium", m.adoptiumBase(), major, arch, osName)
	req, err := httpx.NewRequest(ctx, "GET", url, nil)
	if err != nil {
		return release{}, err
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return release{}, fmt.Errorf("adoptium api status %d", resp.StatusCode)
	}
	var assets []struct {
		ReleaseName string `json:"release_name"`
		Binaries    []struct {
			Package struct {
				Link     string `json:"link"`
				Checksum string `json:"checksum"`
				Name     string `json:"name"`
			} `json:"package"`
		} `json:"binaries"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&assets); err != nil {
		return release{}, err
	}
	if len(assets) == 0 || len(assets[0].Binaries) == 0 {
		return release{}, fmt.Errorf("no temurin asset for java %d", major)
	}
	a := assets[0]
	pkg := a.Binaries[0].Package
	rel := release{version: cleanVersion(a.ReleaseName), file: pkg.Name, link: pkg.Link, checksum: pkg.Checksum}
	m.releaseMu.Lock()
	m.releases[major] = cachedRelease{rel: rel, at: time.Now()}
	m.releaseMu.Unlock()
	return rel, nil
}

// download fetches rel and installs it into the runtime slot for major.
func (m *Manager) download(ctx context.Context, major int, rel release, task *progress.Task) (Runtime, error) {
	// Download the archive (cached across installs).
	cacheDir := filepath.Join(m.Paths.Cache, "downloads")
	// The cache is keyed by release file name, so an archive for a version
	// nobody is installing again is dead weight. Reclaim the old ones.
	fsutil.Sweep(cacheDir, javaCacheTTL)
	cacheFile := filepath.Join(cacheDir, rel.file)
	if _, err := os.Stat(cacheFile); err != nil {
		task.Stage("Downloading " + rel.file)
		if err := download.ToFile(ctx, nil, rel.link, cacheFile, nil, task); err != nil {
			return Runtime{}, err
		}
	}
	if rel.checksum != "" {
		task.Stage("Verifying Java download")
		f, err := os.Open(cacheFile)
		if err != nil {
			return Runtime{}, err
		}
		h := sha256.New()
		_, err = io.Copy(h, task.Reader(f))
		f.Close()
		if err != nil {
			return Runtime{}, err
		}
		if hex.EncodeToString(h.Sum(nil)) != rel.checksum {
			os.Remove(cacheFile)
			return Runtime{}, fmt.Errorf("checksum mismatch for java download")
		}
	}
	return m.installArchive(ctx, cacheFile, major, rel.version, rel.checksum, rel.link, task)
}

// installArchive extracts a Temurin archive and swaps it into the runtime slot
// for major. The archive is normalised so the slot root is the Java home:
// <slot>/bin/java is always valid, whatever the archive's internal layout.
func (m *Manager) installArchive(ctx context.Context, archivePath string, major int, releaseName, checksum, source string, task *progress.Task) (Runtime, error) {
	runtimesDir := m.runtimesDir()
	if err := os.MkdirAll(runtimesDir, 0o755); err != nil {
		return Runtime{}, err
	}
	tmp, err := os.MkdirTemp(runtimesDir, fmt.Sprintf(".install-%d-", major))
	if err != nil {
		return Runtime{}, err
	}
	defer os.RemoveAll(tmp)

	task.Stage("Extracting Java runtime")
	if err := archive.Extract(ctx, archivePath, tmp, "Extracting Java runtime", task); err != nil {
		return Runtime{}, err
	}
	home, err := findJavaRoot(tmp)
	if err != nil {
		return Runtime{}, err
	}
	if home == "" {
		return Runtime{}, fmt.Errorf("downloaded java archive has no java binary")
	}

	md := metadata{
		ID:          SlotID(major),
		Vendor:      "temurin",
		Major:       major,
		Version:     releaseName,
		Arch:        runtime.GOARCH,
		OS:          runtime.GOOS,
		Source:      source,
		SHA256:      checksum,
		InstalledAt: time.Now().UTC(),
	}
	if err := writeMetadata(home, md); err != nil {
		return Runtime{}, err
	}

	// Swap the slot in place: move the old runtime aside, move the new one in,
	// then drop the old tree. On Windows the move fails cleanly if a running
	// server still has the old java executable open.
	slot := filepath.Join(runtimesDir, md.ID)
	old := filepath.Join(runtimesDir, "."+md.ID+".old")
	_ = os.RemoveAll(old)
	if _, err := os.Stat(slot); err == nil {
		if err := os.Rename(slot, old); err != nil {
			return Runtime{}, fmt.Errorf("replace runtime %s: %w", md.ID, err)
		}
	}
	if err := os.Rename(home, slot); err != nil {
		_ = os.Rename(old, slot) // put the previous runtime back
		return Runtime{}, err
	}
	_ = os.RemoveAll(old)
	return md.runtime(slot), nil
}
