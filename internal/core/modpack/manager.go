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

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
)

type Manager struct {
	Paths       config.Paths
	DB          *sql.DB
	Events      *events.Bus
	InstanceMgr *instance.Manager
	Providers   map[ProviderKind]Provider
	ModStore    *ModStore
}

func NewManager(paths config.Paths, db *sql.DB, inst *instance.Manager, providers map[ProviderKind]Provider, ev *events.Bus) *Manager {
	return &Manager{
		Paths:       paths,
		DB:          db,
		Events:      ev,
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

func (m *Manager) Install(ctx context.Context, kind ProviderKind, projectID, versionID, name string, port, memory int) (instance.Instance, error) {
	p, err := m.provider(kind)
	if err != nil {
		return instance.Instance{}, err
	}
	versions, err := p.GetVersions(ctx, projectID, "", instance.LoaderVanilla)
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
	in, err := m.InstanceMgr.Create(ctx, instance.CreateRequest{
		Name:              name,
		MCVersion:         v.MCVersion,
		Loader:            loader,
		LoaderVersion:     v.LoaderVer,
		Port:              port,
		MemoryMB:          memory,
		SkipServerInstall: true,
		ModpackID:         projectID,
		ModpackVersion:    v.ID,
	})
	if err != nil {
		return instance.Instance{}, err
	}
	serverDir := filepath.Join(m.Paths.Instances, in.ID, "server")
	// install server base
	rt, err := m.InstanceMgr.Java.Ensure(ctx, instance.RequiredJava(v.MCVersion, loader))
	if err != nil {
		return instance.Instance{}, fmt.Errorf("java ensure: %w", err)
	}
	lv := v.LoaderVer
	if lv == "" && loader == instance.LoaderFabric {
		lv, _ = instance.LatestFabricLoader(v.MCVersion)
	}
	if err := instance.InstallServer(ctx, loader, serverDir, v.MCVersion, lv, rt, m.Events); err != nil {
		return instance.Instance{}, fmt.Errorf("install server: %w", err)
	}
	if err := p.Install(ctx, serverDir, v, func(s string) {
		if m.Events != nil {
			m.Events.Publish("modpack.progress."+in.ID, s)
		}
	}); err != nil {
		return instance.Instance{}, err
	}
	_ = instance.WriteServerProperties(serverDir, in)
	_ = instance.WriteInstanceToml(filepath.Join(m.Paths.Instances, in.ID, "instance.toml"), in)
	return in, nil
}

func (m *Manager) Update(ctx context.Context, instanceID string) (Version, bool, error) {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return Version{}, false, err
	}
	if in.ModpackID == "" {
		return Version{}, false, fmt.Errorf("instance has no modpack")
	}
	// infer provider? We don't store provider. For M2, try modrinth then curseforge.
	var p Provider
	var prov ProviderKind
	for k, candidate := range m.Providers {
		// check if version exists
		vers, err := candidate.GetVersions(ctx, in.ModpackID, in.MCVersion, in.Loader)
		if err == nil && len(vers) > 0 {
			p = candidate
			prov = k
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
	var v Version
	for _, ver := range versions {
		if ver.ID == newV.ID {
			v = ver
			break
		}
	}
	if v.ID == "" {
		v = newV
	}
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	// clear mods
	os.RemoveAll(filepath.Join(serverDir, "mods"))
	os.MkdirAll(filepath.Join(serverDir, "mods"), 0o755)
	if err := p.Install(ctx, serverDir, v, func(s string) {
		if m.Events != nil {
			m.Events.Publish("modpack.progress."+instanceID, s)
		}
	}); err != nil {
		return Version{}, false, err
	}
	// update instance record
	_ = m.InstanceMgr.Repo().UpdateModpack(instanceID, in.ModpackID, v.ID)
	in.ModpackVersion = v.ID
	_ = instance.WriteServerProperties(serverDir, in)
	_ = prov
	return v, true, nil
}

func (m *Manager) Sync(ctx context.Context, instanceID string) error {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return err
	}
	if in.ModpackID == "" {
		return fmt.Errorf("instance has no modpack")
	}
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
	if v.ID == "" && len(versions) > 0 {
		v = versions[0]
	}
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	os.RemoveAll(filepath.Join(serverDir, "mods"))
	os.MkdirAll(filepath.Join(serverDir, "mods"), 0o755)
	if err := p.Install(ctx, serverDir, v, func(s string) {
		if m.Events != nil {
			m.Events.Publish("modpack.progress."+instanceID, s)
		}
	}); err != nil {
		return err
	}
	return nil
}

func (m *Manager) Export(ctx context.Context, instanceID, format, outPath string) (string, error) {
	in, err := m.InstanceMgr.Get(instanceID)
	if err != nil {
		return "", err
	}
	serverDir := filepath.Join(m.Paths.Instances, instanceID, "server")
	if outPath == "" {
		outPath = filepath.Join(m.Paths.Cache, "exports", instanceID+"."+format)
	}
	os.MkdirAll(filepath.Dir(outPath), 0o755)
	f, err := os.Create(outPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()

	// add overrides
	overrideDirs := []string{"config", "defaultconfigs", "scripts", "kubejs", "mods"}
	for _, d := range overrideDirs {
		src := filepath.Join(serverDir, d)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(serverDir, path)
			arcName := filepath.ToSlash(filepath.Join("overrides", rel))
			w, _ := zw.Create(arcName)
			file, _ := os.Open(path)
			defer file.Close()
			io.Copy(w, file)
			return nil
		})
	}

	// write index/manifest
	if format == "modrinth" {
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
		if in.Loader == instance.LoaderFabric {
			index["dependencies"].(map[string]string)["fabric-loader"] = in.LoaderVersion
		}
		if in.Loader == instance.LoaderForge {
			index["dependencies"].(map[string]string)["forge"] = in.LoaderVersion
		}
		b, _ := json.Marshal(index)
		w, _ := zw.Create("modrinth.index.json")
		w.Write(b)
	} else {
		manifest := map[string]interface{}{
			"minecraft": map[string]interface{}{
				"version": in.MCVersion,
				"modLoaders": []map[string]interface{}{
					{"id": string(in.Loader) + "-" + in.LoaderVersion, "primary": true},
				},
			},
			"manifestType":    "minecraftModpack",
			"manifestVersion": 1,
			"name":            in.Name,
			"files":           []interface{}{},
			"overrides":       "overrides",
		}
		b, _ := json.Marshal(manifest)
		w, _ := zw.Create("manifest.json")
		w.Write(b)
	}
	return outPath, nil
}
