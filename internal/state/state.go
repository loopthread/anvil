package state

import (
	"database/sql"

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/java"
	"codeberg.org/loopthread/anvil/internal/core/serverproc"
)

var (
	DataDir string
	Paths   config.Paths
	DB      *sql.DB
	Events  *events.Bus
	Java    *java.Manager
	Proc    *serverproc.Manager
	Inst    *instance.Manager
)
