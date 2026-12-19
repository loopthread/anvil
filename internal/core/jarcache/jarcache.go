// Package jarcache stores downloaded server jars and installers so a second
// instance of the same version does not download them again.
//
// Objects are content-addressed: a jar is stored under its SHA-256 and a small
// per-key file records which object a source resolved to. The stored bytes are
// re-verified before every reuse, so a damaged or tampered cache entry costs a
// download rather than producing a broken server. A size budget is enforced
// after each store, evicting the least recently used objects.
package jarcache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/fsutil"
)

// staleTempTTL bounds leftovers of a download interrupted by a crash.
const staleTempTTL = time.Hour

// Cache is a content-addressed jar cache with a size budget.
type Cache struct {
	dir      string
	maxBytes func() int64
}

// New creates a cache rooted at dir. maxBytes is consulted on every store so a
// changed setting applies without restarting; it may be nil (no pruning).
func New(dir string, maxBytes func() int64) *Cache {
	return &Cache{dir: dir, maxBytes: maxBytes}
}

// Dir returns the cache root, for display and tests.
func (c *Cache) Dir() string {
	if c == nil {
		return ""
	}
	return c.dir
}

func (c *Cache) objectsDir() string { return filepath.Join(c.dir, "objects") }
func (c *Cache) keysDir() string    { return filepath.Join(c.dir, "keys") }
func (c *Cache) keyPath(key string) string {
	return filepath.Join(c.keysDir(), key+".json")
}

func (c *Cache) limit() int64 {
	if c == nil || c.maxBytes == nil {
		return 0
	}
	return c.maxBytes()
}

type entry struct {
	SHA256   string    `json:"sha256"`
	Size     int64     `json:"size"`
	StoredAt time.Time `json:"storedAt"`
}

// CopyInto writes the jar for key to dest, downloading it with download only
// when the cache has no verified copy. Callers own dest; cache objects are
// never handed out for writing.
func (c *Cache) CopyInto(key, dest string, download func(dest string) error) error {
	path, stored, err := c.fetch(key, download)
	if err != nil {
		return err
	}
	if stored {
		// Enforce the budget after copying, not inside fetch: pruning first
		// could evict the object that is about to be installed (for example
		// when it alone is larger than the cache budget).
		defer c.prune()
	}
	return fsutil.CopyFile(path, dest)
}

// fetch returns a path to a verified copy of the jar for key, downloading and
// storing it when necessary. stored reports whether the returned path is a
// freshly downloaded object that has not been pruned yet.
func (c *Cache) fetch(key string, download func(dest string) error) (path string, stored bool, err error) {
	if c == nil || c.dir == "" {
		return "", false, fmt.Errorf("jar cache is not configured")
	}
	name := keyName(key)
	if path, ok := c.lookup(name); ok {
		return path, false, nil
	}
	if err := os.MkdirAll(c.objectsDir(), 0o700); err != nil {
		return "", false, err
	}
	if err := os.MkdirAll(c.keysDir(), 0o700); err != nil {
		return "", false, err
	}
	// Download beside the objects so the final move is a rename.
	tmp, err := os.CreateTemp(c.dir, ".download-*")
	if err != nil {
		return "", false, err
	}
	tmpPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tmpPath)
	if err := download(tmpPath); err != nil {
		return "", false, err
	}
	sum, size, err := hashFile(tmpPath)
	if err != nil {
		return "", false, err
	}
	object := filepath.Join(c.objectsDir(), sum)
	if err := os.Rename(tmpPath, object); err != nil {
		return "", false, err
	}
	// A failure to record the key only costs a re-download next time, so the
	// freshly downloaded jar is still worth using for this install.
	_ = writeEntry(c.keyPath(name), entry{
		SHA256:   sum,
		Size:     size,
		StoredAt: time.Now().UTC(),
	})
	return object, true, nil
}

// lookup returns the stored object for a key when it still matches its digest.
func (c *Cache) lookup(name string) (string, bool) {
	data, err := os.ReadFile(c.keyPath(name))
	if err != nil {
		return "", false
	}
	var e entry
	if err := json.Unmarshal(data, &e); err != nil || !validDigest(e.SHA256) {
		return "", false
	}
	object := filepath.Join(c.objectsDir(), e.SHA256)
	info, err := os.Stat(object)
	if err != nil || info.Size() != e.Size {
		return "", false
	}
	sum, _, err := hashFile(object)
	if err != nil || sum != e.SHA256 {
		return "", false
	}
	// Mark it as recently used for the size-budget eviction order.
	now := time.Now()
	_ = os.Chtimes(object, now, now)
	return object, true
}

// prune enforces the size budget by deleting the least recently used objects,
// then drops key files whose object is gone and downloads a crash left behind.
func (c *Cache) prune() {
	c.sweepTemps()
	max := c.limit()
	if max <= 0 {
		return
	}
	entries, err := os.ReadDir(c.objectsDir())
	if err != nil {
		return
	}
	type object struct {
		path string
		size int64
		at   time.Time
	}
	var objects []object
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		objects = append(objects, object{
			path: filepath.Join(c.objectsDir(), e.Name()),
			size: info.Size(),
			at:   info.ModTime(),
		})
		total += info.Size()
	}
	if total > max {
		sort.Slice(objects, func(i, j int) bool { return objects[i].at.Before(objects[j].at) })
		for _, o := range objects {
			if total <= max {
				break
			}
			if os.Remove(o.path) == nil {
				total -= o.size
			}
		}
	}
	c.dropDanglingKeys()
}

// dropDanglingKeys removes key files whose object was evicted.
func (c *Cache) dropDanglingKeys() {
	entries, err := os.ReadDir(c.keysDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(c.keysDir(), e.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var en entry
		if json.Unmarshal(data, &en) != nil || !validDigest(en.SHA256) {
			_ = os.Remove(path)
			continue
		}
		if _, err := os.Stat(filepath.Join(c.objectsDir(), en.SHA256)); err != nil {
			_ = os.Remove(path)
		}
	}
}

// sweepTemps removes partial downloads left by a crash.
func (c *Cache) sweepTemps() {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleTempTTL)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), ".download-") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(c.dir, e.Name()))
		}
	}
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func writeEntry(path string, e entry) error {
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(path, append(data, '\n'), 0o600)
}

// validDigest accepts only a lowercase SHA-256 hex string, so a corrupted or
// edited key file can never point outside the object directory.
func validDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// keyName turns a source key into a portable file name.
func keyName(key string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(key)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-._")
	if out == "" {
		return "jar"
	}
	if len(out) > 120 {
		out = out[:120]
	}
	return out
}
