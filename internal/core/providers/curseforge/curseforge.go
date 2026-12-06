package curseforge

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
)

type Provider struct {
	Events *events.Bus
	APIKey string
}

func New(ev *events.Bus, apiKey string) *Provider { return &Provider{Events: ev, APIKey: apiKey} }

func (p *Provider) ID() modpack.ProviderKind { return modpack.ProviderCurseForge }

func (p *Provider) headers(req *http.Request) {
	req.Header.Set("x-api-key", p.APIKey)
	req.Header.Set("Accept", "application/json")
}

func (p *Provider) Search(ctx context.Context, f modpack.SearchFilters) ([]modpack.Project, error) {
	url := fmt.Sprintf("https://api.curseforge.com/v1/mods/search?gameId=432&classId=4471&searchFilter=%s&pageSize=20", urlEncode(f.Query))
	if f.MCVersion != "" {
		url += "&gameVersion=" + urlEncode(f.MCVersion)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	p.headers(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("curseforge search status %d", resp.StatusCode)
	}
	var result struct {
		Data []struct {
			ID            int    `json:"id"`
			Name          string `json:"name"`
			Summary       string `json:"summary"`
			DownloadCount int    `json:"downloadCount"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	out := make([]modpack.Project, 0, len(result.Data))
	for _, d := range result.Data {
		out = append(out, modpack.Project{
			ID:          fmt.Sprintf("%d", d.ID),
			Provider:    modpack.ProviderCurseForge,
			Name:        d.Name,
			Description: d.Summary,
			Downloads:   d.DownloadCount,
		})
	}
	return out, nil
}

func (p *Provider) GetProject(ctx context.Context, id string) (modpack.Project, error) {
	url := "https://api.curseforge.com/v1/mods/" + id
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	p.headers(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return modpack.Project{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return modpack.Project{}, fmt.Errorf("curseforge project status %d", resp.StatusCode)
	}
	var result struct {
		Data struct {
			ID            int    `json:"id"`
			Name          string `json:"name"`
			Summary       string `json:"summary"`
			DownloadCount int    `json:"downloadCount"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return modpack.Project{}, err
	}
	return modpack.Project{
		ID:          fmt.Sprintf("%d", result.Data.ID),
		Provider:    modpack.ProviderCurseForge,
		Name:        result.Data.Name,
		Description: result.Data.Summary,
		Downloads:   result.Data.DownloadCount,
	}, nil
}

func (p *Provider) GetVersions(ctx context.Context, projectID, mcVersion string, loader instance.LoaderKind) ([]modpack.Version, error) {
	url := "https://api.curseforge.com/v1/mods/" + projectID + "/files"
	if mcVersion != "" {
		url += "?gameVersion=" + urlEncode(mcVersion)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	p.headers(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("curseforge files status %d", resp.StatusCode)
	}
	var result struct {
		Data []struct {
			ID          int    `json:"id"`
			DisplayName string `json:"displayName"`
			FileName    string `json:"fileName"`
			DownloadURL string `json:"downloadUrl"`
			FileLength  int64  `json:"fileLength"`
			Hashes      []struct {
				Value string `json:"value"`
				Algo  int    `json:"algo"`
			} `json:"hashes"`
			GameVersions []string `json:"gameVersions"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, err
	}
	out := []modpack.Version{}
	for _, f := range result.Data {
		mc := mcVersion
		if mc == "" && len(f.GameVersions) > 0 {
			mc = f.GameVersions[0]
		}
		sha1 := ""
		for _, h := range f.Hashes {
			if h.Algo == 1 {
				sha1 = h.Value
			}
		}
		dlURL := f.DownloadURL
		if dlURL == "" {
			// fetch download url
			dlURL, _ = p.downloadURL(projectID, fmt.Sprintf("%d", f.ID))
		}
		out = append(out, modpack.Version{
			ID:          fmt.Sprintf("%d", f.ID),
			ProjectID:   projectID,
			Name:        f.DisplayName,
			Version:     f.DisplayName,
			MCVersion:   mc,
			Loader:      loader,
			FileName:    f.FileName,
			DownloadURL: dlURL,
			SHA1:        sha1,
			Size:        f.FileLength,
		})
	}
	return out, nil
}

func (p *Provider) downloadURL(modID, fileID string) (string, error) {
	url := "https://api.curseforge.com/v1/mods/" + modID + "/files/" + fileID + "/download-url"
	req, _ := http.NewRequest("GET", url, nil)
	p.headers(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	var result struct {
		Data string `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", err
	}
	return result.Data, nil
}

func (p *Provider) Install(ctx context.Context, serverDir string, v modpack.Version, progress func(string)) error {
	// v.DownloadURL should point to modpack zip
	if v.DownloadURL == "" {
		u, err := p.downloadURL(v.ProjectID, v.ID)
		if err != nil {
			return err
		}
		v.DownloadURL = u
	}
	cacheFile := filepath.Join(serverDir, ".modpack_download.zip")
	if err := downloadFile(ctx, v.DownloadURL, cacheFile, p.Events); err != nil {
		return err
	}
	defer os.Remove(cacheFile)

	r, err := zip.OpenReader(cacheFile)
	if err != nil {
		return err
	}
	defer r.Close()

	// read manifest.json
	var manifest struct {
		Minecraft struct {
			Version    string `json:"version"`
			ModLoaders []struct {
				ID      string `json:"id"`
				Primary bool   `json:"primary"`
			} `json:"modLoaders"`
		} `json:"minecraft"`
		ManifestType    string `json:"manifestType"`
		ManifestVersion int    `json:"manifestVersion"`
		Name            string `json:"name"`
		Files           []struct {
			ProjectID int  `json:"projectID"`
			FileID    int  `json:"fileID"`
			Required  bool `json:"required"`
		} `json:"files"`
		Overrides string `json:"overrides"`
	}
	found := false
	for _, f := range r.File {
		if f.Name == "manifest.json" {
			rc, _ := f.Open()
			json.NewDecoder(rc).Decode(&manifest)
			rc.Close()
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("manifest.json missing")
	}

	// download mods
	for _, mf := range manifest.Files {
		if !mf.Required {
			continue
		}
		if progress != nil {
			progress(fmt.Sprintf("Downloading mod %d/%d", mf.ProjectID, mf.FileID))
		}
		// get file info
		url := fmt.Sprintf("https://api.curseforge.com/v1/mods/%d/files/%d", mf.ProjectID, mf.FileID)
		req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
		p.headers(req)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		var fileRes struct {
			Data struct {
				FileName    string `json:"fileName"`
				DownloadURL string `json:"downloadUrl"`
			} `json:"data"`
		}
		json.NewDecoder(resp.Body).Decode(&fileRes)
		resp.Body.Close()
		dlURL := fileRes.Data.DownloadURL
		if dlURL == "" {
			dlURL, _ = p.downloadURL(fmt.Sprintf("%d", mf.ProjectID), fmt.Sprintf("%d", mf.FileID))
		}
		dest := filepath.Join(serverDir, "mods", fileRes.Data.FileName)
		os.MkdirAll(filepath.Dir(dest), 0o755)
		if err := downloadFile(ctx, dlURL, dest, p.Events); err != nil {
			return err
		}
	}

	// overrides
	overrideDir := "overrides"
	if manifest.Overrides != "" {
		overrideDir = manifest.Overrides
	}
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, overrideDir+"/") {
			rel := strings.TrimPrefix(f.Name, overrideDir+"/")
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
	// CurseForge modpack update detection not implemented fully; return false
	return modpack.Version{}, false, nil
}

func urlEncode(s string) string {
	r := strings.NewReplacer(" ", "%20")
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
