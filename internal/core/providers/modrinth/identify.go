package modrinth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/modpack"
)

// identifiedVersion is the part of a Modrinth version the hash lookup uses.
type identifiedVersion struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	Name          string `json:"name"`
	VersionNumber string `json:"version_number"`
}

// IdentifyFiles matches local mod jars to Modrinth versions by SHA1. Results
// are cached by hash, so listing an instance twice does not query every file
// again.
func (p *Provider) IdentifyFiles(ctx context.Context, sha1s []string) (map[string]modpack.IdentifiedFile, error) {
	out := map[string]modpack.IdentifiedFile{}
	if len(sha1s) == 0 {
		return out, nil
	}
	p.idMu.Lock()
	if p.identified == nil {
		p.identified = map[string]modpack.IdentifiedFile{}
	}
	var missing []string
	seen := map[string]bool{}
	for _, h := range sha1s {
		if id, ok := p.identified[h]; ok {
			out[h] = id
			continue
		}
		if !seen[h] {
			seen[h] = true
			missing = append(missing, h)
		}
	}
	p.idMu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}

	body, err := json.Marshal(map[string]any{"hashes": missing, "algorithm": "sha1"})
	if err != nil {
		return out, err
	}
	req, err := httpx.NewRequest(ctx, http.MethodPost, p.apiBase()+"/version_files", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.api().Do(req)
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return out, fmt.Errorf("modrinth hash lookup status %d", resp.StatusCode)
	}
	var versions map[string]identifiedVersion
	err = json.NewDecoder(resp.Body).Decode(&versions)
	resp.Body.Close()
	if err != nil {
		return out, err
	}
	if len(versions) == 0 {
		return out, nil
	}

	titles := p.projectTitles(ctx, versions)
	for hash, v := range versions {
		id := modpack.IdentifiedFile{
			ProjectID:   v.ProjectID,
			ProjectName: titles[v.ProjectID],
			VersionID:   v.ID,
			VersionName: v.VersionNumber,
		}
		out[hash] = id
		p.idMu.Lock()
		p.identified[hash] = id
		p.idMu.Unlock()
	}
	return out, nil
}

// projectTitles resolves the display title of every distinct project in a
// hash lookup. It is best effort: without titles the files are still
// identified by project id.
func (p *Provider) projectTitles(ctx context.Context, versions map[string]identifiedVersion) map[string]string {
	seen := map[string]bool{}
	var ids []string
	for _, v := range versions {
		if v.ProjectID != "" && !seen[v.ProjectID] {
			seen[v.ProjectID] = true
			ids = append(ids, v.ProjectID)
		}
	}
	titles := map[string]string{}
	if len(ids) == 0 {
		return titles
	}
	idsJSON, err := json.Marshal(ids)
	if err != nil {
		return titles
	}
	var projects []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := p.get(ctx, p.apiBase()+"/projects?ids="+url.QueryEscape(string(idsJSON)), &projects); err != nil {
		return titles
	}
	for _, pr := range projects {
		titles[pr.ID] = pr.Title
	}
	return titles
}

// ProjectName returns a Modrinth project's display title.
func (p *Provider) ProjectName(ctx context.Context, projectID string) (string, error) {
	var project struct {
		Title string `json:"title"`
	}
	if err := p.get(ctx, p.apiBase()+"/project/"+url.PathEscape(projectID), &project); err != nil {
		return "", err
	}
	return project.Title, nil
}
