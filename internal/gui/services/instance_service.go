package services

import (
	"database/sql"

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/store"
)

// InstanceService exposes instance operations to the Wails frontend.
type InstanceService struct {
	db *sql.DB
}

func (s *InstanceService) ensureDB() error {
	if s.db != nil {
		return nil
	}
	dir, err := config.ResolveDataDir("")
	if err != nil {
		return err
	}
	paths, err := config.NewPaths(dir)
	if err != nil {
		return err
	}
	db, err := store.Open(paths.DB)
	if err != nil {
		return err
	}
	s.db = db
	return nil
}

// ListInstances returns all instances.
func (s *InstanceService) ListInstances() ([]instance.Instance, error) {
	if err := s.ensureDB(); err != nil {
		return nil, err
	}
	return instance.NewRepository(s.db).List()
}
