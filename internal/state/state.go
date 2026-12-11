package state

import (
	"context"
	"database/sql"

	"github.com/loopthread/anvil/internal/core/backup"
	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/jarcache"
	"github.com/loopthread/anvil/internal/core/java"
	"github.com/loopthread/anvil/internal/core/modpack"
	"github.com/loopthread/anvil/internal/core/mods"
	"github.com/loopthread/anvil/internal/core/procreg"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/providers/modrinth"
	"github.com/loopthread/anvil/internal/core/serverproc"
	"github.com/loopthread/anvil/internal/core/settings"
	"github.com/loopthread/anvil/internal/core/store"
	"github.com/loopthread/anvil/internal/core/update"
)

var (
	DataDir  string
	Paths    config.Paths
	DB       *sql.DB
	Events   *events.Bus
	Progress *progress.Manager
	Settings settings.Settings

	// AppVersion/AppCommit identify the running build for self-update. The
	// entrypoints set them from the release-stamped values before Init;
	// tests that skip that get dev-build defaults.
	AppVersion = "0.1.0-dev"
	AppCommit  string

	// RequestRestart asks the desktop app to quit and relaunch itself, which
	// the updater uses after replacing the binary. The GUI entrypoint installs
	// the hook; it stays nil in headless builds, where a supervisor owns the
	// process.
	RequestRestart func()

	Update  *update.Manager
	Java    *java.Manager
	Proc    *serverproc.Manager
	Inst    *instance.Manager
	Modpack *modpack.Manager
	Mods    *mods.Manager
	Backup  *backup.Manager
	// JarCache shares downloaded server jars and installers between instances.
	JarCache *jarcache.Cache

	// schedulerCancel stops the backup scheduler of a previous Init, so
	// re-initialising (tests, embedded use) cannot run two schedulers.
	schedulerCancel context.CancelFunc
)

// SaveSettings persists the settings.
func SaveSettings(s settings.Settings) (settings.Settings, error) {
	s = s.Normalize()
	if err := s.Save(Paths.Config); err != nil {
		return Settings, err
	}
	Settings = s
	return s, nil
}

func Init(dataDir string) error {
	dir, err := config.ResolveDataDir(dataDir)
	if err != nil {
		return err
	}
	paths, err := config.NewPaths(dir)
	if err != nil {
		return err
	}
	Paths = paths
	cfg, err := settings.Load(paths.Config)
	if err != nil {
		return err
	}
	Settings = cfg
	db, err := store.Open(paths.DB)
	if err != nil {
		return err
	}
	// Re-initialising replaces the previous state: stop its scheduler and
	// close its database handle instead of leaking them.
	if schedulerCancel != nil {
		schedulerCancel()
		schedulerCancel = nil
	}
	if DB != nil {
		_ = DB.Close()
	}
	DB = db
	ev := events.New()
	Events = ev
	prog := progress.NewManager(ev)
	Progress = prog
	Update = update.NewManager(paths, prog, AppVersion, AppCommit)
	jm := java.NewManager(paths, prog)
	Java = jm
	// The budget is read on every store, so changing the setting applies
	// without restarting Anvil.
	JarCache = jarcache.New(paths.Jars, func() int64 {
		return int64(Settings.JarCacheMB) * 1024 * 1024
	})
	pm := serverproc.NewManager(ev, procreg.New(paths.Run), paths.Logs)
	Proc = pm
	im := instance.NewManager(paths, db, jm, pm, prog, JarCache)
	Inst = im
	providers := map[modpack.ProviderKind]modpack.Provider{
		modpack.ProviderModrinth: modrinth.New(),
	}
	Modpack = modpack.NewManager(paths, db, im, providers, prog)
	Mods = mods.NewManager(im, providers)
	bm := backup.NewManager(paths, im, pm, ev, prog)
	Backup = bm
	schedCtx, cancel := context.WithCancel(context.Background())
	schedulerCancel = cancel
	bm.StartScheduler(schedCtx)
	return nil
}
