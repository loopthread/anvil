package state

import (
	"database/sql"

	"codeberg.org/loopthread/anvil/internal/core/config"
)

var (
	DataDir string
	Paths   config.Paths
	DB      *sql.DB
)
