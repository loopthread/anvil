package backup

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/archive"
	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/progress"
	"codeberg.org/loopthread/anvil/internal/core/serverproc"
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
		// best-effort save
		task.Stage("Saving the world")
		_ = m.Inst.SendCommand(instID, "save-all")
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return Backup{}, ctx.Err()
		}
	}
	if err := os.MkdirAll(m.Dir(instID), 0o755); err != nil {
		return Backup{}, err
	}
	ts := time.Now().UTC().Format("20060102-150405")
	name := ts + ".zip"
	path := filepath.Join(m.Dir(instID), name)
	f, err := os.Create(path)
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
	var entries []entry
	var total int64
	task.Stage("Scanning server files")
	err = filepath.Walk(serverDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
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
		include := strings.HasPrefix(top, "world")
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
			continue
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
		ID:         name,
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
	}
	return archive.ExtractZip(ctx, backupPath, serverDir, "Restoring backup files", task)
}

func (m *Manager) Delete(path string) error {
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
