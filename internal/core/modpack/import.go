package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/modmeta"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/safepath"
)

// ImportSummary describes a completed local import.
type ImportSummary struct {
	Name          string
	MCVersion     string
	Loader        instance.LoaderKind
	LoaderVersion string
	ModsImported  int
	ModsSkipped   []string // client-only mods left out
	Source        string   // "prism" or "server-pack"
}

// PrismInfo describes a Prism Launcher instance on disk.
type PrismInfo struct {
	Name              string
	MCVersion         string
	Loader            instance.LoaderKind
	LoaderVersion     string
	ModCount          int
	ClientOnly        []string
	UnsupportedLoader string
}

// ServerPackInfo describes a server pack zip.
type ServerPackInfo struct {
	Name              string
	Version           string
	MCVersion         string
	Loader            instance.LoaderKind
	LoaderVersion     string
	Mods              int
	HasManifest       bool
	UnsupportedLoader string
}

// ---- Prism Launcher ----

type mmcPack struct {
	Components []struct {
		UID     string `json:"uid"`
		Version string `json:"version"`
	} `json:"components"`
}

func prismGameDir(dir string) string {
	for _, sub := range []string{".minecraft", "minecraft"} {
		p := filepath.Join(dir, sub)
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
	}
	return filepath.Join(dir, ".minecraft")
}

func prismInstanceName(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "instance.cfg"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.TrimSpace(key) == "name" {
			return strings.TrimSpace(val)
		}
	}
	return ""
}

// InspectPrism reads a Prism instance directory.
func (m *Manager) InspectPrism(dir string) (PrismInfo, error) {
	info := PrismInfo{Loader: instance.LoaderVanilla}
	data, err := os.ReadFile(filepath.Join(dir, "mmc-pack.json"))
	if err != nil {
		return info, fmt.Errorf("not a Prism Launcher instance (mmc-pack.json missing)")
	}
	var pack mmcPack
	if err := json.Unmarshal(data, &pack); err != nil {
		return info, err
	}
	for _, c := range pack.Components {
		switch c.UID {
		case "net.minecraft":
			info.MCVersion = c.Version
		case "net.fabricmc.fabric-loader":
			info.Loader, info.LoaderVersion = instance.LoaderFabric, c.Version
		case "net.minecraftforge":
			info.Loader, info.LoaderVersion = instance.LoaderForge, c.Version
		case "org.quiltmc.quilt-loader":
			info.Loader, info.LoaderVersion = instance.LoaderQuilt, c.Version
		case "net.neoforged":
			info.Loader, info.LoaderVersion = instance.LoaderNeoForge, c.Version
		}
	}
	if info.Loader == instance.LoaderForge && info.MCVersion != "" {
		info.LoaderVersion = strings.TrimPrefix(info.LoaderVersion, info.MCVersion+"-")
	}
	info.Name = prismInstanceName(dir)
	if info.Name == "" {
		info.Name = filepath.Base(dir)
	}
	info.ModCount, info.ClientOnly = scanMods(filepath.Join(prismGameDir(dir), "mods"))
	return info, nil
}

// scanMods counts jars and names the ones that are client-only.
func scanMods(dir string) (int, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, nil
	}
	count := 0
	var clientOnly []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jar") {
			continue
		}
		count++
		if info, err := modmeta.Inspect(filepath.Join(dir, e.Name())); err == nil && info.ClientOnly() {
			clientOnly = append(clientOnly, e.Name())
		}
	}
	return count, clientOnly
}

