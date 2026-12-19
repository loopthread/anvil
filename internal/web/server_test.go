package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/progress"
)

type fakeService struct{}

func (fakeService) Echo(s string) (string, error) { return "hello " + s, nil }
func (fakeService) Sum(a, b int) int              { return a + b }
func (fakeService) Pair() (int, bool)             { return 7, true }
func (fakeService) Nothing()                      {}
func (fakeService) Fail() error                   { return errors.New("boom") }
func (fakeService) Boom() string                  { panic("kaboom") }
func (fakeService) AdminOnly() string             { return "secret" }

func testServer(t *testing.T) *Server {
	t.Helper()
	assets := fstest.MapFS{
		"index.html":    &fstest.MapFile{Data: []byte("<html><head></head><body>app</body></html>")},
		"assets/app.js": &fstest.MapFile{Data: []byte("console.log(1)")},
	}
	s, err := newServer("secret", assets, map[string]any{"Fake": fakeService{}}, events.New())
	if err != nil {
		t.Fatal(err)
	}
	// The real server uses the production allowlist; the test service needs its
	// own. AdminOnly is intentionally left out to exercise the fail-closed path.
	s.allowed = map[string]map[string]bool{"Fake": {
		"Echo": true, "Sum": true, "Pair": true,
		"Nothing": true, "Fail": true, "Boom": true,
	}}
	return s
}

func get(t *testing.T, h http.Handler, target string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIndexInjectsWebFlag(t *testing.T) {
	s := testServer(t)
	rec := get(t, s.Handler(), "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "window.__ANVIL_WEB__ = true") {
		t.Fatalf("index does not mark the web transport: %s", rec.Body.String())
	}
}

func TestAssetsAndSPAFallback(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	if rec := get(t, h, "/assets/app.js", nil); rec.Body.String() != "console.log(1)" {
		t.Fatalf("asset body = %q", rec.Body.String())
	}
	if rec := get(t, h, "/some/client/route", nil); !strings.Contains(rec.Body.String(), "<body>app</body>") {
		t.Fatalf("fallback body = %q", rec.Body.String())
	}
}

func TestAuth(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	cases := []struct {
		name   string
		mutate func(*http.Request)
		want   int
	}{
		{"none", nil, http.StatusUnauthorized},
		{"wrong cookie", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "nope"}) }, http.StatusUnauthorized},
		{"cookie", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"}) }, http.StatusOK},
		{"bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer secret") }, http.StatusOK},
		{"wrong bearer", func(r *http.Request) { r.Header.Set("Authorization", "Bearer nope") }, http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/call", strings.NewReader(`{"service":"Fake","method":"Nothing","args":[]}`))
			if tc.mutate != nil {
				tc.mutate(req)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestLoginAndSession(t *testing.T) {
	s := testServer(t)
	h := s.Handler()
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body)))
		return rec
	}
	if rec := post(`{"token":"wrong"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d", rec.Code)
	}
	rec := post(`{"token":"secret"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login status = %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != sessionCookie || !cookies[0].HttpOnly {
		t.Fatalf("expected an HttpOnly session cookie, got %#v", cookies)
	}
	if got := get(t, h, "/api/session", func(r *http.Request) { r.AddCookie(cookies[0]) }); got.Code != http.StatusOK ||
		!strings.Contains(got.Body.String(), `"authenticated":true`) {
		t.Fatalf("session response = %d %s", got.Code, got.Body.String())
	}
	if got := get(t, h, "/api/session", nil); !strings.Contains(got.Body.String(), `"authenticated":false`) {
		t.Fatalf("anonymous session response = %s", got.Body.String())
	}
}

func TestCallDispatch(t *testing.T) {
	s := testServer(t)
	cases := []struct {
		name    string
		body    string
		want    string // JSON result
		wantErr string
	}{
		{name: "string", body: `{"service":"Fake","method":"Echo","args":["world"]}`, want: `["hello world"]`},
		{name: "numbers", body: `{"service":"Fake","method":"Sum","args":[2,3]}`, want: `[5]`},
		{name: "tuple", body: `{"service":"Fake","method":"Pair","args":[]}`, want: `[7,true]`},
		{name: "void", body: `{"service":"Fake","method":"Nothing","args":[]}`, want: `[]`},
		{name: "service error", body: `{"service":"Fake","method":"Fail","args":[]}`, wantErr: "boom"},
		{name: "panic", body: `{"service":"Fake","method":"Boom","args":[]}`, wantErr: "panicked"},
		{name: "unknown service", body: `{"service":"Nope","method":"X","args":[]}`, wantErr: "unknown service"},
		{name: "unknown method", body: `{"service":"Fake","method":"Nope","args":[]}`, wantErr: "unknown method"},
		{name: "too few args", body: `{"service":"Fake","method":"Sum","args":[1]}`, wantErr: "expects 2 arguments"},
		{name: "bad arg type", body: `{"service":"Fake","method":"Sum","args":["a",2]}`, wantErr: "argument 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/api/call", strings.NewReader(tc.body))
			req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
			s.Handler().ServeHTTP(rec, req)
			if tc.wantErr != "" {
				if rec.Code == http.StatusOK {
					t.Fatalf("expected an error, got %s", rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), tc.wantErr) {
					t.Fatalf("error = %s, want %q", rec.Body.String(), tc.wantErr)
				}
				return
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
			}
			var got callResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(got.Result)
			if string(raw) != tc.want {
				t.Fatalf("result = %s, want %s", raw, tc.want)
			}
		})
	}
}

