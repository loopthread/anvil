package modpack

import (
	"archive/zip"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/progress"
)

type Manager struct {
	Paths       config.Paths
	DB          *sql.DB
	Progress    *progress.Manager
	InstanceMgr *instance.Manager
	Providers   map[ProviderKind]Provider
	ModStore    *ModStore
}

func NewManager(paths config.Paths, db *sql.DB, inst *instance.Manager, providers map[ProviderKind]Provider, prog *progress.Manager) *Manager {
	return &Manager{
		Paths:       paths,
		DB:          db,
		Progress:    prog,
		InstanceMgr: inst,
		Providers:   providers,
		ModStore:    NewModStore(db),
	}
}

func (m *Manager) provider(kind ProviderKind) (Provider, error) {
	p, ok := m.Providers[kind]
	if !ok {
		return nil, fmt.Errorf("provider %s not available", kind)
	}
	return p, nil
}

func (m *Manager) Search(ctx context.Context, kind ProviderKind, f SearchFilters) ([]Project, error) {
	p, err := m.provider(kind)
	if err != nil {
		return nil, err
	}
	return p.Search(ctx, f)
}

func (m *Manager) GetVersions(ctx context.Context, kind ProviderKind, projectID, mcVersion string, loader instance.LoaderKind) ([]Version, error) {
	p, err := m.provider(kind)
	if err != nil {
		return nil, err
	}
	return p.GetVersions(ctx, projectID, mcVersion, loader)
}

func (m *Manager) Install(ctx context.Context, kind ProviderKind, projectID, versionID, name string, port, memory int) (in instance.Instance, err error) {
	p, err := m.provider(kind)
	if err != nil {
		return instance.Instance{}, err
	}
	versions, err := p.GetVersions(ctx, projectID, "", "")
	if err != nil {
		return instance.Instance{}, err
	}
	var v Version
	found := false
	for _, ver := range versions {
		if ver.ID == versionID {
			v = ver
			found = true
			break
		}
	}
	if !found {
		return instance.Instance{}, fmt.Errorf("version %s not found", versionID)
	}
	if name == "" {
		name = v.Name
	}
	if port == 0 {
		port = 25565
	}
	if memory == 0 {
		memory = 2048
	}
	loader := v.Loader
	if loader == "" {
		loader = instance.LoaderVanilla
	}
	packName := m.projectName(ctx, kind, projectID)
	versionName := v.Name
	if versionName == "" {
		versionName = v.Version
	}
	task := m.Progress.Start(ctx, progress.KindModpackInstall, "Installing modpack “"+name+"”", "")
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	in, err = m.InstanceMgr.CreateWith(ctx, instance.CreateRequest{
		Name:               name,
		MCVersion:          v.MCVersion,
		Loader:             loader,
		LoaderVersion:      v.LoaderVer,
		Port:               port,
		MemoryMB:           memory,
		SkipServerInstall:  true,
		ModpackID:          projectID,
		ModpackVersion:     v.ID,
		ModpackName:        packName,
		ModpackVersionName: versionName,
	}, task)
	if err != nil {
		return instance.Instance{}, err
	}
	task.SetInstanceID(in.ID)
	installed := false
	defer func() {
		if !installed {
			_ = m.InstanceMgr.Delete(in.ID, true)
		}
	}()
	serverDir := filepath.Join(m.Paths.Instances, in.ID, "server")
	// install server base
	rt, err := m.InstanceMgr.Java.EnsureWith(ctx, instance.ResolveRequiredJava(ctx, v.MCVersion), task)
	if err != nil {
		return instance.Instance{}, fmt.Errorf("java ensure: %w", err)
	}
	if err := instance.InstallServer(ctx, m.InstanceMgr.Cache, loader, serverDir, v.MCVersion, in.LoaderVersion, rt, task); err != nil {
		return instance.Instance{}, fmt.Errorf("install server: %w", err)
	}
	if err := p.Install(ctx, serverDir, v, task); err != nil {
		return instance.Instance{}, err
	}
	if err := instance.WriteServerProperties(serverDir, in); err != nil {
		return instance.Instance{}, err
	}
	if err := instance.WriteInstanceToml(filepath.Join(m.Paths.Instances, in.ID, "instance.toml"), in); err != nil {
		return instance.Instance{}, err
	}
	installed = true
	return in, nil
}

