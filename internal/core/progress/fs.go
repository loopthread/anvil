package progress

import (
	"context"
	"os"
	"path/filepath"
)

// RemoveAll deletes dir, reporting file counts as it goes. Individual file
// errors are ignored, like os.RemoveAll; a cancelled context aborts.
func RemoveAll(ctx context.Context, dir string, task *Task) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var files int64
	_ = filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			files++
		}
		return nil
	})
	task.Progress(0, files, UnitFiles)
	var removed int64
	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if info.IsDir() {
			return nil
		}
		if os.Remove(path) == nil {
			removed++
			task.Progress(removed, files, UnitFiles)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.RemoveAll(dir)
}
