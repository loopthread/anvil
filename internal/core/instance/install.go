package instance

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/java"
)

func InstallServer(ctx context.Context, loader LoaderKind, serverDir, mcVersion, loaderVersion string, rt java.Runtime, ev *events.Bus) error {
	switch loader {
	case LoaderVanilla:
		return installVanilla(ctx, serverDir, mcVersion, ev)
	case LoaderFabric:
		return installFabric(ctx, serverDir, mcVersion, loaderVersion, rt, ev)
	case LoaderForge:
		return installForge(ctx, serverDir, mcVersion, loaderVersion, rt, ev)
	default:
		return fmt.Errorf("unsupported loader %s", loader)
	}
}

func installVanilla(ctx context.Context, serverDir, mcVersion string, ev *events.Bus) error {
	versions, err := fetchVersionManifest(ctx)
	if err != nil {
		return err
	}
	var versionURL string
	for _, v := range versions {
		if v.ID == mcVersion {
			versionURL = v.URL
			break
		}
	}
	if versionURL == "" {
		return fmt.Errorf("mc version %s not found", mcVersion)
	}
	vresp, err := http.Get(versionURL)
	if err != nil {
		return err
	}
	defer vresp.Body.Close()
	var vjson struct {
		Downloads struct {
			Server struct {
				URL string `json:"url"`
			} `json:"server"`
		} `json:"downloads"`
	}
	if err := json.NewDecoder(vresp.Body).Decode(&vjson); err != nil {
		return err
	}
	if vjson.Downloads.Server.URL == "" {
		return fmt.Errorf("no server download for %s", mcVersion)
	}
	dest := filepath.Join(serverDir, "server.jar")
	return downloadToFile(ctx, vjson.Downloads.Server.URL, dest, ev, "server.download")
}

func installFabric(ctx context.Context, serverDir, mcVersion, loaderVersion string, rt java.Runtime, ev *events.Bus) error {
	// latest installer version
	instVer, err := latestFabricInstaller()
	if err != nil {
		return err
	}
	installerURL := fmt.Sprintf("https://maven.fabricmc.net/net/fabricmc/fabric-installer/%s/fabric-installer-%s.jar", instVer, instVer)
	installerPath := filepath.Join(serverDir, "fabric-installer.jar")
	if err := downloadToFile(ctx, installerURL, installerPath, ev, "server.download"); err != nil {
		return err
	}
	// run installer
	javaBin := java.BinaryPath(rt)
	cmd := exec.Command(javaBin, "-jar", installerPath, "server", "-mcversion", mcVersion, "-loader", loaderVersion, "-downloadMinecraft")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("fabric installer failed: %w\n%s", err, string(out))
	}
	os.Remove(installerPath)
	return nil
}

func installForge(ctx context.Context, serverDir, mcVersion, forgeVersion string, rt java.Runtime, ev *events.Bus) error {
	installerURL := fmt.Sprintf("https://maven.minecraftforge.net/net/minecraftforge/forge/%s-%s/forge-%s-%s-installer.jar", mcVersion, forgeVersion, mcVersion, forgeVersion)
	installerPath := filepath.Join(serverDir, "forge-installer.jar")
	if err := downloadToFile(ctx, installerURL, installerPath, ev, "server.download"); err != nil {
		return err
	}
	javaBin := java.BinaryPath(rt)
	cmd := exec.Command(javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("forge installer failed: %w\n%s", err, string(out))
	}
	os.Remove(installerPath)
	return nil
}

func LatestFabricLoader(mcVersion string) (string, error) {
	resp, err := http.Get("https://meta.fabricmc.net/v2/versions/loader/" + mcVersion)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fabric meta status %d", resp.StatusCode)
	}
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&loaders); err != nil {
		return "", err
	}
	for _, l := range loaders {
		if l.Loader.Stable {
			return l.Loader.Version, nil
		}
	}
	if len(loaders) > 0 {
		return loaders[0].Loader.Version, nil
	}
	return "", fmt.Errorf("no fabric loader for %s", mcVersion)
}

func latestFabricInstaller() (string, error) {
	resp, err := http.Get("https://meta.fabricmc.net/v2/versions/installer")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fabric meta status %d", resp.StatusCode)
	}
	var installers []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&installers); err != nil {
		return "", err
	}
	for _, i := range installers {
		if i.Stable {
			return i.Version, nil
		}
	}
	if len(installers) > 0 {
		return installers[0].Version, nil
	}
	return "", fmt.Errorf("no fabric installer")
}

func latestForgeVersion(mcVersion string) (string, error) {
	resp, err := http.Get("https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("forge promotions status %d", resp.StatusCode)
	}
	var promo struct {
		Promos map[string]string `json:"promos"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&promo); err != nil {
		return "", err
	}
	if v, ok := promo.Promos[mcVersion+"-recommended"]; ok {
		return v, nil
	}
	if v, ok := promo.Promos[mcVersion+"-latest"]; ok {
		return v, nil
	}
	return "", fmt.Errorf("no forge version for %s", mcVersion)
}

func downloadToFile(ctx context.Context, url, dest string, ev *events.Bus, topic string) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download status %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 32*1024)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				os.Remove(dest)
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
			f.Close()
			os.Remove(dest)
			return rerr
		}
	}
	if err := f.Close(); err != nil {
		os.Remove(dest)
		return err
	}
	return nil
}

func runtimeScript(serverDir string) string {
	if os.PathSeparator == '\\' {
		if _, err := os.Stat(filepath.Join(serverDir, "run.bat")); err == nil {
			return filepath.Join(serverDir, "run.bat")
		}
	}
	if _, err := os.Stat(filepath.Join(serverDir, "run.sh")); err == nil {
		return filepath.Join(serverDir, "run.sh")
	}
	if _, err := os.Stat(filepath.Join(serverDir, "run.bat")); err == nil {
		return filepath.Join(serverDir, "run.bat")
	}
	return ""
}
func WriteServerProperties(serverDir string, in Instance) error {
	path := filepath.Join(serverDir, "server.properties")
	// Preserve settings written by the server or a modpack; only manage the
	// keys Anvil needs.
	managed := [][2]string{
		{"server-port", strconv.Itoa(in.Port)},
		{"rcon.port", strconv.Itoa(in.RCONPort)},
		{"rcon.password", in.RCONPassword},
		{"enable-rcon", "true"},
		{"motd", strings.ReplaceAll(in.Name, "\n", " ")},
	}
	seen := map[string]bool{}
	var lines []string
	if data, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			key := strings.TrimSpace(strings.SplitN(line, "=", 2)[0])
			replaced := false
			for _, kv := range managed {
				if key == kv[0] {
					lines = append(lines, kv[0]+"="+kv[1])
					seen[kv[0]] = true
					replaced = true
					break
				}
			}
			if !replaced {
				lines = append(lines, line)
			}
		}
	}
	for _, kv := range managed {
		if !seen[kv[0]] {
			lines = append(lines, kv[0]+"="+kv[1])
		}
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(serverDir, "eula.txt"), []byte("eula=true\n"), 0o644)
}

func WriteInstanceToml(path string, in Instance) error {
	content := fmt.Sprintf(`id = %q
name = %q
mc_version = %q
loader = %q
loader_version = %q
port = %d
`, in.ID, in.Name, in.MCVersion, in.Loader, in.LoaderVersion, in.Port)
	return os.WriteFile(path, []byte(content), 0o644)
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else if r == ' ' || r == '-' || r == '_' {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	// collapse
	for strings.Contains(out, "--") {
		out = strings.ReplaceAll(out, "--", "-")
	}
	return out
}

func randomString(n int) (string, error) {
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b), nil
}