// ImportPrism creates an instance from a Prism Launcher instance, installing a
// server base and copying mods and configs. Client-only mods are skipped when
// skipClientOnly is set.
func (m *Manager) ImportPrism(ctx context.Context, dir, name string, port, memory int, skipClientOnly bool) (in instance.Instance, summary ImportSummary, err error) {
	info, err := m.InspectPrism(dir)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	if info.UnsupportedLoader != "" {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("%s instances are not supported yet", info.UnsupportedLoader)
	}
	if info.MCVersion == "" {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("could not determine the Minecraft version")
	}
	if name == "" {
		name = info.Name
	}
	task := m.Progress.Start(ctx, progress.KindModpackImport, "Importing Prism instance “"+name+"”", "")
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	in, err = m.InstanceMgr.CreateWith(ctx, instance.CreateRequest{
		Name:              name,
		MCVersion:         info.MCVersion,
		Loader:            info.Loader,
		LoaderVersion:     info.LoaderVersion,
		Port:              port,
		MemoryMB:          memory,
		SkipServerInstall: true,
		ModpackName:       info.Name,
	}, task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = m.InstanceMgr.Delete(in.ID, true)
		}
	}()
	serverDir := filepath.Join(m.Paths.Instances, in.ID, "server")
	rt, err := m.InstanceMgr.Java.EnsureWith(ctx, instance.ResolveRequiredJava(ctx, info.MCVersion), task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("java ensure: %w", err)
	}
	if err := instance.InstallServer(ctx, m.InstanceMgr.Cache, info.Loader, serverDir, info.MCVersion, in.LoaderVersion, rt, task); err != nil {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("install server: %w", err)
	}

	gameDir := prismGameDir(dir)
	task.Stage("Copying mods")
	modsDir := filepath.Join(serverDir, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	copied, skipped, err := copyPrismMods(ctx, filepath.Join(gameDir, "mods"), modsDir, skipClientOnly, task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	for _, sub := range []string{"config", "defaultconfigs", "scripts", "kubejs"} {
		task.Stage("Copying " + sub)
		if err := copyTree(ctx, filepath.Join(gameDir, sub), filepath.Join(serverDir, sub), task); err != nil {
			return instance.Instance{}, ImportSummary{}, err
		}
	}
	if err := instance.WriteServerProperties(serverDir, in); err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	if err := instance.WriteInstanceToml(filepath.Join(m.Paths.Instances, in.ID, "instance.toml"), in); err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	ok = true
	return in, ImportSummary{
		Name:          name,
		MCVersion:     info.MCVersion,
		Loader:        info.Loader,
		LoaderVersion: info.LoaderVersion,
		ModsImported:  copied,
		ModsSkipped:   skipped,
		Source:        "prism",
	}, nil
}

func copyPrismMods(ctx context.Context, srcDir, destDir string, skipClientOnly bool, task *progress.Task) (int, []string, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil, nil
		}
		return 0, nil, err
	}
	copied := 0
	var skipped []string
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return copied, skipped, err
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jar") {
			continue
		}
		src := filepath.Join(srcDir, e.Name())
		info, ierr := modmeta.Inspect(src)
		if skipClientOnly && ierr == nil && info.ClientOnly() {
			skipped = append(skipped, e.Name())
			continue
		}
		dest := filepath.Join(destDir, e.Name())
		if _, err := os.Stat(dest); err == nil {
			dest = fsutil.UniquePath(destDir, e.Name())
		}
		if err := fsutil.CopyFile(src, dest); err != nil {
			return copied, skipped, err
		}
		copied++
	}
	return copied, skipped, nil
}

// copyTree copies every file under src into dest, preserving relative paths.
func copyTree(ctx context.Context, src, dest string, task *progress.Task) error {
	if _, err := os.Stat(src); err != nil {
		return nil // optional directory
	}
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target, err := safepath.Join(dest, filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return fsutil.CopyFile(path, target)
	})
}

// ---- Server pack zip ----

