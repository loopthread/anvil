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
	"codeberg.org/loopthread/anvil/internal/core/store"
)

var (
	DataDir  string
	Paths    config.Paths
	DB       *sql.DB
	Events   *events.Bus
	Progress *progress.Manager
	Java     *java.Manager
	Proc     *serverproc.Manager
	Inst     *instance.Manager
	Modpack  *modpack.Manager
	Backup   *backup.Manager
)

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
	apiKey := os.Getenv("CURSEFORGE_API_KEY")
	providers := map[modpack.ProviderKind]modpack.Provider{
		modpack.ProviderModrinth:   modrinth.New(),
		modpack.ProviderCurseForge: curseforge.New(apiKey),
	}
	Modpack = modpack.NewManager(paths, db, im, providers, prog)
	bm := backup.NewManager(paths, im, pm, ev, prog)
	Backup = bm
	bm.StartScheduler(context.Background())
	return nil
}
