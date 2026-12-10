// Package web serves the Anvil frontend in a browser and bridges it to the
// same service layer the Wails GUI uses.
//
// The desktop GUI talks to Go through generated Wails bindings. The web UI
// keeps the same Vue code but replaces that transport with JSON calls over
// HTTP (POST /api/call) and a server-sent event stream for progress updates
// (GET /api/events). Authentication is a single bearer token, entered once on
// the web login page and kept in an HttpOnly cookie.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/fsutil"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/gui/services"
	"github.com/loopthread/anvil/internal/state"
)

// Assets optionally holds the built frontend at its root (index.html, assets/).
// Desktop builds set it from their embedded copy; headless builds without the
// "web" tag read from Options.AssetsDir instead.
var Assets fs.FS

// Options configures the web server.
type Options struct {
	Addr      string
	Token     string
	AssetsDir string
}

const (
	sessionCookie = "anvil_web"
	indexFile     = "index.html"
	tokenLifetime = 30 * 24 * time.Hour
	// uploadTTL is how long a browser upload is kept. The web picker hands its
	// paths to the frontend, which inspects and imports them right away, so a
	// day is generous; anything older is a cancelled flow and is reclaimed.
	uploadTTL = 24 * time.Hour
)

// Server serves the frontend and the service bridge.
type Server struct {
	token     string
	assets    fs.FS
	index     []byte
	services  map[string]any
	allowed   map[string]map[string]bool
	events    *events.Bus
	uploadDir string
	login     *loginLimiter
}

// New builds the web server from the process-wide state. state.Init must have
// run first.
func New(opts Options) (*Server, error) {
	token := strings.TrimSpace(opts.Token)
	if token == "" {
		return nil, errors.New("web: a token is required")
	}
	assets := Assets
	if assets == nil {
		dir := opts.AssetsDir
		if dir == "" {
			dir = "frontend/dist"
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("web: frontend assets not found in %s (build the frontend first, or pass --assets)", dir)
		}
		assets = os.DirFS(dir)
	}
	return newServer(token, assets, webServices(), state.Events)
}

func newServer(token string, assets fs.FS, services map[string]any, bus *events.Bus) (*Server, error) {
	s := &Server{
		token:     token,
		assets:    assets,
		services:  services,
		allowed:   methodSet(webMethods),
		events:    bus,
		uploadDir: filepath.Join(state.Paths.Cache, "uploads"),
		login:     newLoginLimiter(),
	}
	idx, err := fs.ReadFile(assets, indexFile)
	if err != nil {
		return nil, fmt.Errorf("web: read %s: %w", indexFile, err)
	}
	// Tell the shared frontend bundle to use the HTTP transport instead of the
	// Wails bindings.
	marker := []byte("</head>")
	inject := []byte("<script>window.__ANVIL_WEB__ = true;</script>\n")
	s.index = bytes.Replace(idx, marker, append(inject, marker...), 1)
	// Drop uploads left behind by an earlier run before serving.
	s.sweepUploads()
	return s, nil
}

// sweepUploads reclaims browser uploads that were never consumed. The frontend
// uploads a file, inspects it and imports it; a cancelled flow leaves the file
// behind, at up to the request limit each.
func (s *Server) sweepUploads() {
	if s.uploadDir == "" {
		return
	}
	fsutil.Sweep(s.uploadDir, uploadTTL)
}

// webServices returns the service instances exposed to the web frontend. Keep
// this in sync with the Wails registration in gui_run.go.
func webServices() map[string]any {
	return map[string]any{
		"InstanceService": &services.InstanceService{},
		"ConfigService":   &services.ConfigService{},
		"ModpackService":  &services.ModpackService{},
		"BackupService":   &services.BackupService{},
		"JavaService":     &services.JavaService{},
		"ProgressService": &services.ProgressService{},
		"SettingsService": &services.SettingsService{},
		"ModsService":     &services.ModsService{},
		"UpdateService":   &services.UpdateService{},
		"FileService":     &services.FileService{},
	}
}

// NewToken returns a random token suitable for the web login.
func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.handleLogout)
	mux.HandleFunc("GET /api/session", s.handleSession)
	mux.HandleFunc("POST /api/call", s.requireAuth(s.handleCall))
	mux.HandleFunc("POST /api/upload", s.requireAuth(s.handleUpload))
	mux.HandleFunc("GET /api/events", s.requireAuth(s.handleEvents))
	mux.HandleFunc("GET /", s.handleAssets)
	return mux
}

// Serve runs the web server until ctx is cancelled.
func Serve(ctx context.Context, opts Options) error {
	srv, err := New(opts)
	if err != nil {
		return err
	}
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:8080"
	}
	ln, err := net.Listen("tcp", opts.Addr)
	if err != nil {
		return err
	}
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpSrv.Shutdown(shutdownCtx); err != nil {
			log.Printf("web: shutdown: %v", err)
		}
	}()
	if err := httpSrv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// authorized accepts the session cookie or an Authorization: Bearer header.
func (s *Server) authorized(r *http.Request) bool {
	if c, err := r.Cookie(sessionCookie); err == nil && s.validToken(c.Value) {
		return true
	}
	h := r.Header.Get("Authorization")
	if after, ok := strings.CutPrefix(h, "Bearer "); ok && s.validToken(strings.TrimSpace(after)) {
		return true
	}
	return false
}

func (s *Server) validToken(v string) bool {
	return subtle.ConstantTimeCompare([]byte(v), []byte(s.token)) == 1
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeJSONError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	client := clientKey(r)
	if wait := s.login.blockedFor(client); wait > 0 {
		seconds := int(wait / time.Second)
		if wait%time.Second != 0 {
			seconds++
		}
		if seconds < 1 {
			seconds = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeJSONError(w, http.StatusTooManyRequests, "too many failed login attempts; try again later")
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if !s.validToken(strings.TrimSpace(body.Token)) {
		s.login.fail(client)
		writeJSONError(w, http.StatusUnauthorized, "invalid token")
		return
	}
	s.login.reset(client)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    s.token,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(tokenLifetime / time.Second),
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLogout(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"authenticated": s.authorized(r)})
}

func (s *Server) handleAssets(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		s.serveIndex(w)
		return
	}
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		// SPA fallback: unknown paths render the app shell.
		s.serveIndex(w)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

func (s *Server) serveIndex(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(s.index)
}

// handleEvents streams progress events as server-sent events.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if s.events == nil {
		writeJSONError(w, http.StatusServiceUnavailable, "event bus is not available")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	// Subscribe before writing the response so no event can slip through
	// between the client seeing headers and the handler listening.
	ch := s.events.Subscribe(progress.Topic, 256)
	defer s.events.Unsubscribe(progress.Topic, ch)

	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		case ev := <-ch:
			data, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Topic, data)
			flusher.Flush()
		}
	}
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
