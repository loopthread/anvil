package modmeta

import (
	"crypto/sha1"
	"crypto/sha512"
	"encoding/hex"
	"io"
	"os"
	"sync"
	"time"
)

type cachedHash struct {
	size    int64
	modTime time.Time
	sha1    string
	sha512  string
}

// maxHashCacheEntries bounds the cache: a long-lived GUI hashes mods from many
// instances, and entries for deleted files are never reused.
var maxHashCacheEntries = 4096

var (
	hashMu    sync.Mutex
	hashCache = map[string]cachedHash{}
)

// Hashes returns the SHA1 and SHA512 of a file, cached by path/size/mtime so
// re-listing an instance's mods does not re-read every jar.
func Hashes(path string) (sha1sum, sha512sum string, err error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	hashMu.Lock()
	cached, ok := hashCache[path]
	hashMu.Unlock()
	if ok && cached.size == fi.Size() && cached.modTime.Equal(fi.ModTime()) {
		return cached.sha1, cached.sha512, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	h1 := sha1.New()
	h512 := sha512.New()
	if _, err := io.Copy(io.MultiWriter(h1, h512), f); err != nil {
		return "", "", err
	}
	sha1sum = hex.EncodeToString(h1.Sum(nil))
	sha512sum = hex.EncodeToString(h512.Sum(nil))

	hashMu.Lock()
	if _, exists := hashCache[path]; !exists && len(hashCache) >= maxHashCacheEntries {
		// Cheap eviction: the cache is only an optimisation.
		hashCache = map[string]cachedHash{}
	}
	hashCache[path] = cachedHash{size: fi.Size(), modTime: fi.ModTime(), sha1: sha1sum, sha512: sha512sum}
	hashMu.Unlock()
	return sha1sum, sha512sum, nil
}
