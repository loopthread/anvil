package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/progress"
)

func TestAssetName(t *testing.T) {
	cases := []struct {
		channel, kind, goos, goarch, version, want string
	}{
		{ChannelStable, KindDesktop, "windows", "amd64", "0.2.0", "anvil-0.2.0-windows-amd64.exe"},
		{ChannelStable, KindDesktop, "darwin", "arm64", "0.2.0", "anvil-0.2.0-macos-arm64.dmg"},
		{ChannelStable, KindDesktop, "linux", "amd64", "0.2.0", "anvil-0.2.0-linux-x86_64.tar.gz"},
		{ChannelStable, KindDesktop, "linux", "arm64", "0.2.0", "anvil-0.2.0-linux-arm64.tar.gz"},
		{ChannelStable, KindDesktop, "darwin", "amd64", "0.2.0", ""},
		{ChannelStable, KindDesktop, "windows", "arm64", "0.2.0", ""},
		{ChannelStable, KindDesktop, "linux", "386", "0.2.0", ""},
		{ChannelUnstable, KindDesktop, "linux", "amd64", "0.2.0-unstable.20261209.abc1234", "anvil-0.2.0-unstable.20261209.abc1234-desktop-linux-amd64.tar.gz"},
		{ChannelUnstable, KindDesktop, "windows", "arm64", "0.2.0-unstable.20261209.abc1234", "anvil-0.2.0-unstable.20261209.abc1234-desktop-windows-arm64.zip"},
		{ChannelStable, KindServer, "linux", "amd64", "0.2.0", "anvil-0.2.0-server-linux-amd64.tar.gz"},
		{ChannelStable, KindServer, "windows", "arm64", "0.2.0", "anvil-0.2.0-server-windows-arm64.zip"},
		{ChannelUnstable, KindServer, "darwin", "arm64", "0.2.0-unstable.20261209.abc1234", "anvil-0.2.0-unstable.20261209.abc1234-server-darwin-arm64.tar.gz"},
	}
	for _, c := range cases {
		if got := AssetName(c.channel, c.kind, c.goos, c.goarch, c.version); got != c.want {
			t.Errorf("AssetName(%q, %q, %q, %q, %q) = %q, want %q", c.channel, c.kind, c.goos, c.goarch, c.version, got, c.want)
		}
	}
	for _, c := range []struct {
		goarch, want string
	}{
		{"amd64", "anvil-0.2.0-linux-x86_64.AppImage"},
		{"arm64", "anvil-0.2.0-linux-arm64.AppImage"},
	} {
		if got := assetName(ChannelStable, KindDesktop, "linux", c.goarch, "0.2.0", true); got != c.want {
			t.Errorf("Linux desktop AppImage for %s = %q, want %q", c.goarch, got, c.want)
		}
	}
}

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.2.0", "0.1.0", 1},
		{"0.1.0", "0.2.0", -1},
		{"0.1.0", "0.1.0", 0},
		{"0.1.0", "0.1.0-dev", 1},
		{"0.1.0-dev", "0.1.0", -1},
		{"0.2.0-rc1", "0.2.0", -1},
		{"0.2.0-rc1", "0.2.0-rc2", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-beta", "1.0.0-beta.2", -1},
		{"1.0.0-beta.2", "1.0.0-beta.11", -1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"0.0.0-unstable.20261209.abc1234", "0.0.0-unstable.20261208.abc1234", 1},
		{"0.2.0+build5", "0.2.0", 0},
		{"v0.2.0", "0.2.0", 0},
	}
	for _, c := range cases {
		if got := compareSemver(c.a, c.b); got != c.want {
			t.Errorf("compareSemver(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestUpdateAvailable(t *testing.T) {
	if !updateAvailable(ChannelStable, "0.1.0", "", "0.2.0", "") {
		t.Error("stable: newer should be available")
	}
	if updateAvailable(ChannelStable, "0.2.0", "", "0.2.0", "") {
		t.Error("stable: equal should not be available")
	}
	if updateAvailable(ChannelStable, "0.2.0", "", "0.1.9", "") {
		t.Error("stable: older should not be available")
	}
	if updateAvailable(ChannelStable, "0.1.0", "", "", "") {
		t.Error("stable: empty latest should not be available")
	}
	// Unstable compares identity, not ordering.
	if !updateAvailable(ChannelUnstable, "0.0.0-unstable.20261208.aaa", "", "0.0.0-unstable.20261209.bbb", "") {
		t.Error("unstable: different version should be available")
	}
	if !updateAvailable(ChannelUnstable, "0.0.0-unstable.x", "aaa", "0.0.0-unstable.x", "bbb") {
		t.Error("unstable: different commit should be available")
	}
	if updateAvailable(ChannelUnstable, "0.0.0-unstable.x", "aaa", "0.0.0-unstable.x", "aaa") {
		t.Error("unstable: same version and commit should not be available")
	}
}

func TestReleaseVersion(t *testing.T) {
	cases := []struct {
		name string
		rel  ghRelease
		want string
	}{
		{"stable from tag", ghRelease{TagName: "v0.2.0", Name: "v0.2.0"}, "0.2.0"},
		{"unstable v-title", ghRelease{TagName: "unstable", Name: "v0.0.0-unstable.20261209.abc1234"}, "0.0.0-unstable.20261209.abc1234"},
		{"unstable bare version title", ghRelease{TagName: "unstable", Name: "0.0.0-unstable.20261209.abc1234"}, "0.0.0-unstable.20261209.abc1234"},
		{"unstable ignores notes body", ghRelease{TagName: "unstable", Name: "unstable", Body: "Version: 0.0.0-unstable.20261209.abc1234\n"}, "unstable"},
		{"unstable ignores legacy title", ghRelease{TagName: "unstable", Name: "Anvil unstable 0.0.0-unstable.20261209.abc1234"}, "unstable"},
		{"unstable falls back to tag", ghRelease{TagName: "unstable", Name: "unstable"}, "unstable"},
	}
	for _, c := range cases {
		channel := ChannelStable
		if c.rel.TagName == "unstable" {
			channel = ChannelUnstable
		}
		if got := releaseVersion(channel, c.rel); got != c.want {
			t.Errorf("%s: releaseVersion = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseSHA256SUMS(t *testing.T) {
	body := "abc123  anvil-0.2.0-server-linux-amd64.tar.gz\nDEF456  anvil-0.2.0-desktop-linux-amd64.tar.gz\n"
	if got := ParseSHA256SUMS(body, "anvil-0.2.0-server-linux-amd64.tar.gz"); got != "abc123" {
		t.Errorf("got %q, want abc123", got)
	}
	if got := ParseSHA256SUMS(body, "anvil-0.2.0-desktop-windows-amd64.zip"); got != "" {
		t.Errorf("missing asset: got %q, want empty", got)
	}
}

// fakeGitHub serves release JSON and asset downloads for one release.
type fakeGitHub struct {
	srv             *httptest.Server
	assetName       string
	assetBody       []byte
	digest          string // set to use GitHub's per-asset digest instead of SHA256SUMS
	manifestVersion string // serve manifest.json when set
	manifestSHA     string // defaults to sha256(assetBody)
	manifestBody    []byte
	hits            atomic.Int32
	unstable        bool
	found           bool
}

func newFakeGitHub(t *testing.T, f *fakeGitHub) *fakeGitHub {
	t.Helper()
	f.found = true
	mux := http.NewServeMux()
	release := func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		var rel ghRelease
		if f.unstable {
			rel = ghRelease{
				TagName: "unstable", Name: "v0.0.0-unstable.20261209.abc1234",
				Body:    "Built from main at abc1234abc1234abc1234abc1234abc1234abcd.\n\nVersion: 0.0.0-unstable.20261209.abc1234\nCommit: abc1234abc1234abc1234abc1234abc1234abcd\n",
				HTMLURL: "https://example.invalid/unstable", Prerelease: true,
				TargetCommitish: "abc1234abc1234abc1234abc1234abc1234abcd",
			}
		} else {
			rel = ghRelease{
				TagName: "v0.2.0", Name: "Anvil 0.2.0",
				HTMLURL: "https://example.invalid/v0.2.0",
			}
		}
		rel.Assets = append(rel.Assets, ghAsset{
			Name:               f.assetName,
			BrowserDownloadURL: f.srv.URL + "/download/" + f.assetName,
			Digest:             f.digest,
		})
		if f.digest == "" {
			sum := sha256.Sum256(f.assetBody)
			rel.Assets = append(rel.Assets, ghAsset{
				Name:               "SHA256SUMS.txt",
				BrowserDownloadURL: f.srv.URL + "/download/SHA256SUMS.txt",
			})
			_ = sum
		}
		if f.manifestVersion != "" {
			sha := f.manifestSHA
			if sha == "" {
				sum := sha256.Sum256(f.assetBody)
				sha = hex.EncodeToString(sum[:])
			}
			f.manifestBody, _ = json.Marshal(ghManifest{
				SchemaVersion: 1,
				App:           "anvil",
				Version:       f.manifestVersion,
				Channel:       "stable",
				Tag:           rel.TagName,
				Commit:        "abc1234abc1234abc1234abc1234abc1234abcd",
				Assets: []ghManifestAsset{{
					Name:   f.assetName,
					SHA256: sha,
					Size:   int64(len(f.assetBody)),
				}},
			})
			rel.Assets = append(rel.Assets, ghAsset{
				Name:               ManifestAssetName,
				BrowserDownloadURL: f.srv.URL + "/download/" + ManifestAssetName,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rel)
	}
	if f.unstable {
		// The stable endpoint must not be used for the unstable channel.
		mux.HandleFunc("/repos/loopthread/anvil/releases/latest", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		})
	} else {
		mux.HandleFunc("/repos/loopthread/anvil/releases/latest", release)
	}
	mux.HandleFunc("/repos/loopthread/anvil/releases/tags/unstable", release)
	mux.HandleFunc("/download/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/download/")
		if name == ManifestAssetName {
			_, _ = w.Write(f.manifestBody)
			return
		}
		if name == "SHA256SUMS.txt" {
			sum := sha256.Sum256(f.assetBody)
			fmt.Fprintf(w, "%s  %s\n", hex.EncodeToString(sum[:]), f.assetName)
			return
		}
		_, _ = w.Write(f.assetBody)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func testManager(t *testing.T, version, commit, exe string) *Manager {
	t.Helper()
	paths := config.Paths{Cache: t.TempDir()}
	m := NewManager(paths, progress.NewManager(events.New()), version, commit)
	m.Kind = KindDesktop // pin it: the build-tag default flips under -tags server
	m.dockerProbe = func() bool { return false }
	m.packagedProbe = func(string) string { return "" }
	m.appImageProbe = func(string) bool { return false }
	if exe != "" {
		m.exeFn = func() (string, error) { return exe, nil }
	}
	return m
}

func makeArchive(t *testing.T, goos, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if goos == "windows" {
		zw := zip.NewWriter(&buf)
		w, err := zw.Create(binName)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: binName, Mode: 0o755, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCheckStable(t *testing.T) {
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0")
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: makeArchive(t, "linux", BinaryName(KindDesktop, "linux"), []byte("new-binary"))})
	m := testManager(t, "0.1.0", "", filepath.Join(t.TempDir(), "anvil"))
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL

	st, err := m.Check(context.Background(), ChannelStable, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.LatestVersion != "0.2.0" {
		t.Errorf("Available=%v Latest=%q, want true/0.2.0", st.Available, st.LatestVersion)
	}
	sum := sha256.Sum256(f.assetBody)
	if st.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("SHA256 = %q, want from SHA256SUMS.txt", st.SHA256)
	}
	if !st.SelfInstall {
		t.Errorf("SelfInstall = false (%s %s)", st.Method, st.Reason)
	}

	// Second check within the TTL comes from cache: no new API hit.
	st2, err := m.Check(context.Background(), ChannelStable, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st2.Available || f.hits.Load() != 1 {
		t.Errorf("cache: Available=%v hits=%d, want true/1", st2.Available, f.hits.Load())
	}
	// Forced check hits the API again.
	if _, err := m.Check(context.Background(), ChannelStable, true); err != nil {
		t.Fatal(err)
	}
	if f.hits.Load() != 2 {
		t.Errorf("forced: hits=%d, want 2", f.hits.Load())
	}
}

func TestCheckUnstable(t *testing.T) {
	asset := AssetName(ChannelUnstable, KindServer, runtime.GOOS, runtime.GOARCH, "0.0.0-unstable.20261209.abc1234")
	f := newFakeGitHub(t, &fakeGitHub{
		unstable: true, assetName: asset,
		assetBody: makeArchive(t, runtime.GOOS, BinaryName(KindServer, runtime.GOOS), []byte("x")),
	})
	m := testManager(t, "0.0.0-unstable.20261208.zzz9999", "", filepath.Join(t.TempDir(), "anvil-server"))
	m.Kind = KindServer
	m.apiBase = f.srv.URL

	st, err := m.Check(context.Background(), ChannelUnstable, false)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available {
		t.Error("unstable: newer build should be available")
	}
	if st.LatestVersion != "0.0.0-unstable.20261209.abc1234" {
		t.Errorf("LatestVersion = %q", st.LatestVersion)
	}
	if st.LatestCommit == "" {
		t.Error("LatestCommit should come from target_commitish")
	}
}

func TestCheckPrefersManifest(t *testing.T) {
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.3.0")
	body := makeArchive(t, "linux", BinaryName(KindDesktop, "linux"), []byte("new-binary"))
	manifestSHA := strings.Repeat("a", 64)
	f := newFakeGitHub(t, &fakeGitHub{
		assetName:       asset,
		assetBody:       body,
		manifestVersion: "0.3.0",
		manifestSHA:     manifestSHA,
	})
	m := testManager(t, "0.1.0", "", filepath.Join(t.TempDir(), "anvil"))
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL

	st, err := m.Check(context.Background(), ChannelStable, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.LatestVersion != "0.3.0" {
		t.Errorf("LatestVersion = %q, want manifest version 0.3.0", st.LatestVersion)
	}
	if st.SHA256 != manifestSHA {
		t.Errorf("SHA256 = %q, want manifest checksum %q", st.SHA256, manifestSHA)
	}
}

func TestCheckNoUnstableRelease(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	m := testManager(t, "0.1.0", "", filepath.Join(t.TempDir(), "anvil"))
	m.apiBase = srv.URL
	if _, err := m.Check(context.Background(), ChannelUnstable, false); !errors.Is(err, ErrNoRelease) {
		t.Errorf("err = %v, want ErrNoRelease", err)
	}
}

func TestApplySelfInstall(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("self-replace tested on unix; windows path is compile-checked")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "anvil")
	if err := os.WriteFile(exe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	newBin := []byte("new-binary-content")
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0")
	body := makeArchive(t, "linux", BinaryName(KindDesktop, "linux"), newBin)
	sum := sha256.Sum256(body)
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: body, digest: "sha256:" + hex.EncodeToString(sum[:])})

	m := testManager(t, "0.1.0", "", exe)
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL

	st, err := m.Apply(context.Background(), ChannelStable)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available {
		t.Fatal("update should be available")
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(newBin) {
		t.Errorf("binary after apply = %q, want %q", got, newBin)
	}
	if info, err := os.Stat(exe); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("replaced binary not executable: %v", err)
	}
}

func TestApplyRefusesPackaged(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "anvil")
	if err := os.WriteFile(exe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0")
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: makeArchive(t, "linux", BinaryName(KindDesktop, "linux"), []byte("new"))})

	m := testManager(t, "0.1.0", "", exe)
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL
	m.packagedProbe = func(string) string { return "an OS package (.deb/.rpm)" }

	st, err := m.Apply(context.Background(), ChannelStable)
	if !errors.Is(err, ErrNotSelfInstall) {
		t.Fatalf("err = %v, want ErrNotSelfInstall (status %+v)", err, st)
	}
	if st.SelfInstall || st.Method != "package" || st.LatestURL == "" {
		t.Errorf("status = %+v", st)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "old-binary" {
		t.Errorf("packaged binary was touched: %q", got)
	}
}

func TestCheckStableDesktopPackagedTargets(t *testing.T) {
	cases := []struct {
		goos, goarch, asset, reasonPart string
	}{
		{"windows", "amd64", "anvil-0.2.0-windows-amd64.exe", "Windows installer"},
		{"darwin", "arm64", "anvil-0.2.0-macos-arm64.dmg", "macOS disk image"},
	}
	for _, c := range cases {
		t.Run(c.goos, func(t *testing.T) {
			f := newFakeGitHub(t, &fakeGitHub{assetName: c.asset, assetBody: []byte("installer-bytes")})
			exe := filepath.Join(t.TempDir(), "anvil")
			if err := os.WriteFile(exe, []byte("old-binary"), 0o755); err != nil {
				t.Fatal(err)
			}
			m := testManager(t, "0.1.0", "", exe)
			m.goos, m.goarch = c.goos, c.goarch
			m.apiBase = f.srv.URL
			st, err := m.Check(context.Background(), ChannelStable, false)
			if err != nil {
				t.Fatal(err)
			}
			if st.AssetName != c.asset {
				t.Errorf("AssetName = %q, want %q", st.AssetName, c.asset)
			}
			if st.SelfInstall || st.Method != "package" || !strings.Contains(st.Reason, c.reasonPart) {
				t.Errorf("status = %+v, want packaged reason containing %q", st, c.reasonPart)
			}
			// A cached snapshot must not turn the packaged asset back into a self-install.
			st2, err := m.Check(context.Background(), ChannelStable, false)
			if err != nil {
				t.Fatal(err)
			}
			if st2.SelfInstall {
				t.Errorf("cached status lost packaged install method: %+v", st2)
			}
			if _, err := m.Apply(context.Background(), ChannelStable); !errors.Is(err, ErrNotSelfInstall) {
				t.Fatalf("Apply err = %v, want ErrNotSelfInstall", err)
			}
			got, _ := os.ReadFile(exe)
			if string(got) != "old-binary" {
				t.Errorf("packaged binary was touched: %q", got)
			}
		})
	}
}

func TestCheckStableLinuxAppImage(t *testing.T) {
	asset := assetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0", true)
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: []byte("appimage-bytes")})
	m := testManager(t, "0.1.0", "", filepath.Join(t.TempDir(), "anvil"))
	m.goos, m.goarch = "linux", "amd64"
	m.appImageProbe = func(string) bool { return true }
	m.apiBase = f.srv.URL

	st, err := m.Check(context.Background(), ChannelStable, false)
	if err != nil {
		t.Fatal(err)
	}
	if st.AssetName != "anvil-0.2.0-linux-x86_64.AppImage" {
		t.Errorf("AssetName = %q", st.AssetName)
	}
	if st.SelfInstall || st.Method != "package" || !strings.Contains(st.Reason, "AppImage") {
		t.Errorf("status = %+v, want packaged AppImage", st)
	}
}

func TestCheckStableDesktopRequiresContractAsset(t *testing.T) {
	// The old raw archive naming must not satisfy a stable desktop check.
	f := newFakeGitHub(t, &fakeGitHub{assetName: "anvil-0.2.0-desktop-linux-amd64.tar.gz", assetBody: []byte("old")})
	m := testManager(t, "0.1.0", "", filepath.Join(t.TempDir(), "anvil"))
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL
	if _, err := m.Check(context.Background(), ChannelStable, false); err == nil || !strings.Contains(err.Error(), "has no asset anvil-0.2.0-linux-x86_64.tar.gz") {
		t.Fatalf("err = %v, want missing contract asset error", err)
	}
}

func TestCheckIgnoresStaleCacheAssetName(t *testing.T) {
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0")
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: []byte("x")})
	exe := filepath.Join(t.TempDir(), "anvil")
	m := testManager(t, "0.1.0", "", exe)
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL
	// Seed a valid-looking cache entry from the old desktop archive layout.
	m.saveCache(cacheEntry{
		CheckedAt:     time.Now().UTC(),
		Channel:       ChannelStable,
		LatestVersion: "0.2.0",
		AssetName:     "anvil-0.2.0-desktop-linux-amd64.tar.gz",
	})
	st, err := m.Check(context.Background(), ChannelStable, false)
	if err != nil {
		t.Fatal(err)
	}
	if f.hits.Load() != 1 {
		t.Errorf("stale cache was reused (hits=%d)", f.hits.Load())
	}
	if st.AssetName != asset {
		t.Errorf("AssetName = %q, want %q", st.AssetName, asset)
	}
}

func TestDefaultAppImageProbe(t *testing.T) {
	t.Setenv("APPIMAGE", "")
	t.Setenv("APPDIR", "")
	if defaultAppImageProbe("/opt/anvil/anvil") {
		t.Error("normal binary path reported as AppImage")
	}
	if !defaultAppImageProbe("/tmp/.mount_anvilabc/usr/bin/anvil") {
		t.Error("AppImage mount path not detected")
	}
	t.Setenv("APPIMAGE", "/home/user/Anvil.AppImage")
	t.Setenv("APPDIR", "/tmp/appimage_extracted_anvil")
	if defaultAppImageProbe("/opt/anvil/anvil") {
		t.Error("inherited APPIMAGE environment outside APPDIR should not count as an AppImage")
	}
	if !defaultAppImageProbe("/tmp/appimage_extracted_anvil/usr/bin/anvil") {
		t.Error("APPIMAGE/APPDIR environment not detected")
	}
}

func TestApplyChecksumMismatch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows swap path is compile-checked only")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "anvil")
	if err := os.WriteFile(exe, []byte("old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	asset := AssetName(ChannelStable, KindDesktop, "linux", "amd64", "0.2.0")
	body := makeArchive(t, "linux", BinaryName(KindDesktop, "linux"), []byte("new-binary"))
	bad := sha256.Sum256([]byte("something else"))
	f := newFakeGitHub(t, &fakeGitHub{assetName: asset, assetBody: body, digest: "sha256:" + hex.EncodeToString(bad[:])})

	m := testManager(t, "0.1.0", "", exe)
	m.goos, m.goarch = "linux", "amd64"
	m.apiBase = f.srv.URL

	if _, err := m.Apply(context.Background(), ChannelStable); err == nil {
		t.Fatal("checksum mismatch should fail")
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "old-binary" {
		t.Errorf("binary replaced despite checksum mismatch: %q", got)
	}
}
