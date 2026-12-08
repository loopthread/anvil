// Package archive extracts and inspects zip and tar.gz archives with
// progress reporting and path-traversal protection.
package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/safepath"
)

// Extract unpacks src into dest, choosing the format from the file name.
// label describes the operation in the UI; empty falls back to the archive
// name. task may be nil.
func Extract(ctx context.Context, src, dest, label string, task *progress.Task) error {
	if strings.HasSuffix(strings.ToLower(src), ".zip") {
		return ExtractZip(ctx, src, dest, label, task)
	}
	return ExtractTarGz(ctx, src, dest, label, task)
}

// ExtractZip unpacks a zip archive.
func ExtractZip(ctx context.Context, src, dest, label string, task *progress.Task) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	if label == "" {
		label = "Extracting " + filepath.Base(src)
	}
	var total int64
	for _, f := range r.File {
		total += int64(f.UncompressedSize64)
	}
	task.StageProgress(label, 0, total, progress.UnitBytes)
	for _, f := range r.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		target, err := safepath.Join(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode(f.Mode()))
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(task.Writer(out), rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// ExtractTarGz unpacks a gzipped tar archive. The uncompressed size is not
// known without reading the stream twice, so progress is reported as bytes
// written (indeterminate).
func ExtractTarGz(ctx context.Context, src, dest, label string, task *progress.Task) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	if label == "" {
		label = "Extracting " + filepath.Base(src)
	}
	task.Stage(label)
	tr := tar.NewReader(gz)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := safepath.Join(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, fileMode(hdr.FileInfo().Mode()))
			if err != nil {
				return err
			}
			_, err = io.Copy(task.Writer(out), tr)
			out.Close()
			if err != nil {
				return err
			}
		}
	}
}

// fileMode returns the permission bits to create an extracted file with.
// Archives may carry no mode at all (common for zips written on Windows), so
// fall back to 0644. Executable bits matter: extracted Java runtimes must
// keep bin/java executable.
func fileMode(m os.FileMode) os.FileMode {
	if perm := m.Perm(); perm != 0 {
		return perm
	}
	return 0o644
}

// CountZip returns the number of file entries and their uncompressed size.
func CountZip(src string) (files int, bytes int64, err error) {
	r, err := zip.OpenReader(src)
	if err != nil {
		return 0, 0, err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		files++
		bytes += int64(f.UncompressedSize64)
	}
	return files, bytes, nil
}

// ReadZipEntry reads a single named entry from a zip archive.
func ReadZipEntry(src, name string) ([]byte, error) {
	r, err := zip.OpenReader(src)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	return nil, fmt.Errorf("%s not found in %s", name, filepath.Base(src))
}
