package modrinth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"codeberg.org/loopthread/anvil/internal/core/modpack"
)

// IdentifyFiles matches local mod jars to Modrinth versions by SHA1.
func (p *Provider) IdentifyFiles(ctx context.Context, sha1s []string) (map[string]modpack.IdentifiedFile, error) {
	out := map[string]modpack.IdentifiedFile{}
	if len(sha1s) == 0 {
		return out, nil
	}
	body, _ := json.Marshal(map[string]any{"hashes": sha1s, "algorithm": "sha1"})
	req, _ := http.NewRequestWithContext(ctx, "POST", "https://api.modrinth.com/v2/version_files", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("modrinth hash lookup status %d", resp.StatusCode)
	}
	var versions map[string]struct {
		ID            string `json:"id"`
		ProjectID     string `json:"project_id"`
		Name          string `json:"name"`
		VersionNumber string `json:"version_number"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&versions); err != nil {
		return out, err
	}
	if len(versions) == 0 {
		return out, nil
	}

	seen := map[string]bool{}
	var ids []string
	for _, v := range versions {
		if v.ProjectID != "" && !seen[v.ProjectID] {
			seen[v.ProjectID] = true
			ids = append(ids, v.ProjectID)
		}
	}
	titles := map[string]string{}
	if len(ids) > 0 {
		idsJSON, _ := json.Marshal(ids)
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.modrinth.com/v2/projects?ids="+url.QueryEscape(string(idsJSON)), nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var projects []struct {
					ID    string `json:"id"`
					Title string `json:"title"`
				}
				if json.NewDecoder(resp.Body).Decode(&projects) == nil {
					for _, pr := range projects {
						titles[pr.ID] = pr.Title
					}
				}
			}
		}
	}

	for hash, v := range versions {
		out[hash] = modpack.IdentifiedFile{
			ProjectID:   v.ProjectID,
			ProjectName: titles[v.ProjectID],
			VersionID:   v.ID,
			VersionName: v.VersionNumber,
		}
	}
	return out, nil
}

// ProjectName returns a Modrinth project's display title.
func (p *Provider) ProjectName(ctx context.Context, projectID string) (string, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.modrinth.com/v2/project/"+projectID, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("modrinth project status %d", resp.StatusCode)
	}
	var project struct {
		Title string `json:"title"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&project); err != nil {
		return "", err
	}
	return project.Title, nil
}
