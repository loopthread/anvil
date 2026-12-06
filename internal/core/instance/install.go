package instance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/java"
)

func installServer(ctx context.Context, loader LoaderKind, serverDir, mcVersion, loaderVersion string, rt java.Runtime, ev *events.Bus) error {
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
	// version manifest
	resp, err := http.Get("https://launchermeta.mojang.com/mc/game/version_manifest_v2.json")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var manifest struct {
		Versions []struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		} `json:"versions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return err
	}
	var versionURL string
	for _, v := range manifest.Versions {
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
	javaBin := javaBinaryPath(rt)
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
	javaBin := javaBinaryPath(rt)
	cmd := exec.Command(javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("forge installer failed: %w\n%s", err, string(out))
	}
	os.Remove(installerPath)
	return nil
}

func latestFabricLoader(mcVersion string) (string, error) {
	resp, err := http.Get("https://meta.fabricmc.net/v2/versions/loader/" + mcVersion)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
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

func javaBinaryPath(rt java.Runtime) string {
	name := "java"
	if os.PathSeparator == '\\' {
		name = "java.exe"
	}
	return filepath.Join(rt.Path, "bin", name)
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

func writeServerProperties(serverDir string, in Instance) error {
	content := fmt.Sprintf(`server-port=%d
rcon.port=%d
rcon.password=%s
enable-rcon=true
motd=%s
`, in.Port, in.RCONPort, in.RCONPassword, in.Name)
	if err := os.WriteFile(filepath.Join(serverDir, "server.properties"), []byte(content), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(serverDir, "eula.txt"), []byte("eula=true\n"), 0o644)
}

func writeInstanceToml(path string, in Instance) error {
	// use simple TOML via pelletier? We'll write manually minimal.
	content := fmt.Sprintf(`id = "%s"
name = "%s"
mc_version = "%s"
loader = "%s"
loader_version = "%s"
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

func randomString(n int) string {
	// simple
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = letters[time.Now().UnixNano()%int64(len(letters))]
		time.Sleep(time.Nanosecond)
	}
	return string(b)
}

func itoa(n int) string {
	return fmt.Sprintf("%d", n)
}

func split(s, sep string) []string {
	return strings.Split(s, sep)
}

func stringsTrimSpace(s string) string { return strings.TrimSpace(s) }

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	return n
}
