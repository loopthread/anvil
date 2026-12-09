//go:build server && web

package main

import (
	"embed"
	"io/fs"

	"github.com/loopthread/anvil/internal/web"
)

// Built with the "web" tag, the headless binary carries the frontend so it
// stays a single executable. Build it with `task build:web`.
//
//go:embed all:frontend/dist
var webAssets embed.FS

func init() {
	if sub, err := fs.Sub(webAssets, "frontend/dist"); err == nil {
		web.Assets = sub
	}
}
