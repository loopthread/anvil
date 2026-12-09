package backup

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/archive"
	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/safepath"
	"github.com/loopthread/anvil/internal/core/serverproc"
)

// Backup describes a stored world backup.
type Backup struct {
	ID         string
	InstanceID string
	Path       string
	Size       int64
	CreatedAt  time.Time
}

type Manager struct {
	Paths    config.Paths
	Inst     *instance.Manager
	Proc     *serverproc.Manager
	Events   *events.Bus
	Progress *progress.Manager
}

func NewManager(paths config.Paths, inst *instance.Manager, proc *serverproc.Manager, ev *events.Bus, prog *progress.Manager) *Manager {
	return &Manager{Paths: paths, Inst: inst, Proc: proc, Events: ev, Progress: prog}
}

func (m *Manager) Dir(instID string) string {
	return filepath.Join(m.Paths.Backups, instID)
}

// createBackupFile creates a new uniquely named backup archive. The timestamp
// only has second resolution, so a suffix is added when two backups start in
// the same second (a manual backup during a scheduled one, for example).
func (m *Manager) createBackupFile(instID string) (*os.File, string, error) {
	dir := m.Dir(instID)
	ts := time.Now().UTC().Format("20060102-150405")
	for i := 1; ; i++ {
		name := ts + ".zip"
		if i > 1 {
			name = fmt.Sprintf("%s-%d.zip", ts, i)
		}
		path := filepath.Join(dir, name)
		// Backups contain server.properties with the RCON password.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return f, path, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
}

func (m *Manager) Create(ctx context.Context, instID string) (bk Backup, err error) {
	in, err := m.Inst.Get(instID)
	if err != nil {
		return Backup{}, err
	}
	task := m.Progress.Start(ctx, progress.KindBackupCreate, "Backing up “"+in.Name+"”", instID)
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	serverDir := filepath.Join(m.Paths.Instances, instID, "server")
	if m.Proc.IsRunning(instID) {
		// Flush the world and pause auto-save so the archive is consistent.
		task.Stage("Saving the world")
		_ = m.Inst.SendCommand(instID, "save-off")
		_ = m.Inst.SendCommand(instID, "save-all")
		defer func() { _ = m.Inst.SendCommand(instID, "save-on") }()
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return Backup{}, ctx.Err()
		}
	}
	if err := os.MkdirAll(m.Dir(instID), 0o755); err != nil {
		return Backup{}, err
	}
	f, path, err := m.createBackupFile(instID)
	if err != nil {
		return Backup{}, err
	}
	zw := zip.NewWriter(f)
	fail := func(err error) (Backup, error) {
		_ = zw.Close()
		_ = f.Close()
		_ = os.Remove(path)
		return Backup{}, err
	}

	// Collect the files to include first so the progress bar has a total.
	type entry struct {
		path string
		rel  string
		size int64
	}
	// Besides the default world directories, include the configured
	// level-name: a server with level-name=survival keeps its world in
	// survival/, survival_nether/ and survival_the_end/.
	worlds := map[string]bool{"world": true, "world_nether": true, "world_the_end": true}
	if data, err := os.ReadFile(filepath.Join(serverDir, "server.properties")); err == nil {
		if level, ok := instance.ParseProperties(data).Get("level-name"); ok {
			level = strings.TrimSpace(level)
			if level != "" && !strings.ContainsAny(level, `/\`) {
				worlds[level] = true
				worlds[level+"_nether"] = true
				worlds[level+"_the_end"] = true
			}
		}
	}
	var entries []entry
	var total int64
	task.Stage("Scanning server files")
	err = filepath.Walk(serverDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			// A world file that cannot be read would silently produce an
			// incomplete backup, so fail instead.
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(serverDir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if base := filepath.Base(p); base == "session.lock" {
			return nil
		}
		top := strings.SplitN(rel, "/", 2)[0]
		include := worlds[top] || strings.HasPrefix(top, "world")
		// include config files at root
		if !include && !strings.Contains(rel, "/") {
			base := filepath.Base(p)
			if base == "server.properties" || base == "whitelist.json" || base == "ops.json" ||
				base == "banned-players.json" || base == "banned-ips.json" || base == "usercache.json" {
				include = true
			}
		}
		if !include {
			return nil
		}
		// skip logs
		if strings.HasPrefix(rel, "logs/") {
			return nil
		}
		entries = append(entries, entry{path: p, rel: rel, size: info.Size()})
		total += info.Size()
		return nil
	})
	if err != nil {
		return fail(err)
	}

	task.StageProgress("Compressing backup", 0, total, progress.UnitBytes)
	for i, e := range entries {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		task.Steps(i+1, len(entries))
		w, err := zw.Create(e.rel)
		if err != nil {
			return fail(err)
		}
		src, err := os.Open(e.path)
		if err != nil {
			if os.IsNotExist(err) {
				continue // removed while the backup was running
			}
			return fail(err)
		}
		_, err = io.Copy(task.Writer(w), src)
		src.Close()
		if err != nil {
			return fail(err)
		}
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return Backup{}, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return Backup{}, err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return Backup{}, err
	}
	bk = Backup{
		ID:         filepath.Base(path),
		InstanceID: instID,
		Path:       path,
		Size:       fi.Size(),
		CreatedAt:  time.Now().UTC(),
	}
	if m.Events != nil {
		m.Events.Publish("backup.created."+instID, bk)
	}
	return bk, nil
}

func (m *Manager) List(instID string) ([]Backup, error) {
	dir := m.Dir(instID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Backup
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasSuffix(e.Name(), ".zip") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, Backup{
			ID:         e.Name(),
			InstanceID: instID,
			Path:       filepath.Join(dir, e.Name()),
			Size:       fi.Size(),
			CreatedAt:  fi.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (m *Manager) Restore(ctx context.Context, instID, backupPath string) (err error) {
	in, err := m.Inst.Get(instID)
	if err != nil {
		return err
	}
	task := m.Progress.Start(ctx, progress.KindBackupRestore, "Restoring “"+in.Name+"”", instID)
	// Replacing world files halfway is not recoverable, so this cannot be cancelled.
	task.Cancelable(false)
	defer func() { task.End(err) }()
	ctx = task.Ctx(ctx)
	serverDir := filepath.Join(m.Paths.Instances, instID, "server")
	if m.Proc.IsRunning(instID) {
		task.Stage("Stopping the server")
		_ = m.Inst.Stop(instID)
		// wait
		for i := 0; i < 30; i++ {
			if !m.Proc.IsRunning(instID) {
				break
			}
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if m.Proc.IsRunning(instID) {
			return fmt.Errorf("the server is still running; stop it before restoring a backup")
		}
	}
	// Remove the paths the backup contains first: extracting over the
	// existing files would leave stale world data from the current server.
	if err := removeBackedUpPaths(backupPath, serverDir); err != nil {
		return err
	}
	if err := archive.ExtractZip(ctx, backupPath, serverDir, "Restoring backup files", task); err != nil {
		return err
	}
	// The backup may predate a port or RCON change: re-apply the instance's
	// managed keys so server.properties matches its record again.
	return instance.WriteServerProperties(serverDir, in)
}

// removeBackedUpPaths deletes the top-level files and directories contained in
// a backup archive below root.
func removeBackedUpPaths(zipPath, root string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	// Validate every entry before deleting anything, so a malicious archive
	// cannot remove files first and fail afterwards.
	seen := map[string]bool{}
	var tops []string
	for _, f := range zr.File {
		name := filepath.ToSlash(f.Name)
		if name == "" || name == "." {
			continue
		}
		if _, err := safepath.Join(root, name); err != nil {
			return err
		}
		top := strings.SplitN(name, "/", 2)[0]
		if top == "." || seen[top] {
			continue
		}
		seen[top] = true
		tops = append(tops, top)
	}
	for _, top := range tops {
		target, err := safepath.Join(root, top)
		if err != nil {
			return err
		}
		if err := os.RemoveAll(target); err != nil {
			return err
		}
	}
	return nil
}

// Delete removes a backup file. Only files inside the backups directory can
// be deleted, so a caller cannot turn it into an arbitrary file delete.
func (m *Manager) Delete(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(m.Paths.Backups)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("backup %q is outside the backups directory", path)
	}
	return os.Remove(path)
}

// Scheduler: backs up instances with BackupIntervalHours > 0.
func (m *Manager) StartScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.runScheduled(ctx)
			}
		}
	}()
}

func (m *Manager) runScheduled(ctx context.Context) {
	instances, err := m.Inst.List()
	if err != nil {
		return
	}
	for _, in := range instances {
		if in.BackupIntervalHours <= 0 {
			continue
		}
		// check last backup time
		bks, _ := m.List(in.ID)
		var last time.Time
		if len(bks) > 0 {
			last = bks[0].CreatedAt
		}
		if last.IsZero() || time.Since(last) >= time.Duration(in.BackupIntervalHours)*time.Hour {
			_, _ = m.Create(ctx, in.ID)
		}
	}
}
