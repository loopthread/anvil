// Package serverfiles provides confined read/write access to an instance's
// server directory for the config file browser.
package serverfiles

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/safepath"
)

const (
	// MaxReadBytes caps how much of a file is sent to the editor.
	MaxReadBytes = 2 << 20
	// MaxWriteBytes caps how much the editor may write back.
	MaxWriteBytes = 1 << 20
)

// Entry is one directory entry below the server directory.
type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"isDir"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

// Content is a file read result. Binary files carry no text.
type Content struct {
	Path      string `json:"path"`
	Text      string `json:"text"`
	Binary    bool   `json:"binary"`
	Truncated bool   `json:"truncated"`
	Size      int64  `json:"size"`
}

// List returns the entries of a directory inside root. rel is a
// slash-separated path relative to root; "" lists root itself.
func List(root, rel string) ([]Entry, error) {
	target, err := resolve(root, rel)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	cleaned := cleanRel(rel)
	out := make([]Entry, 0, len(entries))
	for _, entry := range entries {
		// Symlinks are skipped: following them could leave the instance.
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{
			Name:    entry.Name(),
			Path:    path.Join(cleaned, entry.Name()),
			IsDir:   entry.IsDir(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// Read returns up to maxBytes of a file inside root.
func Read(root, rel string, maxBytes int64) (Content, error) {
	target, err := resolve(root, rel)
	if err != nil {
		return Content{}, err
	}
	info, err := os.Stat(target)
	if err != nil {
		return Content{}, err
	}
	if info.IsDir() {
		return Content{}, fmt.Errorf("%q is a directory", rel)
	}
	f, err := os.Open(target)
	if err != nil {
		return Content{}, err
	}
	defer f.Close()
	if maxBytes <= 0 {
		maxBytes = MaxReadBytes
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return Content{}, err
	}
	truncated := int64(len(data)) > maxBytes
	if truncated {
		data = data[:maxBytes]
	}
	content := Content{Path: cleanRel(rel), Size: info.Size(), Truncated: truncated}
	if bytes.IndexByte(data, 0) >= 0 {
		content.Binary = true
		return content, nil
	}
	content.Text = string(data)
	return content, nil
}

// Write replaces the contents of a text file inside root. The previous file
// is copied to backupDir, mirroring its relative path, before it is replaced.
func Write(root, rel, text, backupDir string) error {
	if int64(len(text)) > MaxWriteBytes {
		return fmt.Errorf("file is larger than %d bytes", MaxWriteBytes)
	}
	target, err := resolve(root, rel)
	if err != nil {
		return err
	}
	parent := filepath.Dir(target)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return fmt.Errorf("directory %q does not exist", filepath.Dir(cleanRel(rel)))
	}
	info, err := os.Stat(target)
	switch {
	case err == nil && info.IsDir():
		return fmt.Errorf("%q is a directory", rel)
	case err == nil:
		if backupDir != "" {
			backup, err := safepath.Join(backupDir, cleanRel(rel)+".bak")
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
				return err
			}
			old, err := os.ReadFile(target)
			if err != nil {
				return err
			}
			if err := os.WriteFile(backup, old, 0o644); err != nil {
				return err
			}
		}
	case !os.IsNotExist(err):
		return err
	}
	return writeFileAtomic(target, []byte(text), 0o644)
}

// cleanRel normalizes a UI-supplied relative path to slash form. It does not
// resolve ".."; resolve rejects paths that escape root.
func cleanRel(rel string) string {
	rel = filepath.ToSlash(strings.TrimSpace(rel))
	rel = strings.Trim(rel, "/")
	if rel == "." {
		return ""
	}
	return rel
}

// resolve maps rel into root and verifies, after following symlinks, that the
// result stays inside root.
func resolve(root, rel string) (string, error) {
	cleaned := cleanRel(rel)
	if cleaned == "" {
		return root, nil
	}
	target, err := safepath.Join(root, cleaned)
	if err != nil {
		return "", err
	}
	if err := ensureContained(root, target); err != nil {
		return "", err
	}
	return target, nil
}

func ensureContained(root, target string) error {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		// A file that does not exist yet: its parent must stay inside.
		parent, err := filepath.EvalSymlinks(filepath.Dir(target))
		if err != nil {
			return err
		}
		realTarget = filepath.Join(parent, filepath.Base(target))
	}
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("path %q escapes the instance directory", target)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
