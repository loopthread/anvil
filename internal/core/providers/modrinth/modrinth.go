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
	"path/filepath"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/download"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/core/progress"
	"codeberg.org/loopthread/anvil/internal/core/safepath"
)

type Provider struct{}

func New() *Provider { return &Provider{} }

func (p *Provider) ID() modpack.ProviderKind { return modpack.ProviderModrinth }

func (p *Provider) Search(ctx context.Context, f modpack.SearchFilters) ([]modpack.Project, error) {
	q := f.Query
	facets := [][]string{{"project_type:modpack"}}
	if f.MCVersion != "" {
		facets = append(facets, []string{"versions:" + f.MCVersion})
	}
	if f.Loader != "" {
		facets = append(facets, []string{"categories:" + string(f.Loader)})
	}
	limit := f.Limit
	if limit == 0 {
		limit = 20
	}
	url := fmt.Sprintf("https://api.modrinth.com/v2/search?query=%s&facets=%s&limit=%d", urlEncode(q), urlEncodeJSON(facets), limit)
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("modrinth search status %d", resp.StatusCode)
	}
	var result struct {
		Hits []struct {
			ProjectID   string `json:"project_id"`
			Slug        string `json:"slug"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Downloads   int    `json:"downloads"`
		} `json:"hits"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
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
		q.Set("game_versions", `["`+mcVersion+`"]`)
	}
	if loader != "" {
		q.Set("loaders", `["`+string(loader)+`"]`)
	}
	url := "https://api.modrinth.com/v2/project/" + projectID + "/version"
	if len(q) > 0 {
		url += "?" + q.Encode()
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("modrinth versions status %d", resp.StatusCode)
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
	if err := json.NewDecoder(resp.Body).Decode(&vers); err != nil {
		return nil, err
	}
	out := []modpack.Version{}
	for _, v := range vers {
		mc := ""
		if len(v.GameVersions) > 0 {
			mc = v.GameVersions[0]
		}
		ldr := instance.LoaderVanilla
		if len(v.Loaders) > 0 {
			ldr = instance.LoaderKind(v.Loaders[0])
		}
		// pick primary file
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

func (p *Provider) Install(ctx context.Context, serverDir string, v modpack.Version, task *progress.Task) error {
	// download .mrpack
	cacheFile := filepath.Join(serverDir, ".modpack_download.mrpack")
	task.Stage("Downloading modpack archive")
	if err := download.ToFile(ctx, nil, v.DownloadURL, cacheFile, nil, task); err != nil {
		return err
	}
	defer os.Remove(cacheFile)

	// open zip
	r, err := zip.OpenReader(cacheFile)
	if err != nil {
		return err
	}
	defer r.Close()

	// read modrinth.index.json
	var index struct {
		Dependencies map[string]string `json:"dependencies"`
		Files        []struct {
			Path   string            `json:"path"`
			Hashes map[string]string `json:"hashes"`
			Env    map[string]string `json:"env"`
			URLs   []string          `json:"downloads"`
			Size   int64             `json:"fileSize"`
		} `json:"files"`
	}
	found := false
	for _, f := range r.File {
		if f.Name == "modrinth.index.json" {
			rc, _ := f.Open()
			json.NewDecoder(rc).Decode(&index)
			rc.Close()
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("modrinth.index.json missing")
	}

	// install mods
	for i, mf := range index.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		dest, err := safepath.Join(serverDir, mf.Path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		// find download url
		url := ""
		if len(mf.URLs) > 0 {
			url = mf.URLs[0]
		}
		if url == "" {
			// skip
			continue
		}
		task.Steps(i+1, len(index.Files))
		task.Stage("Downloading " + filepath.Base(mf.Path))
		if err := download.ToFile(ctx, nil, url, dest, nil, task); err != nil {
			return err
		}
	}

	// extract overrides
	var overrides []*zip.File
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "overrides/") && !strings.HasSuffix(f.Name, "/") {
			overrides = append(overrides, f)
		}
	}
	for i, f := range overrides {
		if err := ctx.Err(); err != nil {
			return err
		}
		rel := strings.TrimPrefix(f.Name, "overrides/")
		if rel == "" {
			continue
		}
		dest, err := safepath.Join(serverDir, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		task.Steps(i+1, len(overrides))
		task.Stage("Extracting overrides")
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(dest)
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

// helpers
func urlEncode(s string) string {
	return url.QueryEscape(s)
}

func urlEncodeJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	return url.QueryEscape(string(b))
}

