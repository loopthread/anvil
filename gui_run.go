//go:build !server

package main

import (
	"embed"
	"log"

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
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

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
