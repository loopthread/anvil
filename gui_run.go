//go:build !server

package main

import (
	"embed"
	"io/fs"
	"log"
	"os"

	"github.com/loopthread/anvil/internal/cli"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/gui/services"
	"github.com/loopthread/anvil/internal/state"
	"github.com/loopthread/anvil/internal/web"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

// The desktop binary carries the frontend, so `anvil web` works without a
// frontend/dist directory on disk.
func init() {
	if sub, err := fs.Sub(assets, "frontend/dist"); err == nil {
		web.Assets = sub
	}
}

func runGUI() {
	state.AppVersion = cli.Version
	state.AppCommit = cli.EffectiveCommit()
	if err := state.Init(""); err != nil {
		log.Fatal(err)
	}
	exe, _ := os.Executable() // before any update can replace it
	quit := &quitPrompt{exe: exe}
	// The updater reaches the quit machinery through this hook rather than
	// importing Wails into the service layer.
	state.RequestRestart = quit.requestRestart
	app := application.New(application.Options{
		Name:        "anvil",
		Description: "Minecraft server manager",
		Services: []application.Service{
			application.NewService(&services.InstanceService{}),
			application.NewService(&services.ConfigService{}),
			application.NewService(&services.ModpackService{}),
			application.NewService(&services.BackupService{}),
			application.NewService(&services.JavaService{}),
			application.NewService(&services.ProgressService{}),
			application.NewService(&services.SettingsService{}),
			application.NewService(&services.ModsService{}),
			application.NewService(&services.UpdateService{}),
		},
		ShouldQuit:   quit.shouldQuit,
		PostShutdown: quit.afterShutdown,
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	quit.app = app
	go bridgeEvents(app)

	quit.window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Anvil",
		Width:            1200,
		Height:           780,
		BackgroundColour: application.NewRGB(10, 12, 17),
		URL:              "/",
	})
	quit.attach()

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// bridgeEvents forwards task progress from the core event bus to the
// frontend as Wails events.
func bridgeEvents(app *application.App) {
	if state.Events == nil {
		return
	}
	ch := state.Events.Subscribe(progress.Topic, 512)
	for ev := range ch {
		if p, ok := ev.Data.(progress.Event); ok {
			app.Event.Emit("anvil:progress", p)
		}
	}
}
