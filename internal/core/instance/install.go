package instance

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/loopthread/anvil/internal/core/download"
	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/java"
	"github.com/loopthread/anvil/internal/core/progress"
)

func InstallServer(ctx context.Context, loader LoaderKind, serverDir, mcVersion, loaderVersion string, rt java.Runtime, task *progress.Task) error {
	switch loader {
	case LoaderVanilla:
		return installVanilla(ctx, serverDir, mcVersion, task)
	case LoaderFabric:
		if loaderVersion == "" {
			var err error
			if loaderVersion, err = LatestFabricLoader(mcVersion); err != nil {
				return err
			}
		}
		return installFabric(ctx, serverDir, mcVersion, loaderVersion, rt, task)
	case LoaderForge:
		if loaderVersion == "" {
			var err error
			if loaderVersion, err = latestForgeVersion(mcVersion); err != nil {
				return err
			}
		}
		return installForge(ctx, serverDir, mcVersion, loaderVersion, rt, task)
	default:
		return fmt.Errorf("unsupported loader %s", loader)
	}
}

func installVanilla(ctx context.Context, serverDir, mcVersion string, task *progress.Task) error {
	task.Stage("Resolving Minecraft " + mcVersion)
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
	req, err := httpx.NewRequest(ctx, "GET", versionURL, nil)
	if err != nil {
		return err
	}
	vresp, err := httpx.API.Do(req)
	if err != nil {
		return err
	}
	defer vresp.Body.Close()
	if vresp.StatusCode != http.StatusOK {
		return fmt.Errorf("minecraft version metadata status %d", vresp.StatusCode)
	}
	var vjson struct {
		Downloads struct {
			Server struct {
				URL  string `json:"url"`
				SHA1 string `json:"sha1"`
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
	task.Stage("Downloading server jar")
	return download.ToFileVerified(ctx, nil, vjson.Downloads.Server.URL, dest, nil, task, "sha1", vjson.Downloads.Server.SHA1)
}

func installFabric(ctx context.Context, serverDir, mcVersion, loaderVersion string, rt java.Runtime, task *progress.Task) error {
	// latest installer version
	instVer, err := latestFabricInstaller()
	if err != nil {
		return err
	}
	installerURL := fmt.Sprintf("https://maven.fabricmc.net/net/fabricmc/fabric-installer/%s/fabric-installer-%s.jar", instVer, instVer)
	installerPath := filepath.Join(serverDir, "fabric-installer.jar")
	task.Stage("Downloading Fabric installer")
	if err := download.ToFile(ctx, nil, installerURL, installerPath, nil, task); err != nil {
		return err
	}
	// run installer
	task.Stage("Running Fabric installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "server", "-mcversion", mcVersion, "-loader", loaderVersion, "-downloadMinecraft")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("fabric installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
	os.Remove(installerPath)
	return nil
}

func installForge(ctx context.Context, serverDir, mcVersion, forgeVersion string, rt java.Runtime, task *progress.Task) error {
	installerURL := fmt.Sprintf("https://maven.minecraftforge.net/net/minecraftforge/forge/%s-%s/forge-%s-%s-installer.jar", mcVersion, forgeVersion, mcVersion, forgeVersion)
	installerPath := filepath.Join(serverDir, "forge-installer.jar")
	task.Stage("Downloading Forge installer")
	if err := download.ToFile(ctx, nil, installerURL, installerPath, nil, task); err != nil {
		return err
	}
	task.Stage("Running Forge installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("forge installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
	os.Remove(installerPath)
	return nil
}

// tailText keeps the end of a long command output, which is where installer
// errors usually are, so error messages stay readable.
func tailText(s string, max int) string {
	s = strings.TrimRight(s, "\n")
	if len(s) <= max {
		return s
	}
	return "…" + s[len(s)-max:]
}

func LatestFabricLoader(mcVersion string) (string, error) {
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := fetchJSON("https://meta.fabricmc.net/v2/versions/loader/"+mcVersion, &loaders); err != nil {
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
	var installers []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := fetchJSON("https://meta.fabricmc.net/v2/versions/installer", &installers); err != nil {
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
	var promo struct {
		Promos map[string]string `json:"promos"`
	}
	if err := fetchJSON("https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json", &promo); err != nil {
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

// fetchJSON GETs url and decodes its JSON body. It is used by the small
// metadata lookups that have no caller context.
func fetchJSON(url string, out any) error {
	req, err := httpx.NewRequest(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("request %s: status %d", url, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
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
	doc := PropertiesDoc{LineEnding: "\n"}
	if data, err := os.ReadFile(path); err == nil {
		doc = ParseProperties(data)
	}
	doc.Merge(ManagedServerProperties(in))
	if err := writeFileAtomic(path, doc.Bytes(), 0o644); err != nil {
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
modpack_id = %q
modpack_name = %q
modpack_version = %q
modpack_version_name = %q
`, in.ID, in.Name, in.MCVersion, in.Loader, in.LoaderVersion, in.Port, in.ModpackID, in.ModpackName, in.ModpackVersion, in.ModpackVersionName)
	return fsutil.WriteFileAtomic(path, []byte(content), 0o644)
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