type cfManifest struct {
	Minecraft struct {
		Version    string `json:"version"`
		ModLoaders []struct {
			ID      string `json:"id"`
			Primary bool   `json:"primary"`
		} `json:"modLoaders"`
	} `json:"minecraft"`
	ManifestType string `json:"manifestType"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Overrides    string `json:"overrides"`
}

var versionRe = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

func guessMCVersion(constraint string) string {
	if constraint == "" {
		return ""
	}
	matches := versionRe.FindAllString(constraint, -1)
	if len(matches) == 0 {
		return ""
	}
	return matches[0]
}

// InspectServerPack reads a server pack zip and tries to determine the
// Minecraft version and loader from its manifest, libraries or mod metadata.
func (m *Manager) InspectServerPack(zipPath string) (ServerPackInfo, error) {
	info := ServerPackInfo{
		Name:   strings.TrimSuffix(filepath.Base(zipPath), filepath.Ext(zipPath)),
		Loader: instance.LoaderVanilla,
	}
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return info, err
	}
	defer r.Close()
	prefix := zipRootPrefix(r)

	var manifest cfManifest
	hasManifest := false
	loaderVotes := map[string]int{}
	mcVotes := map[string]int{}
	inspected := 0
	var forgeLibVersion, fabricLibVersion, quiltLibVersion, neoforgeLibVersion string
	for _, f := range r.File {
		name := strings.TrimPrefix(zipEntryName(f), prefix)
		switch {
		case name == "manifest.json":
			if data, err := readZipEntry(f); err == nil && json.Unmarshal(data, &manifest) == nil {
				hasManifest = manifest.Minecraft.Version != ""
			}
		case strings.HasPrefix(name, "mods/") && strings.HasSuffix(name, ".jar"):
			info.Mods++
			if inspected < 12 {
				inspected++
				if tmp, err := extractTemp(f); err == nil {
					mi, _ := modmeta.Inspect(tmp)
					_ = os.Remove(tmp)
					if mi.Loader != "" {
						loaderVotes[mi.Loader]++
					}
					if v := guessMCVersion(mi.MinecraftVersion); v != "" {
						mcVotes[v]++
					}
				}
			}
		case strings.HasPrefix(name, "libraries/net/minecraftforge/forge/"):
			parts := strings.Split(name, "/")
			if len(parts) > 4 {
				if mc, ver, ok := strings.Cut(parts[4], "-"); ok {
					forgeLibVersion = ver
					if info.MCVersion == "" {
						info.MCVersion = mc
					}
				}
			}
		case strings.HasPrefix(name, "libraries/net/fabricmc/fabric-loader/"):
			parts := strings.Split(name, "/")
			if len(parts) > 4 {
				fabricLibVersion = parts[4]
			}
		case strings.HasPrefix(name, "libraries/org/quiltmc/quilt-loader/"):
			parts := strings.Split(name, "/")
			if len(parts) > 4 {
				quiltLibVersion = parts[4]
			}
		case strings.HasPrefix(name, "libraries/net/neoforged/neoforge/"),
			strings.HasPrefix(name, "libraries/net/neoforged/forge/"):
			parts := strings.Split(name, "/")
			if len(parts) > 4 {
				neoforgeLibVersion = parts[4]
			}
		}
	}

	info.HasManifest = hasManifest
	if hasManifest {
		info.MCVersion = manifest.Minecraft.Version
		info.Version = manifest.Version
		if manifest.Name != "" {
			info.Name = manifest.Name
		}
		chosen := ""
		for _, ml := range manifest.Minecraft.ModLoaders {
			if chosen == "" || ml.Primary {
				chosen = ml.ID
			}
			if ml.Primary {
				break
			}
		}
		if kind, ver, ok := strings.Cut(chosen, "-"); ok {
			switch kind {
			case "forge":
				info.Loader, info.LoaderVersion = instance.LoaderForge, ver
			case "fabric":
				info.Loader, info.LoaderVersion = instance.LoaderFabric, ver
			case "neoforge":
				info.Loader, info.LoaderVersion = instance.LoaderNeoForge, ver
			case "quilt":
				info.Loader, info.LoaderVersion = instance.LoaderQuilt, ver
			}
		}
	}
	if forgeLibVersion != "" {
		info.Loader, info.LoaderVersion = instance.LoaderForge, forgeLibVersion
	}
	if neoforgeLibVersion != "" && info.Loader == instance.LoaderVanilla {
		info.Loader, info.LoaderVersion = instance.LoaderNeoForge, neoforgeLibVersion
	}
	if quiltLibVersion != "" && info.Loader == instance.LoaderVanilla {
		info.Loader, info.LoaderVersion = instance.LoaderQuilt, quiltLibVersion
	}
	if fabricLibVersion != "" && info.Loader == instance.LoaderVanilla {
		info.Loader, info.LoaderVersion = instance.LoaderFabric, fabricLibVersion
	}
	if info.MCVersion == "" {
		info.MCVersion = mostCommon(mcVotes)
	}
	if info.Loader == instance.LoaderVanilla {
		switch mostCommon(loaderVotes) {
		case "fabric":
			info.Loader = instance.LoaderFabric
		case "forge":
			info.Loader = instance.LoaderForge
		case "neoforge":
			info.Loader = instance.LoaderNeoForge
		case "quilt":
			info.Loader = instance.LoaderQuilt
		}
	}
	return info, nil
}

// zipEntryName normalizes an archive entry name: zips created from a
// directory listing sometimes prefix every entry with "./".
func zipEntryName(f *zip.File) string {
	return strings.TrimPrefix(f.Name, "./")
}

// zipRootPrefix returns the common wrapper directory of a zip ("Pack/") or ""
// when entries live at the root. A single top-level directory is only treated
// as a wrapper when its contents look like a pack root, so a zip that simply
// contains only "mods/…" is not stripped.
func zipRootPrefix(r *zip.ReadCloser) string {
	prefix := ""
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := zipEntryName(f)
		if !strings.Contains(name, "/") {
			return ""
		}
		first := strings.SplitN(name, "/", 2)[0]
		if prefix == "" {
			prefix = first
		} else if prefix != first {
			return ""
		}
	}
	if prefix == "" {
		return ""
	}
	for _, f := range r.File {
		rest := strings.TrimPrefix(zipEntryName(f), prefix+"/")
		if rest == zipEntryName(f) {
			continue
		}
		top := strings.SplitN(rest, "/", 2)[0]
		if top == "mods" || top == "config" || rest == "manifest.json" || rest == "server.properties" {
			return prefix + "/"
		}
	}
	return ""
}

func mostCommon(votes map[string]int) string {
	best := ""
	bestN := 0
	for k, n := range votes {
		if n > bestN {
			best, bestN = k, n
		}
	}
	return best
}

// extractTemp writes one archive entry to a temp file and returns its path.
func extractTemp(f *zip.File) (string, error) {
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	tmp, err := os.CreateTemp("", "anvil-mod-*.jar")
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(tmp, rc); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, 4<<20))
}

// serverPackDirs are copied from a server pack; binaries, libraries and
// launcher files are left out since Anvil installs the server base itself.
var serverPackDirs = map[string]bool{
	"mods":           true,
	"config":         true,
	"defaultconfigs": true,
	"scripts":        true,
	"kubejs":         true,
	"datapacks":      true,
}

// ImportServerPack creates an instance from a server pack zip and extracts its
// content directories.
func (m *Manager) ImportServerPack(ctx context.Context, zipPath, name string, port, memory int, mcVersion string, loader instance.LoaderKind, loaderVersion string) (in instance.Instance, summary ImportSummary, err error) {
	info, err := m.InspectServerPack(zipPath)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	if info.UnsupportedLoader != "" && loader == "" {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("%s server packs are not supported yet", info.UnsupportedLoader)
	}
	if mcVersion == "" {
		mcVersion = info.MCVersion
	}
	if loader == "" {
		loader = info.Loader
	}
	if loaderVersion == "" {
		loaderVersion = info.LoaderVersion
	}
	if mcVersion == "" {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("could not determine the Minecraft version; set it explicitly")
	}
	if name == "" {
		name = info.Name
	}
	task := m.Progress.Start(ctx, progress.KindModpackImport, "Importing server pack “"+name+"”", "")
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	in, err = m.InstanceMgr.CreateWith(ctx, instance.CreateRequest{
		Name:               name,
		MCVersion:          mcVersion,
		Loader:             loader,
		LoaderVersion:      loaderVersion,
		Port:               port,
		MemoryMB:           memory,
		SkipServerInstall:  true,
		ModpackName:        info.Name,
		ModpackVersionName: info.Version,
	}, task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = m.InstanceMgr.Delete(in.ID, true)
		}
	}()
	serverDir := filepath.Join(m.Paths.Instances, in.ID, "server")
	rt, err := m.InstanceMgr.Java.EnsureWith(ctx, instance.ResolveRequiredJava(ctx, mcVersion), task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("java ensure: %w", err)
	}
	if err := instance.InstallServer(ctx, m.InstanceMgr.Cache, loader, serverDir, mcVersion, in.LoaderVersion, rt, task); err != nil {
		return instance.Instance{}, ImportSummary{}, fmt.Errorf("install server: %w", err)
	}
	mods, err := extractServerPack(ctx, zipPath, serverDir, task)
	if err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	if err := instance.WriteServerProperties(serverDir, in); err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	if err := instance.WriteInstanceToml(filepath.Join(m.Paths.Instances, in.ID, "instance.toml"), in); err != nil {
		return instance.Instance{}, ImportSummary{}, err
	}
	ok = true
	return in, ImportSummary{
		Name:          name,
		MCVersion:     mcVersion,
		Loader:        loader,
		LoaderVersion: loaderVersion,
		ModsImported:  mods,
		Source:        "server-pack",
	}, nil
}

// extractServerPack unpacks the content directories of a server pack and
// returns how many mod jars were written.
func extractServerPack(ctx context.Context, zipPath, dest string, task *progress.Task) (int, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, err
	}
	defer r.Close()
	prefix := zipRootPrefix(r)

	var total int64
	var selected []*zip.File
	var relNames []string
	for _, f := range r.File {
		rel := strings.TrimPrefix(zipEntryName(f), prefix)
		if !includeServerPackEntry(rel) || strings.HasSuffix(rel, "/") {
			continue
		}
		selected = append(selected, f)
		relNames = append(relNames, rel)
		total += int64(f.UncompressedSize64)
	}
	task.StageProgress("Extracting pack files", 0, total, progress.UnitBytes)
	mods := 0
	for i, f := range selected {
		if err := ctx.Err(); err != nil {
			return mods, err
		}
		rel := relNames[i]
		target, err := safepath.Join(dest, rel)
		if err != nil {
			return mods, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return mods, err
		}
		rc, err := f.Open()
		if err != nil {
			return mods, err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return mods, err
		}
		_, err = io.Copy(task.Writer(out), rc)
		out.Close()
		rc.Close()
		if err != nil {
			return mods, err
		}
		if strings.HasPrefix(rel, "mods/") && strings.HasSuffix(rel, ".jar") {
			mods++
		}
	}
	return mods, nil
}

func includeServerPackEntry(name string) bool {
	parts := strings.SplitN(name, "/", 2)
	if len(parts) < 2 {
		// Keep the pack's server.properties so its world settings survive;
		// Anvil merges its managed keys into it afterwards.
		return name == "server.properties"
	}
	return serverPackDirs[parts[0]]
}
