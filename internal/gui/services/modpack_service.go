package services

import (
	"context"
	"fmt"

	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type ModpackService struct{}

func (s *ModpackService) Search(provider string, query, mc, loader string, limit int) ([]modpack.Project, error) {
	return state.Modpack.Search(context.Background(), modpack.ProviderKind(provider), modpack.SearchFilters{
		Query: query, MCVersion: mc, Loader: instance.LoaderKind(loader), Limit: limit,
	})
}

func (s *ModpackService) GetVersions(provider, projectID, mc, loader string) ([]modpack.Version, error) {
	return state.Modpack.GetVersions(context.Background(), modpack.ProviderKind(provider), projectID, mc, instance.LoaderKind(loader))
}

func (s *ModpackService) Install(provider, projectID, versionID, name string, port, memory int) (instance.Instance, error) {
	return state.Modpack.Install(context.Background(), modpack.ProviderKind(provider), projectID, versionID, name, port, memory)
}

func (s *ModpackService) Update(instanceID string) (modpack.Version, bool, error) {
	return state.Modpack.Update(context.Background(), instanceID)
}

func (s *ModpackService) Sync(instanceID string) error {
	return state.Modpack.Sync(context.Background(), instanceID)
}

func (s *ModpackService) Export(instanceID, out string) (string, error) {
	return state.Modpack.Export(context.Background(), instanceID, out)
}

// PickPrismInstance opens the folder picker for a Prism Launcher instance.
func (s *ModpackService) PickPrismInstance() (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("folder picker is not available")
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle("Choose a Prism Launcher instance").
		PromptForSingleSelection()
}

// InspectPrism summarises a Prism instance before importing it.
func (s *ModpackService) InspectPrism(dir string) (modpack.PrismInfo, error) {
	return state.Modpack.InspectPrism(dir)
}

// ImportPrism creates an instance from a Prism Launcher instance.
func (s *ModpackService) ImportPrism(dir, name string, port, memory int, skipClientOnly bool) (instance.Instance, modpack.ImportSummary, error) {
	return state.Modpack.ImportPrism(context.Background(), dir, name, port, memory, skipClientOnly)
}

// PickServerPack opens the file picker for a server pack zip.
func (s *ModpackService) PickServerPack() (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("file picker is not available")
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("Server packs (*.zip)", "*.zip").
		SetTitle("Choose a server pack zip").
		PromptForSingleSelection()
}

// InspectServerPack summarises a server pack before importing it.
func (s *ModpackService) InspectServerPack(path string) (modpack.ServerPackInfo, error) {
	return state.Modpack.InspectServerPack(path)
}

// ImportServerPack creates an instance from a server pack zip.
func (s *ModpackService) ImportServerPack(path, name string, port, memory int, mcVersion string, loader instance.LoaderKind, loaderVersion string) (instance.Instance, modpack.ImportSummary, error) {
	return state.Modpack.ImportServerPack(context.Background(), path, name, port, memory, mcVersion, loader, loaderVersion)
}
