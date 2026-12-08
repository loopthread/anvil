package modrinth

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/loopthread/anvil/internal/core/download"
	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/modpack"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/safepath"
)

// DefaultBaseURL is Modrinth's API root. Tests point a Provider elsewhere.
const DefaultBaseURL = "https://api.modrinth.com/v2"

// Provider implements modpack.Provider for Modrinth.
type Provider struct {
	baseURL string
	client  *http.Client

	idMu       sync.Mutex
	identified map[string]modpack.IdentifiedFile
}

func New() *Provider { return &Provider{} }

func (p *Provider) ID() modpack.ProviderKind { return modpack.ProviderModrinth }

func (p *Provider) apiBase() string {
	if p.baseURL != "" {
		return strings.TrimSuffix(p.baseURL, "/")
	}
	return DefaultBaseURL
}

func (p *Provider) api() *http.Client {
	if p.client != nil {
		return p.client
	}
	return httpx.API
}

func (p *Provider) download() *http.Client {
	if p.client != nil {
		return p.client
	}
	return httpx.Download
}

// get performs a GET request against the Modrinth API and decodes the JSON
// response into out.
func (p *Provider) get(ctx context.Context, endpoint string, out any) error {
	req, err := httpx.NewRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := p.api().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("modrinth request failed: status %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (p *Provider) Search(ctx context.Context, f modpack.SearchFilters) ([]modpack.Project, error) {
	facets := [][]string{{"project_type:modpack"}}
	if f.MCVersion != "" {
		facets = append(facets, []string{"versions:" + f.MCVersion})
	}
	if f.Loader != "" {
		facets = append(facets, []string{"categories:" + string(f.Loader)})
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100 // Modrinth's maximum page size
	}
	facetsJSON, err := json.Marshal(facets)
	if err != nil {
		return nil, err
	}
	params := url.Values{}
	params.Set("query", f.Query)
	params.Set("facets", string(facetsJSON))
	params.Set("limit", strconv.Itoa(limit))
	var result struct {
		Hits []struct {
			ProjectID   string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Downloads   int    `json:"downloads"`
		} `json:"hits"`
	}
	if err := p.get(ctx, p.apiBase()+"/search?"+params.Encode(), &result); err != nil {
		return nil, err
	}
	out := make([]modpack.Project, 0, len(result.Hits))
	for _, h := range result.Hits {
		out = append(out, modpack.Project{
			ID:          h.ProjectID,
			Provider:    modpack.ProviderModrinth,
			Slug:        h.Slug,
			Name:        h.Title,
			Description: h.Description,
			Downloads:   h.Downloads,
		})
	}
	return out, nil
}

func (p *Provider) GetVersions(ctx context.Context, projectID, mcVersion string, loader instance.LoaderKind) ([]modpack.Version, error) {
	q := url.Values{}
	if mcVersion != "" {
		mc, _ := json.Marshal([]string{mcVersion})
		q.Set("game_versions", string(mc))
	}
	if loader != "" {
		ld, _ := json.Marshal([]string{string(loader)})
		q.Set("loaders", string(ld))
	}
	endpoint := p.apiBase() + "/project/" + url.PathEscape(projectID) + "/version"
	if len(q) > 0 {
		endpoint += "?" + q.Encode()
	}
	var vers []struct {
		ID           string   `json:"id"`
		Name         string   `json:"name"`
		Version      string   `json:"version_number"`
		GameVersions []string `json:"game_versions"`
		Loaders      []string `json:"loaders"`
		Files        []struct {
			URL      string `json:"url"`
			Filename string `json:"filename"`
			Primary  bool   `json:"primary"`
			Hashes   struct {
				SHA1   string `json:"sha1"`
				SHA512 string `json:"sha512"`
			} `json:"hashes"`
			Size int64 `json:"size"`
		} `json:"files"`
	}
	if err := p.get(ctx, endpoint, &vers); err != nil {
		return nil, err
	}
	out := make([]modpack.Version, 0, len(vers))
	for _, v := range vers {
		mc := pickString(v.GameVersions, mcVersion)
		ldr := instance.LoaderKind(pickString(v.Loaders, string(loader)))
		if ldr == "" {
			ldr = instance.LoaderVanilla
		}
		var file struct {
			URL      string `json:"url"`
			Filename string `json:"filename"`
			Primary  bool   `json:"primary"`
			Hashes   struct {
				SHA1   string `json:"sha1"`
				SHA512 string `json:"sha512"`
			} `json:"hashes"`
			Size int64 `json:"size"`
		}
		found := false
		for _, f := range v.Files {
			if f.Primary {
				file = f
				found = true
				break
			}
		}
		if !found && len(v.Files) > 0 {
			file = v.Files[0]
		}
		out = append(out, modpack.Version{
			ID:          v.ID,
			ProjectID:   projectID,
			Name:        v.Name,
			Version:     v.Version,
			MCVersion:   mc,
			Loader:      ldr,
			FileName:    file.Filename,
			DownloadURL: file.URL,
			SHA1:        file.Hashes.SHA1,
			SHA512:      file.Hashes.SHA512,
			Size:        file.Size,
		})
	}
	return out, nil
}

// pickString returns want when it is part of values, and the first value
// otherwise. The Modrinth API may list several supported versions/loaders per
// release; the requested one is the most accurate description.
func pickString(values []string, want string) string {
	for _, v := range values {
		if v == want {
			return v
		}
	}
	if len(values) > 0 {
		return values[0]
	}
	return ""
}

// indexFile is one entry of modrinth.index.json's files array.
type indexFile struct {
	Path   string            `json:"path"`
	Hashes map[string]string `json:"hashes"`
	Env    map[string]string `json:"env"`
	URLs   []string          `json:"downloads"`
	Size   int64             `json:"fileSize"`
}

type modrinthIndex struct {
	Dependencies map[string]string `json:"dependencies"`
	Files        []indexFile       `json:"files"`
}

// Install downloads a Modrinth modpack archive and applies it to serverDir:
// server-side files from the index (skipping client-only ones), then the
// overrides and server-overrides directories.
func (p *Provider) Install(ctx context.Context, serverDir string, v modpack.Version, task *progress.Task) error {
	tmp, err := os.CreateTemp("", "anvil-modpack-*.mrpack")
	if err != nil {
		return err
	}
	cacheFile := tmp.Name()
	_ = tmp.Close()
	_ = os.Remove(cacheFile)
	defer os.Remove(cacheFile)

	task.Stage("Downloading modpack archive")
	algo, want := "sha512", v.SHA512
	if want == "" {
		algo, want = "sha1", v.SHA1
	}
	if err := download.ToFileVerified(ctx, p.download(), v.DownloadURL, cacheFile, nil, task, algo, want); err != nil {
		return err
	}

	r, err := zip.OpenReader(cacheFile)
	if err != nil {
		return err
	}
	defer r.Close()

	index, err := readIndex(r)
	if err != nil {
		return err
	}

	for i, mf := range index.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if mf.Env["server"] == "unsupported" {
			continue // client-only file
		}
		if len(mf.URLs) == 0 {
			continue
		}
		dest, err := safepath.Join(serverDir, mf.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		task.Steps(i+1, len(index.Files))
		task.Stage("Downloading " + path.Base(mf.Path))
		algo, want := "sha512", mf.Hashes["sha512"]
		if want == "" {
			algo, want = "sha1", mf.Hashes["sha1"]
		}
		if err := download.ToFileVerified(ctx, p.download(), mf.URLs[0], dest, nil, task, algo, want); err != nil {
			return err
		}
	}

	// overrides applies to both sides; server-overrides wins over it.
	for _, prefix := range []string{"overrides/", "server-overrides/"} {
		if err := extractZipDir(ctx, r, prefix, serverDir, task); err != nil {
			return err
		}
	}
	return nil
}

func readIndex(r *zip.ReadCloser) (modrinthIndex, error) {
	for _, f := range r.File {
		if f.Name != "modrinth.index.json" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return modrinthIndex{}, err
		}
		var index modrinthIndex
		err = json.NewDecoder(rc).Decode(&index)
		rc.Close()
		if err != nil {
			return modrinthIndex{}, fmt.Errorf("parse modrinth.index.json: %w", err)
		}
		return index, nil
	}
	return modrinthIndex{}, fmt.Errorf("modrinth.index.json missing")
}

func extractZipDir(ctx context.Context, r *zip.ReadCloser, prefix, destDir string, task *progress.Task) error {
	var files []*zip.File
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, prefix) && !strings.HasSuffix(f.Name, "/") {
			files = append(files, f)
		}
	}
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := strings.TrimPrefix(f.Name, prefix)
		if rel == "" {
			continue
		}
		dest, err := safepath.Join(destDir, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		task.Steps(i+1, len(files))
		task.Stage("Extracting " + path.Base(rel))
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(task.Writer(out), rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Provider) CheckUpdate(ctx context.Context, inst instance.Instance) (modpack.Version, bool, error) {
	if inst.ModpackID == "" {
		return modpack.Version{}, false, fmt.Errorf("no modpack")
	}
	versions, err := p.GetVersions(ctx, inst.ModpackID, inst.MCVersion, inst.Loader)
	if err != nil {
		return modpack.Version{}, false, err
	}
	if len(versions) == 0 {
		return modpack.Version{}, false, nil
	}
	latest := versions[0]
	if latest.ID != inst.ModpackVersion {
		return latest, true, nil
	}
	return latest, false, nil
}