func (m *Manager) Update(ctx context.Context, instanceID string) (v Version, updated bool, err error) {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return Version{}, false, err
	}
	if in.ModpackID == "" {
		return Version{}, false, fmt.Errorf("instance has no modpack")
	}
	task := m.Progress.Start(ctx, progress.KindModpackUpdate, "Updating “"+in.Name+"”", instanceID)
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	task.Stage("Checking for updates")
	// infer the provider: we don't store one, so probe each provider for this project
	var p Provider
	for _, candidate := range m.Providers {
		// check if version exists
		vers, err := candidate.GetVersions(ctx, in.ModpackID, in.MCVersion, in.Loader)
		if err == nil && len(vers) > 0 {
			p = candidate
			break
		}
	}
	if p == nil {
		return Version{}, false, fmt.Errorf("provider not found")
	}
	newV, hasUpdate, err := p.CheckUpdate(ctx, in)
	if err != nil {
		return Version{}, false, err
	}
	if !hasUpdate {
		return newV, false, nil
	}
	// find version object
	versions, _ := p.GetVersions(ctx, in.ModpackID, in.MCVersion, in.Loader)
	var ver Version
	for _, cand := range versions {
		if cand.ID == newV.ID {
			ver = cand
			break
		}
	}
	if ver.ID == "" {
		ver = newV
	}
	// Updating across a Minecraft or loader change would leave the installed
	// server base (and possibly the Java runtime) behind the modpack.
	if ver.MCVersion != "" && ver.MCVersion != in.MCVersion {
		return Version{}, false, fmt.Errorf("modpack version targets Minecraft %s, but this instance runs %s; create a new instance instead", ver.MCVersion, in.MCVersion)
	}
	if ver.Loader != "" && ver.Loader != in.Loader {
		return Version{}, false, fmt.Errorf("modpack version targets %s, but this instance runs %s; create a new instance instead", ver.Loader, in.Loader)
	}
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	// Replace the mods directory as one unit: a failed download must not
	// leave the instance without its previous mods.
	if err := installMods(serverDir, func() error {
		return p.Install(ctx, serverDir, ver, task)
	}); err != nil {
		return Version{}, false, err
	}
	// update instance record
	packName := in.ModpackName
	if packName == "" {
		packName = m.projectName(ctx, p.ID(), in.ModpackID)
	}
	versionName := ver.Name
	if versionName == "" {
		versionName = ver.Version
	}
	if err := m.InstanceMgr.Repo().UpdateModpack(instanceID, in.ModpackID, ver.ID, packName, versionName); err != nil {
		return Version{}, false, err
	}
	in.ModpackVersion = ver.ID
	_ = instance.WriteServerProperties(serverDir, in)
	return ver, true, nil
}

func (m *Manager) Sync(ctx context.Context, instanceID string) (err error) {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return err
	}
	if in.ModpackID == "" {
		return fmt.Errorf("instance has no modpack")
	}
	task := m.Progress.Start(ctx, progress.KindModpackSync, "Syncing “"+in.Name+"”", instanceID)
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	task.Stage("Resolving modpack")
	// find provider
	var p Provider
	for _, candidate := range m.Providers {
		vers, err := candidate.GetVersions(ctx, in.ModpackID, in.MCVersion, in.Loader)
		if err == nil && len(vers) > 0 {
			p = candidate
			break
		}
	}
	if p == nil {
		return fmt.Errorf("provider not found")
	}
	// find current version
	versions, err := p.GetVersions(ctx, in.ModpackID, in.MCVersion, in.Loader)
	if err != nil {
		return err
	}
	var v Version
	for _, ver := range versions {
		if ver.ID == in.ModpackVersion {
			v = ver
			break
		}
	}
	if v.ID == "" {
		if len(versions) == 0 {
			return fmt.Errorf("no versions available for modpack %s", in.ModpackID)
		}
		v = versions[0]
	}
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	task.Stage("Clearing old mods")
	if err := installMods(serverDir, func() error {
		return p.Install(ctx, serverDir, v, task)
	}); err != nil {
		return err
	}
	packName := in.ModpackName
	if packName == "" {
		packName = m.projectName(ctx, p.ID(), in.ModpackID)
	}
	versionName := v.Name
	if versionName == "" {
		versionName = v.Version
	}
	return m.InstanceMgr.Repo().UpdateModpack(instanceID, in.ModpackID, v.ID, packName, versionName)
}