func TestEventsStream(t *testing.T) {
	s := testServer(t)
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	s.events.Publish(progress.Topic, progress.Event{TaskID: "task-1", Phase: progress.PhaseStart, Title: "Working"})

	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	timeout := time.After(5 * time.Second)
	var seen []string
	for {
		select {
		case <-timeout:
			t.Fatalf("timed out waiting for an event; saw %q", seen)
		case line, ok := <-lines:
			if !ok {
				t.Fatalf("stream closed; saw %q", seen)
			}
			seen = append(seen, line)
			if strings.HasPrefix(line, "data: ") {
				if !strings.Contains(line, `"taskId":"task-1"`) {
					t.Fatalf("unexpected event data: %s", line)
				}
				return
			}
		}
	}
}

func TestUpload(t *testing.T) {
	s := testServer(t)
	s.uploadDir = t.TempDir()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, err := mw.CreateFormFile("file", "../evil.jar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("jar bytes")); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Paths) != 1 {
		t.Fatalf("paths = %v", got.Paths)
	}
	// The client-supplied directory must be stripped, and the file kept under
	// the configured upload directory.
	if filepath.Base(got.Paths[0]) != "evil.jar" || !strings.HasPrefix(got.Paths[0], s.uploadDir) {
		t.Fatalf("unexpected upload path %q (upload dir %q)", got.Paths[0], s.uploadDir)
	}
	content, err := os.ReadFile(got.Paths[0])
	if err != nil || string(content) != "jar bytes" {
		t.Fatalf("content = %q, err = %v", content, err)
	}
}

func TestUploadCleansUpFailedRequests(t *testing.T) {
	t.Run("duplicate name", func(t *testing.T) {
		s := testServer(t)
		s.uploadDir = t.TempDir()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		for _, name := range []string{"a.jar", "a.jar"} {
			part, err := mw.CreateFormFile("file", name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := part.Write([]byte("bytes")); err != nil {
				t.Fatal(err)
			}
		}
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
		}
		if entries, err := os.ReadDir(s.uploadDir); err != nil || len(entries) != 0 {
			t.Fatalf("upload directory kept failed upload files: %v (err = %v)", entries, err)
		}
	})

	t.Run("no files", func(t *testing.T) {
		s := testServer(t)
		s.uploadDir = t.TempDir()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		if err := mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
		}
		if entries, err := os.ReadDir(s.uploadDir); err != nil || len(entries) != 0 {
			t.Fatalf("upload directory kept an empty failed upload: %v (err = %v)", entries, err)
		}
	})

	t.Run("truncated body", func(t *testing.T) {
		s := testServer(t)
		s.uploadDir = t.TempDir()
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("file", "partial.jar")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte("partial bytes")); err != nil {
			t.Fatal(err)
		}
		// Deliberately omit the closing boundary.
		req := httptest.NewRequest(http.MethodPost, "/api/upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code == http.StatusOK {
			t.Fatalf("truncated upload unexpectedly succeeded: %s", rec.Body.String())
		}
		if entries, err := os.ReadDir(s.uploadDir); err != nil || len(entries) != 0 {
			t.Fatalf("upload directory kept a partial upload: %v (err = %v)", entries, err)
		}
	})
}

func TestNewTokenIsRandom(t *testing.T) {
	a, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if a == b || len(a) != 64 {
		t.Fatalf("tokens = %q, %q", a, b)
	}
}

// A method that exists on a service but is not on the allowlist must not be
// callable: the bridge fails closed, so a new method is not exposed by default.
func TestCallRejectsMethodMissingFromAllowlist(t *testing.T) {
	s := testServer(t)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/call", strings.NewReader(
		`{"service":"Fake","method":"AdminOnly","args":[]}`,
	))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "secret"})
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "unknown method") {
		t.Fatalf("error = %s, want an unknown-method refusal", rec.Body.String())
	}
}

// Keep the allowlist honest: every registered service has an entry, every
// entry names a real method, and the desktop-only pickers stay off it.
func TestWebMethodsMatchServices(t *testing.T) {
	registered := webServices()
	for service, svc := range registered {
		methods, ok := webMethods[service]
		if !ok {
			t.Errorf("service %s is registered but has no allowlist", service)
			continue
		}
		typ := reflect.TypeOf(svc)
		for _, name := range methods {
			if _, ok := typ.MethodByName(name); !ok {
				t.Errorf("%s.%s is allowlisted but does not exist", service, name)
			}
		}
	}
	for service := range webMethods {
		if _, ok := registered[service]; !ok {
			t.Errorf("allowlist names %s, which is not a registered web service", service)
		}
	}
	for service, methods := range webMethods {
		for _, name := range methods {
			switch name {
			case "PickPrismInstance", "PickServerPack", "PickFiles", "PickDataDir":
				t.Errorf("%s.%s opens a native dialog and must not be exposed to the web UI", service, name)
			}
		}
	}
}
