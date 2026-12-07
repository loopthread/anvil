//go:build !server

package main

import (
	"embed"
	"log"

	"codeberg.org/loopthread/anvil/internal/core/progress"
	"codeberg.org/loopthread/anvil/internal/gui/services"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func runGUI() {
	if err := state.Init(""); err != nil {
		log.Fatal(err)
	}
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
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	go bridgeEvents(app)

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Anvil",
		Width:            1200,
		Height:           780,
		BackgroundColour: application.NewRGB(10, 12, 17),
		URL:              "/",
	})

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
