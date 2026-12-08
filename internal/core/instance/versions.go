package instance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/loopthread/anvil/internal/core/httpx"
)

// versionManifestURL is Mojang's version manifest. It is a variable so tests
// can point it at a local server.
var versionManifestURL = "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json"

// MCVersion is a Minecraft version listed in Mojang's version manifest.
type MCVersion struct {
	ID          string
	Type        string
	ReleaseTime time.Time
}

type manifestVersion struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	URL         string    `json:"url"`
	ReleaseTime time.Time `json:"releaseTime"`
}

// fetchVersionManifest returns Mojang's version manifest, newest first.
func fetchVersionManifest(ctx context.Context) ([]manifestVersion, error) {
	req, err := httpx.NewRequest(ctx, http.MethodGet, versionManifestURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mojang version manifest status %d", resp.StatusCode)
	}
	var manifest struct {
		Versions []manifestVersion `json:"versions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&manifest); err != nil {
		return nil, err
	}
	return manifest.Versions, nil
}

// ListMCVersions returns the Minecraft versions published by Mojang, newest first.
func ListMCVersions(ctx context.Context) ([]MCVersion, error) {
	entries, err := fetchVersionManifest(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MCVersion, 0, len(entries))
	for _, v := range entries {
		out = append(out, MCVersion{ID: v.ID, Type: v.Type, ReleaseTime: v.ReleaseTime})
	}
	return out, nil
}

// ResolveRequiredJava returns the Java major for a Minecraft version,
// preferring Mojang's metadata and falling back to RequiredJava.
func ResolveRequiredJava(ctx context.Context, mcVersion string) int {
	if major, ok := ResolveJavaMajor(ctx, mcVersion); ok {
		return major
	}
	return RequiredJava(mcVersion)
}

// ResolveJavaMajor asks Mojang which Java major version a Minecraft version
// needs. The second result is false when the version or its metadata is
// unavailable, so callers can fall back to RequiredJava.
func ResolveJavaMajor(ctx context.Context, mcVersion string) (int, bool) {
	entries, err := fetchVersionManifest(ctx)
	if err != nil {
		return 0, false
	}
	var versionURL string
	for _, v := range entries {
		if v.ID == mcVersion {
			versionURL = v.URL
			break
		}
	}
	if versionURL == "" {
		return 0, false
	}
	req, err := httpx.NewRequest(ctx, http.MethodGet, versionURL, nil)
	if err != nil {
		return 0, false
	}
	resp, err := httpx.API.Do(req)
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var meta struct {
		JavaVersion struct {
			MajorVersion int `json:"majorVersion"`
		} `json:"javaVersion"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return 0, false
	}
	if meta.JavaVersion.MajorVersion <= 0 {
		return 0, false
	}
	return meta.JavaVersion.MajorVersion, true
}
