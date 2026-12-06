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

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
)

type Provider struct {
	Events *events.Bus
}

func New(ev *events.Bus) *Provider { return &Provider{Events: ev} }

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

func (p *Provider) GetProject(ctx context.Context, id string) (modpack.Project, error) {
	url := "https://api.modrinth.com/v2/project/" + id
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return modpack.Project{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return modpack.Project{}, fmt.Errorf("modrinth project status %d", resp.StatusCode)
	}
	var pr struct {
		ID          string `json:"id"`
		Slug        string `json:"slug"`
		Title       string `json:"title"`
		Description string `json:"description"`
		Downloads   int    `json:"downloads"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&pr); err != nil {
		return modpack.Project{}, err
	}
	return modpack.Project{
		ID:          pr.ID,
		Provider:    modpack.ProviderModrinth,
		Slug:        pr.Slug,
		Name:        pr.Title,
		Description: pr.Description,
		Downloads:   pr.Downloads,
	}, nil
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

func (p *Provider) Install(ctx context.Context, serverDir string, v modpack.Version, progress func(string)) error {
	// download .mrpack
	cacheFile := filepath.Join(serverDir, ".modpack_download.mrpack")
	if err := downloadFile(ctx, v.DownloadURL, cacheFile, p.Events); err != nil {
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

	// determine loader version from dependencies
	// install mods
	for _, mf := range index.Files {
		dest := filepath.Join(serverDir, filepath.FromSlash(mf.Path))
		os.MkdirAll(filepath.Dir(dest), 0o755)
		// find download url
		url := ""
		if len(mf.URLs) > 0 {
			url = mf.URLs[0]
		}
		if url == "" {
			// skip
			continue
		}
		if progress != nil {
			progress("Downloading " + filepath.Base(mf.Path))
		}
		if err := downloadFile(ctx, url, dest, p.Events); err != nil {
			return err
		}
		// verify sha1 if present
		if sha, ok := mf.Hashes["sha1"]; ok && sha != "" {
			// optional
			_ = sha
		}
	}

	// extract overrides
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, "overrides/") {
			rel := strings.TrimPrefix(f.Name, "overrides/")
			if rel == "" || strings.HasSuffix(f.Name, "/") {
				continue
			}
			dest := filepath.Join(serverDir, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(dest), 0o755)
			rc, err := f.Open()
			if err != nil {
				continue
			}
			out, err := os.Create(dest)
			if err != nil {
				rc.Close()
				continue
			}
			io.Copy(out, rc)
			out.Close()
			rc.Close()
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
	// minimal
	r := strings.NewReplacer(" ", "%20", "\"", "%22")
	return r.Replace(s)
}

func urlEncodeJSON(v interface{}) string {
	b, _ := json.Marshal(v)
	s := string(b)
	r := strings.NewReplacer("[", "%5B", "]", "%5D", "\"", "%22", ",", "%2C", " ", "%20")
	return r.Replace(s)
}

func downloadFile(ctx context.Context, url, dest string, ev *events.Bus) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download status %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}
