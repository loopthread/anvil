// Package download fetches files with progress reporting.
package download

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"codeberg.org/loopthread/anvil/internal/core/progress"
)

// ToFile downloads url into dest. Data is written to dest+".part" first and
// renamed on success, so a failed or cancelled download never leaves a
// truncated file behind. The task (which may be nil) receives byte progress.
func ToFile(ctx context.Context, client *http.Client, url, dest string, header http.Header, task *progress.Task) error {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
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

	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	if task != nil {
		// Keep the stage text the caller set; only attach the byte total.
		task.Progress(0, total, progress.UnitBytes)
	}
	if _, err := io.Copy(task.Writer(f), resp.Body); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(part, dest); err != nil {
		return err
	}
	ok = true
	return nil
}
