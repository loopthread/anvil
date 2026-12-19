package web

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// maxUploadBytes bounds one upload request (mod jars, server pack zips).
const maxUploadBytes = 2 << 30 // 2 GiB

// handleUpload stores browser-selected files in the server's cache and
// returns their paths, so the web UI can feed them to the same service
// methods the desktop file picker feeds.
func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	if s.uploadDir == "" {
		writeJSONError(w, http.StatusInternalServerError, "upload directory is not configured")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	reader, err := r.MultipartReader()
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "expected a multipart upload")
		return
	}
	if err := os.MkdirAll(s.uploadDir, 0o700); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Reclaim uploads from earlier sessions on the way in, so a long-running
	// server does not accumulate them until it restarts.
	s.sweepUploads()
	// One directory per request keeps the original file names (mods are
	// identified by them) while avoiding collisions between uploads.
	dir, err := os.MkdirTemp(s.uploadDir, "upload-")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	var paths []string
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "read upload: "+err.Error())
			return
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		name := filepath.Base(strings.TrimSpace(part.FileName()))
		if name == "" || name == "." || name == string(filepath.Separator) {
			name = "upload.bin"
		}
		dest := filepath.Join(dir, name)
		f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			_ = part.Close()
			writeJSONError(w, http.StatusConflict, "a file named "+name+" was uploaded twice")
			return
		}
		_, copyErr := io.Copy(f, part)
		closeErr := f.Close()
		_ = part.Close()
		if copyErr != nil {
			writeJSONError(w, http.StatusBadRequest, "read upload: "+copyErr.Error())
			return
		}
		if closeErr != nil {
			writeJSONError(w, http.StatusInternalServerError, closeErr.Error())
			return
		}
		paths = append(paths, dest)
	}
	if len(paths) == 0 {
		writeJSONError(w, http.StatusBadRequest, "no files uploaded")
		return
	}
	keep = true
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string][]string{"paths": paths})
}
