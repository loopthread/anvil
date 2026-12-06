package modpack

import (
	"context"

	"codeberg.org/loopthread/anvil/internal/core/instance"
)

type ProviderKind string

const (
	ProviderModrinth   ProviderKind = "modrinth"
	ProviderCurseForge ProviderKind = "curseforge"
)

type SearchFilters struct {
	Query     string
	MCVersion string
	Loader    instance.LoaderKind
	Limit     int
}

type Project struct {
	ID          string
	Provider    ProviderKind
	Slug        string
	Name        string
	Description string
	Downloads   int
}

type Version struct {
	ID          string
	ProjectID   string
	Name        string
	Version     string
	MCVersion   string
	Loader      instance.LoaderKind
	LoaderVer   string
	FileName    string
	DownloadURL string
	SHA1        string
	SHA512      string
	Size        int64
}

type InstalledMod struct {
	InstanceID string
	Provider   ProviderKind
	ProjectID  string
	FileID     string
	FileName   string
	SHA1       string
	SHA512     string
	Size       int64
}

type Provider interface {
	ID() ProviderKind
	Search(ctx context.Context, f SearchFilters) ([]Project, error)
	GetProject(ctx context.Context, id string) (Project, error)
	GetVersions(ctx context.Context, projectID, mcVersion string, loader instance.LoaderKind) ([]Version, error)
	Install(ctx context.Context, serverDir string, v Version, progress func(string)) error
	CheckUpdate(ctx context.Context, inst instance.Instance) (Version, bool, error)
}
