// Package mods manages an instance's mod files and enriches them with mod
// metadata and provider identification.
package mods

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/modmeta"
	"github.com/loopthread/anvil/internal/core/modpack"
	"github.com/loopthread/anvil/internal/core/safepath"
)

// Entry is one mod file as shown in the UI.
type Entry struct {
	FileName    string
	Enabled     bool
	Size        int64
	ModID       string
	Name        string
	Version     string
	Authors     []string
	Loader      string
	Side        string
	ProjectID   string
	ProjectName string
}

// Manager owns the mods directory of every instance.
type Manager struct {
	Inst      *instance.Manager
	Providers map[modpack.ProviderKind]modpack.Provider
}

func NewManager(inst *instance.Manager, providers map[modpack.ProviderKind]modpack.Provider) *Manager {
	return &Manager{Inst: inst, Providers: providers}
}

func (m *Manager) modsDir(instanceID string) (string, error) {
	serverDir, err := m.Inst.ServerDir(instanceID)
	if err != nil {
		return "", err
	}
	return filepath.Join(serverDir, "mods"), nil
}

func isModFile(name string) bool {
	return strings.HasSuffix(name, ".jar") || strings.HasSuffix(name, ".jar.disabled")
}

// List returns the instance's mods, sorted by display name. Mods that Modrinth
// can identify by hash get ProjectID/ProjectName; the rest stay manual.
func (m *Manager) List(instanceID string) ([]Entry, error) {
	dir, err := m.modsDir(instanceID)
	if err != nil {
		return nil, err
	}
	return m.listDir(dir)
}

func (m *Manager) listDir(dir string) ([]Entry, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	out := make([]Entry, 0, len(files))
	hashes := make([]string, 0, len(files))
	hashAt := make([]int, 0, len(files))
	for _, f := range files {
		if f.IsDir() || !isModFile(f.Name()) {
			continue
		}
		path := filepath.Join(dir, f.Name())
		info, ierr := modmeta.Inspect(path)
		if ierr != nil {
			info = modmeta.Info{FileName: f.Name(), Name: strings.TrimSuffix(strings.TrimSuffix(f.Name(), ".disabled"), ".jar"), Side: modmeta.SideUnknown}
		}
		var size int64
		if fi, serr := f.Info(); serr == nil {
			size = fi.Size()
		}
		out = append(out, Entry{
			FileName: f.Name(),
			Enabled:  strings.HasSuffix(f.Name(), ".jar"),
			Size:     size,
			ModID:    info.ModID,
			Name:     info.Name,
			Version:  info.Version,
			Authors:  info.Authors,
			Loader:   info.Loader,
			Side:     string(info.Side),
		})
		if sha1, _, herr := modmeta.Hashes(path); herr == nil {
			hashes = append(hashes, sha1)
			hashAt = append(hashAt, len(out)-1)
		}
	}

	// Identification is best effort: without it mods are simply "manual".
	// The timeout keeps an offline network from stalling the whole listing.
	if p, ok := m.Providers[modpack.ProviderModrinth].(modpack.FileIdentifier); ok && len(hashes) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		identified, ierr := p.IdentifyFiles(ctx, hashes)
		cancel()
		if ierr == nil {
			for i, h := range hashes {
				id, ok := identified[h]
				if !ok {
					continue
				}
				entry := &out[hashAt[i]]
				entry.ProjectID = id.ProjectID
				entry.ProjectName = id.ProjectName
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Name), strings.ToLower(out[j].Name)
		if a == b {
			return out[i].FileName < out[j].FileName
		}
		return a < b
	})
	return out, nil
}

// SetEnabled renames a mod between .jar and .jar.disabled.
func (m *Manager) SetEnabled(instanceID, file string, enabled bool) error {
	dir, err := m.modsDir(instanceID)
	if err != nil {
		return err
	}
	return setEnabled(dir, file, enabled)
}

func setEnabled(dir, file string, enabled bool) error {
	name, err := fsutil.SafeName(file)
	if err != nil {
		return err
	}
	path, err := safepath.Join(dir, name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return err
	}
	disabled := strings.HasSuffix(name, ".disabled")
	switch {
	case enabled && disabled:
		return os.Rename(path, strings.TrimSuffix(path, ".disabled"))
	case !enabled && !disabled:
		if !strings.HasSuffix(name, ".jar") {
			return fmt.Errorf("%s is not a mod jar", name)
		}
		return os.Rename(path, path+".disabled")
	}
	return nil
}

// Remove deletes a mod file.
func (m *Manager) Remove(instanceID, file string) error {
	dir, err := m.modsDir(instanceID)
	if err != nil {
		return err
	}
	return removeMod(dir, file)
}

func removeMod(dir, file string) error {
	name, err := fsutil.SafeName(file)
	if err != nil {
		return err
	}
	path, err := safepath.Join(dir, name)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// Add copies mod jars into the instance, renaming on collision. It returns the
// file names that were added.
func (m *Manager) Add(instanceID string, sources []string) ([]string, error) {
	dir, err := m.modsDir(instanceID)
	if err != nil {
		return nil, err
	}
	return addMods(dir, sources)
}

func addMods(dir string, sources []string) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	added := []string{}
	for _, src := range sources {
		fi, err := os.Stat(src)
		if err != nil {
			return added, err
		}
		if fi.IsDir() {
			continue
		}
		name := filepath.Base(src)
		if !isModFile(name) {
			return added, fmt.Errorf("%s is not a mod jar", name)
		}
		dest, err := safepath.Join(dir, name)
		if err != nil {
			return added, err
		}
		if _, err := os.Stat(dest); err == nil {
			dest = fsutil.UniquePath(dir, name)
		}
		if err := fsutil.CopyFile(src, dest); err != nil {
			return added, err
		}
		added = append(added, filepath.Base(dest))
	}
	return added, nil
}
