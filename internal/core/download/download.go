// Package download fetches files with progress reporting.
package download

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopthread/anvil/internal/core/httpx"
	"github.com/loopthread/anvil/internal/core/progress"
)

// ToFile downloads url into dest. Data is written to dest+".part" first and
// renamed on success, so a failed or cancelled download never leaves a
// truncated file behind. The task (which may be nil) receives byte progress.
func ToFile(ctx context.Context, client *http.Client, url, dest string, header http.Header, task *progress.Task) error {
	return fetch(ctx, client, url, dest, header, task, "", "")
}

// ToFileVerified is ToFile plus a content check. algo is one of "md5",
// "sha1", "sha256" or "sha512" and want is the expected lowercase hex digest;
// an empty want disables verification. The data is hashed while it is
// written, so verification costs no extra pass.
func ToFileVerified(ctx context.Context, client *http.Client, url, dest string, header http.Header, task *progress.Task, algo, want string) error {
	if want == "" {
		return ToFile(ctx, client, url, dest, header, task)
	}
	if _, err := newHash(algo); err != nil {
		return err
	}
	return fetch(ctx, client, url, dest, header, task, algo, strings.ToLower(want))
}

func fetch(ctx context.Context, client *http.Client, url, dest string, header http.Header, task *progress.Task, algo, want string) error {
	if client == nil {
		client = httpx.Download
	}
	req, err := httpx.NewRequest(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: status %d", filepath.Base(dest), resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
			_ = os.Remove(part)
		}
	}()

	var sum hash.Hash
	body := io.Reader(resp.Body)
	if want != "" {
		sum, _ = newHash(algo)
		body = io.TeeReader(resp.Body, sum)
	}
	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	if task != nil {
		// Keep the stage text the caller set; only attach the byte total.
		task.Progress(0, total, progress.UnitBytes)
	}
	if _, err := io.Copy(task.Writer(f), body); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if sum != nil {
		got := hex.EncodeToString(sum.Sum(nil))
		if got != want {
			return fmt.Errorf("checksum mismatch for %s: got %s, want %s", filepath.Base(dest), got, want)
		}
	}
	if err := os.Rename(part, dest); err != nil {
		return err
	}
	ok = true
	return nil
}

func newHash(algo string) (hash.Hash, error) {
	switch strings.ToLower(algo) {
	case "md5":
		return md5.New(), nil
	case "sha1":
		return sha1.New(), nil
	case "sha256":
		return sha256.New(), nil
	case "sha512":
		return sha512.New(), nil
	default:
		return nil, fmt.Errorf("unsupported checksum algorithm %q", algo)
	}
}
