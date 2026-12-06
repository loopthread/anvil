package services

import (
	"context"

	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/state"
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

func (s *ModpackService) Export(instanceID, format, out string) (string, error) {
	return state.Modpack.Export(context.Background(), instanceID, format, out)
}
