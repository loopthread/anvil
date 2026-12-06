package state

import (
	"fmt"

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/java"
	"codeberg.org/loopthread/anvil/internal/core/serverproc"
	"codeberg.org/loopthread/anvil/internal/core/store"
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
		return fmt.Errorf("open database: %w", err)
	}
	DB = db
	ev := events.New()
	Events = ev
	jm := java.NewManager(paths, ev)
	Java = jm
	pm := serverproc.NewManager(ev)
	Proc = pm
	Inst = instance.NewManager(paths, db, jm, pm, ev)
	return nil
}