// installMods runs install with the instance's mods directory swapped out.
// When install fails the previous mods are put back, so an interrupted
// update or sync never leaves the instance without its mods.
func installMods(serverDir string, install func() error) error {
	modsDir := filepath.Join(serverDir, "mods")
	stash := modsDir + ".old"
	// A previous run may have crashed after moving the mods away but before
	// restoring or deleting them. Put them back when the current dir is
	// empty instead of discarding the only copy.
	if _, err := os.Stat(stash); err == nil {
		if dirIsEmpty(modsDir) {
			if err := os.RemoveAll(modsDir); err != nil {
				return err
			}
			if err := os.Rename(stash, modsDir); err != nil {
				return err
			}
		} else if err := os.RemoveAll(stash); err != nil {
			return err
		}
	}
	hadMods := false
	if _, err := os.Stat(modsDir); err == nil {
		if err := os.Rename(modsDir, stash); err != nil {
			return err
		}
		hadMods = true
	}
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		if hadMods {
			_ = os.Rename(stash, modsDir)
		}
		return err
	}
	if err := install(); err != nil {
		_ = os.RemoveAll(modsDir)
		if hadMods {
			_ = os.Rename(stash, modsDir)
		}
		return err
	}
	_ = os.RemoveAll(stash)
	return nil
}

// dirIsEmpty reports whether dir is missing or has no entries.
func dirIsEmpty(dir string) bool {
	entries, err := os.ReadDir(dir)
	return err != nil || len(entries) == 0
}

// projectName resolves a project's display name, falling back to its id.
func (m *Manager) projectName(ctx context.Context, kind ProviderKind, id string) string {
	p, err := m.provider(kind)
	if err != nil {
		return id
	}
	if namer, ok := p.(ProjectNamer); ok {
		if name, err := namer.ProjectName(ctx, id); err == nil && name != "" {
			return name
		}
	}
	return id
}

func (m *Manager) Export(ctx context.Context, instanceID, outPath string) (out string, err error) {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return "", err
	}
	task := m.Progress.Start(ctx, progress.KindModpackExport, "Exporting “"+in.Name+"”", instanceID)
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	if outPath == "" {
		outPath = filepath.Join(m.Paths.Cache, "exports", instanceID+".mrpack")
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(f)
	fail := func(err error) (string, error) {
		_ = zw.Close()
		_ = f.Close()
		_ = os.Remove(outPath)
		return "", err
	}

	// Collect the override files first so progress has a total.
	type exportFile struct {
		path string
		arc  string
		size int64
	}
	var files []exportFile
	var total int64
	overrideDirs := []string{"config", "defaultconfigs", "scripts", "kubejs", "mods"}
	task.Stage("Collecting files")
	for _, d := range overrideDirs {
		src := filepath.Join(serverDir, d)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if info.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(serverDir, path)
			if err != nil {
				return err
			}
			files = append(files, exportFile{
				path: path,
				arc:  filepath.ToSlash(filepath.Join("overrides", rel)),
				size: info.Size(),
			})
			total += info.Size()
			return nil
		})
		if err != nil {
			return fail(err)
		}
	}
	task.StageProgress("Compressing files", 0, total, progress.UnitBytes)
	for i, ef := range files {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		task.Steps(i+1, len(files))
		w, err := zw.Create(ef.arc)
		if err != nil {
			return fail(err)
		}
		file, err := os.Open(ef.path)
		if err != nil {
			return fail(err)
		}
		_, err = io.Copy(task.Writer(w), file)
		file.Close()
		if err != nil {
			return fail(err)
		}
	}

	// write the Modrinth index
	index := map[string]interface{}{
		"formatVersion": 1,
		"game":          "minecraft",
		"versionId":     in.ModpackVersion,
		"name":          in.Name,
		"summary":       "",
		"dependencies": map[string]string{
			"minecraft": in.MCVersion,
		},
		"files": []interface{}{},
	}
	loaderKey := map[instance.LoaderKind]string{
		instance.LoaderFabric:   "fabric-loader",
		instance.LoaderQuilt:    "quilt-loader",
		instance.LoaderForge:    "forge",
		instance.LoaderNeoForge: "neoforge",
	}[in.Loader]
	if loaderKey != "" {
		index["dependencies"].(map[string]string)[loaderKey] = in.LoaderVersion
	}
	b, _ := json.Marshal(index)
	w, err := zw.Create("modrinth.index.json")
	if err != nil {
		return fail(err)
	}
	if _, err := w.Write(b); err != nil {
		return fail(err)
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(outPath)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(outPath)
		return "", err
	}
	return outPath, nil
}
