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

func (m *Manager) Create(ctx context.Context, instID string) (Backup, error) {
	bk, err := m.create(ctx, instID, nil)
	if err != nil {
		return bk, err
	}
	// Enforce the instance's retention only after a backup exists, so a failed
	// backup never costs the user an old one. Pruning is best effort: a file
	// that cannot be deleted is retried by the next backup, and failing the
	// fresh backup over it would lose both.
	m.pruneFor(instID)
	return bk, nil
}

// create writes a backup archive without applying retention, so callers that
// must not delete anything (a restore protecting its source) can use it. When
// parent is given the work reports into that task instead of starting one.
func (m *Manager) create(ctx context.Context, instID string, parent *progress.Task) (bk Backup, err error) {
	in, err := m.Inst.Get(instID)
	if err != nil {
		return Backup{}, err
	}
	task := parent
	if task == nil {
		task = m.Progress.Start(ctx, progress.KindBackupCreate, "Backing up “"+in.Name+"”", instID)
		defer func() { task.End(err) }()
	}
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
		// Open the source before creating the zip entry, so a file that
		// vanished (or a dangling symlink) does not leave an empty entry.
		src, err := os.Open(e.path)
		if err != nil {
			if os.IsNotExist(err) {
				continue // removed while the backup was running
			}
			return fail(err)
		}
		w, err := zw.Create(e.rel)
		if err != nil {
			src.Close()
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

// pruneFor applies the instance's retention to its stored backups.
func (m *Manager) pruneFor(instID string) {
	in, err := m.Inst.Get(instID)
	if err != nil {
		return
	}
	m.prune(instID, in.BackupKeep)
}

// prune keeps the newest keep backups of an instance and deletes the rest.
// A keep of 0 or less keeps everything. This is how scheduled backups cannot
// fill the disk: unbounded growth is the default failure mode of a timer.
func (m *Manager) prune(instID string, keep int) {
	if keep <= 0 {
		return
	}
	list, err := m.List(instID)
	if err != nil || len(list) <= keep {
		return
	}
	for _, old := range list[keep:] {
		_ = os.Remove(old.Path)
	}
}

// Restore replaces the parts of an instance's server directory that the backup
// covers (its worlds and the config files Anvil knows about) with the archive's
// content, leaving everything else — mods, jars, libraries — alone.
//
// Nothing live is removed until a complete copy of what replaces it has been
// staged beside it, and the current world is backed up first, so a failed or
// regretted restore is always recoverable.
func (m *Manager) Restore(ctx context.Context, instID, backupPath string) (err error) {
	in, err := m.Inst.Get(instID)
	if err != nil {
		return err
	}
	// Read the archive before doing anything expensive: a corrupt or empty
	// backup must fail while the server directory is still untouched.
	files, _, err := archive.CountZip(backupPath)
	if err != nil {
		return fmt.Errorf("read backup %s: %w", filepath.Base(backupPath), err)
	}
	if files == 0 {
		return fmt.Errorf("backup %s contains no files", filepath.Base(backupPath))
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

	// Keep a copy of what is about to be replaced. The restore refuses to go
	// on without it, which is what makes the operation undoable.
	if _, statErr := os.Stat(serverDir); statErr == nil {
		task.Stage("Backing up the current server")
		if _, err := m.create(ctx, instID, task); err != nil {
			return fmt.Errorf("refusing to restore without a pre-restore backup: %w", err)
		}
	}

	// Stage the archive next to the server directory, on the same filesystem:
	// installing it is then a rename rather than a copy, and a half-extracted
	// archive never touches the live files.
	instDir := filepath.Dir(serverDir)
	stageDir, err := os.MkdirTemp(instDir, ".restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stageDir)

	task.Stage("Reading backup files")
	if err := archive.ExtractZip(ctx, backupPath, stageDir, "Reading backup files", task); err != nil {
		return err
	}
	// The backup may predate a port or RCON change: re-apply the instance's
	// managed keys to the staged copy so it matches its record again. Only when
	// the backup actually carries the file: a backup without server.properties
	// must not replace the live one with a bare managed-keys file.
	if _, statErr := os.Stat(filepath.Join(stageDir, "server.properties")); statErr == nil {
		if err := instance.WriteServerProperties(stageDir, in); err != nil {
			return err
		}
	}
	// Never let an archive revoke an acceptance, and never grant one.
	if !in.EULAAcceptedAt.IsZero() {
		if err := instance.WriteEULA(stageDir, true); err != nil {
			return err
		}
	}

	tops, err := topLevelNames(stageDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		return err
	}
	oldDir, err := os.MkdirTemp(instDir, ".restore-old-")
	if err != nil {
		return err
	}

	task.Stage("Installing restored files")
	if err := swapIn(serverDir, stageDir, oldDir, tops); err != nil {
		// The replaced content stays on disk: if a rollback could not finish,
		// this directory holds the only copy of it.
		return fmt.Errorf("install restored files: %w (the previous files are kept in %s)", err, oldDir)
	}
	_ = os.RemoveAll(oldDir)
	return nil
}

// topLevelNames lists what an archive staged, which is the unit of a restore: a
// world directory is replaced as a whole, a config file on its own.
func topLevelNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// swapIn replaces each top-level entry of serverDir with the staged one. Old
// entries are moved into oldDir before the replacement is renamed in, and a
// failure part-way through puts everything back.
func swapIn(serverDir, stageDir, oldDir string, tops []string) error {
	var done []string
	rollback := func() {
		for i := len(done) - 1; i >= 0; i-- {
			top := done[i]
			dst := filepath.Join(serverDir, top)
			// Move the restored copy back to the stage, then restore the
			// original. The staged entry was renamed away, so both renames
			// leave the sides intact.
			_ = os.Rename(dst, filepath.Join(stageDir, top))
			old := filepath.Join(oldDir, top)
			if _, statErr := os.Lstat(old); statErr == nil {
				_ = os.Rename(old, dst)
			}
		}
	}
	for _, top := range tops {
		src := filepath.Join(stageDir, top)
		dst := filepath.Join(serverDir, top)
		old := filepath.Join(oldDir, top)
		if _, statErr := os.Lstat(dst); statErr == nil {
			if err := os.Rename(dst, old); err != nil {
				rollback()
				return err
			}
		}
		if err := os.Rename(src, dst); err != nil {
			if _, statErr := os.Lstat(old); statErr == nil {
				_ = os.Rename(old, dst)
			}
			rollback()
			return err
		}
		done = append(done, top)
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
