//go:build !server

package main

import (
	"embed"
	"log"

	"codeberg.org/loopthread/anvil/internal/gui/services"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func runGUI() {
	app := application.New(application.Options{
		Name:        "anvil",
		Description: "Minecraft server manager",
		Services: []application.Service{
			application.NewService(&services.InstanceService{}),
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
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
