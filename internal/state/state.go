package state

import (
	"context"
	"database/sql"
	"os"

	"codeberg.org/loopthread/anvil/internal/core/backup"
	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/java"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/core/procreg"
	"codeberg.org/loopthread/anvil/internal/core/progress"
	"codeberg.org/loopthread/anvil/internal/core/providers/curseforge"
	"codeberg.org/loopthread/anvil/internal/core/providers/modrinth"
	"codeberg.org/loopthread/anvil/internal/core/serverproc"
	"codeberg.org/loopthread/anvil/internal/core/settings"
	"codeberg.org/loopthread/anvil/internal/core/store"
)

var (
	DataDir  string
	Paths    config.Paths
	DB       *sql.DB
	Events   *events.Bus
	Progress *progress.Manager
	Settings settings.Settings
	Java     *java.Manager
	Proc     *serverproc.Manager
	Inst     *instance.Manager
	Modpack  *modpack.Manager
	Backup   *backup.Manager
)

// CurseForgeKey is the effective key: the saved setting first, then the
// environment variable.
func CurseForgeKey(s settings.Settings) string {
	if s.CurseForgeAPIKey != "" {
		return s.CurseForgeAPIKey
	}
	return os.Getenv("CURSEFORGE_API_KEY")
}

// applySettings pushes settings that are read at runtime into their owners.
func applySettings(s settings.Settings) {
	if p, ok := Modpack.Providers[modpack.ProviderCurseForge].(*curseforge.Provider); ok {
		p.SetAPIKey(CurseForgeKey(s))
	}
}

// SaveSettings persists the settings and applies them immediately.
func SaveSettings(s settings.Settings) (settings.Settings, error) {
	s = s.Normalize()
	if err := s.Save(Paths.Config); err != nil {
		return Settings, err
	}
	Settings = s
	applySettings(s)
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
	DB = db
	ev := events.New()
	Events = ev
	prog := progress.NewManager(ev)
	Progress = prog
	jm := java.NewManager(paths, prog)
	Java = jm
	pm := serverproc.NewManager(ev, procreg.New(paths.Run), paths.Logs)
	Proc = pm
	im := instance.NewManager(paths, db, jm, pm, prog)
	Inst = im
	providers := map[modpack.ProviderKind]modpack.Provider{
		modpack.ProviderModrinth:   modrinth.New(),
		modpack.ProviderCurseForge: curseforge.New(CurseForgeKey(cfg)),
	}
	Modpack = modpack.NewManager(paths, db, im, providers, prog)
	bm := backup.NewManager(paths, im, pm, ev, prog)
	Backup = bm
	bm.StartScheduler(context.Background())
	return nil
}
