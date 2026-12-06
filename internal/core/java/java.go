package java

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/safepath"
)

// Runtime represents an installed Java runtime.
type Runtime struct {
	ID      string
	Vendor  string
	Version string
	Major   int
	Arch    string
	Path    string
}

// Manager downloads and manages Temurin runtimes.
type Manager struct {
	Paths  config.Paths
	Events *events.Bus
}

func NewManager(paths config.Paths, ev *events.Bus) *Manager {
	return &Manager{Paths: paths, Events: ev}
}

// BinaryPath returns the java executable inside a runtime.
func BinaryPath(rt Runtime) string {
	name := "java"
	if runtime.GOOS == "windows" {
		name = "java.exe"
	}
	return filepath.Join(rt.Path, "bin", name)
}

func (m *Manager) JavaBinary(rt Runtime) string { return BinaryPath(rt) }

// Ensure makes sure a Temurin runtime of the given major version is installed,
// downloading it if necessary. Returns the runtime.
func (m *Manager) Ensure(ctx context.Context, major int) (Runtime, error) {
	rts, _ := m.List()
	for _, r := range rts {
		if r.Major == major && r.Vendor == "temurin" {
			if _, err := os.Stat(BinaryPath(r)); err == nil {
				return r, nil
			}
		}
	}
	return m.download(ctx, major)
}

// Remove deletes an installed runtime by ID.
func (m *Manager) Remove(id string) error {
	rts, err := m.List()
	if err != nil {
		return err
	}
	for _, r := range rts {
		if r.ID == id {
			return os.RemoveAll(filepath.Join(m.Paths.Java, "temurin", r.ID))
		}
	}
	return fmt.Errorf("runtime %s not found", id)
}

func (m *Manager) List() ([]Runtime, error) {
	// Runtimes are discovered from disk + DB; for M1 we scan the java dir.
	var out []Runtime
	root := filepath.Join(m.Paths.Java, "temurin")
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		// find bin/java
		bin := "java"
		if runtime.GOOS == "windows" {
			bin = "java.exe"
		}
		if _, err := os.Stat(filepath.Join(dir, "bin", bin)); err != nil {
			// maybe nested
			nested, _ := findJavaRoot(dir)
			if nested == "" {
				continue
			}
			dir = nested
		}
		// parse major from dir name prefix (temurin-<major>-...)
		major := 0
		parts := strings.Split(e.Name(), "-")
		if len(parts) >= 2 {
			fmt.Sscanf(parts[1], "%d", &major)
		}
		out = append(out, Runtime{
			ID:      e.Name(),
			Vendor:  "temurin",
			Version: e.Name(),
			Major:   major,
			Arch:    runtime.GOARCH,
			Path:    dir,
		})
	}
	return out, nil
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

// download fetches a Temurin JRE for the given major version.
func (m *Manager) download(ctx context.Context, major int) (Runtime, error) {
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

	url := fmt.Sprintf("https://api.adoptium.net/v3/assets/feature_releases/%d/ga?architecture=%s&image_type=jre&os=%s&page=0&page_size=1&sort_method=DEFAULT&sort_order=DESC&vendor=adoptium", major, arch, osName)
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Runtime{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return Runtime{}, fmt.Errorf("adoptium api status %d", resp.StatusCode)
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
		return Runtime{}, err
	}
	if len(assets) == 0 || len(assets[0].Binaries) == 0 {
		return Runtime{}, fmt.Errorf("no temurin asset for java %d", major)
	}
	a := assets[0]
	pkg := a.Binaries[0].Package

	// Download binary.
	cacheDir := filepath.Join(m.Paths.Cache, "downloads")
	os.MkdirAll(cacheDir, 0o755)
	cacheFile := filepath.Join(cacheDir, pkg.Name)
	if _, err := os.Stat(cacheFile); err != nil {
		if err := downloadFile(ctx, pkg.Link, cacheFile, m.Events, "java.download"); err != nil {
			return Runtime{}, err
		}
	}
	// Verify checksum.
	if pkg.Checksum != "" {
		f, err := os.Open(cacheFile)
		if err != nil {
			return Runtime{}, err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return Runtime{}, err
		}
		if hex.EncodeToString(h.Sum(nil)) != pkg.Checksum {
			os.Remove(cacheFile)
			return Runtime{}, fmt.Errorf("checksum mismatch for java download")
		}
	}

	id := fmt.Sprintf("temurin-%d-%s", major, a.ReleaseName)
	target := filepath.Join(m.Paths.Java, "temurin", id)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return Runtime{}, err
	}
	if err := extractArchive(cacheFile, target); err != nil {
		_ = os.RemoveAll(target)
		return Runtime{}, err
	}
	root, _ := findJavaRoot(target)
	if root == "" {
		_ = os.RemoveAll(target)
		return Runtime{}, fmt.Errorf("downloaded java archive has no java binary")
	}
	rt := Runtime{
		ID:      id,
		Vendor:  "temurin",
		Version: a.ReleaseName,
		Major:   major,
		Arch:    runtime.GOARCH,
		Path:    root,
	}
	return rt, nil
}

func downloadFile(ctx context.Context, url, dest string, ev *events.Bus, topic string) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download status %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			downloaded += int64(n)
			if ev != nil && total > 0 {
				ev.Publish(topic, map[string]any{"downloaded": downloaded, "total": total})
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}

func extractArchive(src, dest string) error {
	if strings.HasSuffix(src, ".zip") {
		return extractZip(src, dest)
	}
	return extractTarGz(src, dest)
}

func extractZip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		target, err := safepath.Join(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func extractTarGz(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := safepath.Join(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.Create(target)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			out.Close()
			if err != nil {
				return err
			}
		}
	}
	return nil
}
