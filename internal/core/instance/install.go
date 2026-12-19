package instance

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/download"
	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/jarcache"
	"github.com/loopthread/anvil/internal/core/java"
	"github.com/loopthread/anvil/internal/core/progress"
)

func InstallServer(ctx context.Context, cache *jarcache.Cache, loader LoaderKind, serverDir, mcVersion, loaderVersion string, rt java.Runtime, task *progress.Task) error {
	var err error
	if loaderVersion, err = ResolveLoaderVersion(ctx, loader, mcVersion, loaderVersion); err != nil {
		return err
	}
	switch loader {
	case LoaderVanilla:
		return installVanilla(ctx, cache, serverDir, mcVersion, task)
	case LoaderFabric:
		return installFabric(ctx, cache, serverDir, mcVersion, loaderVersion, rt, task)
	case LoaderQuilt:
		return installQuilt(ctx, cache, serverDir, mcVersion, loaderVersion, rt, task)
	case LoaderForge:
		return installForge(ctx, cache, serverDir, mcVersion, loaderVersion, rt, task)
	case LoaderNeoForge:
		return installNeoForge(ctx, cache, serverDir, mcVersion, loaderVersion, rt, task)
	default:
		return fmt.Errorf("unsupported loader %s", loader)
	}
}

// installerJar downloads an installer into the instance, reusing the shared
// cache when it already holds the same file. The installer always ends up in
// the server directory so the files it writes beside itself (libraries, scripts,
// logs) belong to the instance rather than the cache.
func installerJar(ctx context.Context, cache *jarcache.Cache, key, serverDir, name, url string, task *progress.Task) (string, error) {
	dest := filepath.Join(serverDir, name)
	fetch := func(dest string) error {
		return download.ToFile(ctx, nil, url, dest, nil, task)
	}
	if cache != nil {
		if err := cache.CopyInto(key, dest, fetch); err == nil {
			return dest, nil
		}
		// A cache problem must never block an install.
	}
	return dest, fetch(dest)
}

// ResolveLoaderVersion returns the requested loader version, or the latest
// one when lv is empty. Vanilla has no loader version.
func ResolveLoaderVersion(ctx context.Context, loader LoaderKind, mcVersion, lv string) (string, error) {
	if lv != "" {
		if loader == LoaderNeoForge {
			lv = normalizeNeoForgeVersion(mcVersion, lv)
		}
		return lv, nil
	}
	switch loader {
	case LoaderFabric:
		return LatestFabricLoader(ctx, mcVersion)
	case LoaderQuilt:
		return LatestQuiltLoader(ctx, mcVersion)
	case LoaderForge:
		return latestForgeVersion(ctx, mcVersion)
	case LoaderNeoForge:
		return latestNeoForgeVersion(ctx, mcVersion)
	}
	return "", nil
}

func installVanilla(ctx context.Context, cache *jarcache.Cache, serverDir, mcVersion string, task *progress.Task) error {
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
	task.Stage("Installing server jar")
	fetch := func(dest string) error {
		return download.ToFileVerified(ctx, nil, vjson.Downloads.Server.URL, dest, nil, task, "sha1", vjson.Downloads.Server.SHA1)
	}
	// The jar for a Minecraft version is identical everywhere and large, so
	// keeping it turns "download 50 MB per instance" into "download once".
	key := "vanilla-" + mcVersion + "-" + strings.ToLower(vjson.Downloads.Server.SHA1)
	if cache != nil {
		if err := cache.CopyInto(key, dest, fetch); err == nil {
			return nil
		}
		// A cache problem must never block an install.
	}
	return fetch(dest)
}

