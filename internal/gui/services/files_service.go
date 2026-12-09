package services

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/loopthread/anvil/internal/state"
)

// FileService lets the web UI browse the server's filesystem when a native
// file picker is not available. It only lists directories; reads and writes of
// instance files go through ConfigService.
type FileService struct{}

// PathEntry is one file or directory in a listing.
type PathEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// PathListing is one directory listing plus useful starting points.
type PathListing struct {
	Path    string      `json:"path"`
	Parent  string      `json:"parent"`
	Entries []PathEntry `json:"entries"`
	Roots   []string    `json:"roots"`
}

// ListPath returns the contents of dir, defaulting to the user's home
// directory. Entries are sorted with directories first.
func (s *FileService) ListPath(dir string) (PathListing, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			dir = "."
		} else {
			dir = home
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return PathListing{}, err
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return PathListing{}, err
	}
	listing := PathListing{Path: abs}
	if parent := filepath.Dir(abs); parent != abs {
		listing.Parent = parent
	}
	for _, e := range entries {
		full := filepath.Join(abs, e.Name())
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		listing.Entries = append(listing.Entries, PathEntry{
			Name: e.Name(),
			Path: full,
			Dir:  info.IsDir(),
			Size: info.Size(),
		})
	}
	sort.Slice(listing.Entries, func(i, j int) bool {
		a, b := listing.Entries[i], listing.Entries[j]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return a.Name < b.Name
	})
	listing.Roots = webRoots()
	return listing, nil
}

// webRoots returns handy starting directories, deduplicated.
func webRoots() []string {
	var roots []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		roots = append(roots, p)
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(home)
	}
	if wd, err := os.Getwd(); err == nil {
		add(wd)
	}
	add(state.Paths.DataDir)
	return roots
}
