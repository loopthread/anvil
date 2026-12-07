package modpack

import "context"

// IdentifiedFile is the provider's view of a local mod jar, matched by hash.
type IdentifiedFile struct {
	ProjectID   string
	ProjectName string
	VersionID   string
	VersionName string
}

// FileIdentifier is implemented by providers that can recognise local mod
// files by their SHA1 hash (Modrinth does). Callers treat a missing
// implementation as "manually managed".
type FileIdentifier interface {
	IdentifyFiles(ctx context.Context, sha1s []string) (map[string]IdentifiedFile, error)
}

// ProjectNamer is implemented by providers that can resolve a project's
// display name.
type ProjectNamer interface {
	ProjectName(ctx context.Context, projectID string) (string, error)
}