func installFabric(ctx context.Context, cache *jarcache.Cache, serverDir, mcVersion, loaderVersion string, rt java.Runtime, task *progress.Task) error {
	// latest installer version
	instVer, err := latestFabricInstaller(ctx)
	if err != nil {
		return err
	}
	installerURL := fmt.Sprintf("https://maven.fabricmc.net/net/fabricmc/fabric-installer/%s/fabric-installer-%s.jar", instVer, instVer)
	task.Stage("Downloading Fabric installer")
	installerPath, err := installerJar(ctx, cache, "fabric-installer-"+instVer, serverDir, "fabric-installer.jar", installerURL, task)
	if err != nil {
		return err
	}
	defer os.Remove(installerPath)
	// run installer
	task.Stage("Running Fabric installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "server", "-mcversion", mcVersion, "-loader", loaderVersion, "-downloadMinecraft")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("fabric installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
	return nil
}

func installQuilt(ctx context.Context, cache *jarcache.Cache, serverDir, mcVersion, loaderVersion string, rt java.Runtime, task *progress.Task) error {
	installerURL, err := latestQuiltInstaller(ctx)
	if err != nil {
		return err
	}
	task.Stage("Downloading Quilt installer")
	installerPath, err := installerJar(ctx, cache, "quilt-"+path.Base(installerURL), serverDir, "quilt-installer.jar", installerURL, task)
	if err != nil {
		return err
	}
	defer os.Remove(installerPath)
	task.Stage("Running Quilt installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath,
		"install", "server", mcVersion, loaderVersion,
		"--install-dir="+serverDir, "--download-server")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("quilt installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
	return nil
}

func installForge(ctx context.Context, cache *jarcache.Cache, serverDir, mcVersion, forgeVersion string, rt java.Runtime, task *progress.Task) error {
	installerURL := fmt.Sprintf("https://maven.minecraftforge.net/net/minecraftforge/forge/%s-%s/forge-%s-%s-installer.jar", mcVersion, forgeVersion, mcVersion, forgeVersion)
	task.Stage("Downloading Forge installer")
	installerPath, err := installerJar(ctx, cache, "forge-installer-"+mcVersion+"-"+forgeVersion, serverDir, "forge-installer.jar", installerURL, task)
	if err != nil {
		return err
	}
	defer os.Remove(installerPath)
	task.Stage("Running Forge installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("forge installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
	return nil
}

func installNeoForge(ctx context.Context, cache *jarcache.Cache, serverDir, mcVersion, neoForgeVersion string, rt java.Runtime, task *progress.Task) error {
	artifact, _ := neoforgeArtifact(mcVersion)
	installerURL := fmt.Sprintf("https://maven.neoforged.net/releases/net/neoforged/%s/%s/%s-%s-installer.jar",
		artifact, neoForgeVersion, artifact, neoForgeVersion)
	task.Stage("Downloading NeoForge installer")
	installerPath, err := installerJar(ctx, cache, "neoforge-installer-"+mcVersion+"-"+neoForgeVersion, serverDir, "neoforge-installer.jar", installerURL, task)
	if err != nil {
		return err
	}
	defer os.Remove(installerPath)
	task.Stage("Running NeoForge installer")
	javaBin := java.BinaryPath(rt)
	cmd := exec.CommandContext(ctx, javaBin, "-jar", installerPath, "--installServer")
	cmd.Dir = serverDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("neoforge installer failed: %w\n%s", err, tailText(string(out), 4000))
	}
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

func LatestFabricLoader(ctx context.Context, mcVersion string) (string, error) {
	var loaders []struct {
		Loader struct {
			Version string `json:"version"`
			Stable  bool   `json:"stable"`
		} `json:"loader"`
	}
	if err := fetchJSON(ctx, "https://meta.fabricmc.net/v2/versions/loader/"+mcVersion, &loaders); err != nil {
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

func latestFabricInstaller(ctx context.Context) (string, error) {
	var installers []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := fetchJSON(ctx, "https://meta.fabricmc.net/v2/versions/installer", &installers); err != nil {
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

func latestForgeVersion(ctx context.Context, mcVersion string) (string, error) {
	var promo struct {
		Promos map[string]string `json:"promos"`
	}
	if err := fetchJSON(ctx, "https://files.minecraftforge.net/net/minecraftforge/forge/promotions_slim.json", &promo); err != nil {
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

func LatestQuiltLoader(ctx context.Context, mcVersion string) (string, error) {
	var entries []struct {
		Loader struct {
			Version string `json:"version"`
		} `json:"loader"`
	}
	if err := fetchJSON(ctx, "https://meta.quiltmc.org/v3/versions/loader/"+mcVersion, &entries); err != nil {
		return "", err
	}
	best := ""
	for _, e := range entries {
		v := e.Loader.Version
		if v == "" {
			continue
		}
		if best == "" || preferLoaderVersion(v, best) {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("no quilt loader for %s", mcVersion)
	}
	return best, nil
}

// preferLoaderVersion ranks loader versions: releases before prereleases,
// then the higher version.
func preferLoaderVersion(a, b string) bool {
	aPre, bPre := strings.Contains(a, "-"), strings.Contains(b, "-")
	if aPre != bPre {
		return !aPre
	}
	return cmpVersion(a, b) > 0
}

func latestQuiltInstaller(ctx context.Context) (string, error) {
	var installers []struct {
		Version string `json:"version"`
		URL     string `json:"url"`
	}
	if err := fetchJSON(ctx, "https://meta.quiltmc.org/v3/versions/installer", &installers); err != nil {
		return "", err
	}
	for _, i := range installers {
		if i.URL != "" {
			return i.URL, nil
		}
	}
	return "", fmt.Errorf("no quilt installer")
}

// neoforgeArtifact returns the Maven artifact holding a Minecraft version's
// NeoForge releases and the version prefix to match. 1.20.1 editions predate
// NeoForge's own artifact and live under "forge" with the MC version prefixed.
func neoforgeArtifact(mcVersion string) (artifact, prefix string) {
	if cmpVersion(mcVersion, "1.20.2") < 0 {
		return "forge", mcVersion + "-"
	}
	return "neoforge", neoforgeVersionPrefix(mcVersion) + "."
}

// neoforgeVersionPrefix maps a Minecraft version to the NeoForge version
// prefix. NeoForge drops the leading "1." (1.21.1 -> 21.1) and pads the
// version to two components; year-based versions (26.1) carry an extra
// hotfix component (26.1 -> 26.1.0).
func neoforgeVersionPrefix(mcVersion string) string {
	parts := strings.Split(strings.TrimPrefix(mcVersion, "1."), ".")
	want := 2
	if n, _ := strconv.Atoi(parts[0]); n >= 26 {
		want = 3
	}
	for len(parts) < want {
		parts = append(parts, "0")
	}
	return strings.Join(parts[:want], ".")
}

// normalizeNeoForgeVersion adds the Minecraft prefix that the legacy 1.20.1
// artifact uses, so versions copied from launchers still resolve.
func normalizeNeoForgeVersion(mcVersion, v string) string {
	if cmpVersion(mcVersion, "1.20.2") < 0 && !strings.HasPrefix(v, mcVersion+"-") {
		return mcVersion + "-" + v
	}
	return v
}

func latestNeoForgeVersion(ctx context.Context, mcVersion string) (string, error) {
	artifact, prefix := neoforgeArtifact(mcVersion)
	var meta struct {
		Versions []string `json:"versions"`
	}
	if err := fetchJSON(ctx, "https://maven.neoforged.net/api/maven/versions/releases/net/neoforged/"+artifact, &meta); err != nil {
		return "", err
	}
	best := ""
	for _, v := range meta.Versions {
		if !strings.HasPrefix(v, prefix) || strings.Contains(v, "-beta") || strings.Contains(v, "-alpha") {
			continue
		}
		if best == "" || cmpVersion(v, best) > 0 {
			best = v
		}
	}
	if best == "" {
		return "", fmt.Errorf("no NeoForge version for %s", mcVersion)
	}
	return best, nil
}

// fetchJSON GETs url and decodes its JSON body. The metadata lookups use the
// caller's context, so cancelling an install stops them too.
func fetchJSON(ctx context.Context, url string, out any) error {
	req, err := httpx.NewRequest(ctx, http.MethodGet, url, nil)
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

// loaderArgsFile returns the JVM args file a Forge-family installer wrote
// under libraries/ (win_args.txt on Windows, unix_args.txt elsewhere). When
// several installs exist, the most recently written one wins.
func loaderArgsFile(serverDir string) string {
	name := "unix_args.txt"
	if os.PathSeparator == '\\' {
		name = "win_args.txt"
	}
	best := ""
	var bestTime time.Time
	_ = filepath.Walk(filepath.Join(serverDir, "libraries"), func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || info.Name() != name {
			return nil
		}
		if best == "" || info.ModTime().After(bestTime) {
			best, bestTime = path, info.ModTime()
		}
		return nil
	})
	return best
}

// valueFlags are the Forge/NeoForge arguments whose value may contain spaces
// (a path under a directory with one, for example). The file has no quoting,
// so the value is taken as the rest of the line, or the next line when the
// flag stands alone.
var valueFlags = map[string]bool{
	"-p":            true,
	"-classpath":    true,
	"--module-path": true,
	"--add-opens":   true,
	"--add-exports": true,
	"--add-reads":   true,
}

// readArgsFile splits a Forge/NeoForge args file into command-line arguments.
// A line may hold several whitespace-separated arguments, so plain fields are
// kept except for valueFlags, whose value is rejoined.
func readArgsFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	var args []string
	for i := 0; i < len(lines); i++ {
		fields := strings.Fields(lines[i])
		for j := 0; j < len(fields); j++ {
			arg := fields[j]
			if !valueFlags[arg] {
				args = append(args, arg)
				continue
			}
			value := strings.Join(fields[j+1:], " ")
			if value == "" && i+1 < len(lines) {
				i++
				value = strings.TrimSpace(lines[i])
			}
			args = append(args, arg)
			if value != "" {
				args = append(args, value)
			}
			break // the rest of the line was consumed as the value
		}
	}
	return args, nil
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
	if err := writeFileAtomic(path, doc.Bytes(), 0o600); err != nil {
		return err
	}
	return nil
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
eula_accepted_at = %q
`, in.ID, in.Name, in.MCVersion, in.Loader, in.LoaderVersion, in.Port, in.ModpackID, in.ModpackName, in.ModpackVersion, in.ModpackVersionName, optionalTime(in.EULAAcceptedAt))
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
	if n <= 0 {
		return "", nil
	}
	// Reject the 4 bytes above 252 so every character is equally likely;
	// plain modulo would make a-d 8/256 likely instead of 7/256.
	const limit = 256 - (256 % len(letters))
	out := make([]byte, 0, n)
	buf := make([]byte, n)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, letters[int(b)%len(letters)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out), nil
}
