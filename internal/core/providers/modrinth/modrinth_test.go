package modrinth

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/modpack"
)

func testProvider(t *testing.T, handler http.HandlerFunc) (*Provider, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Provider{baseURL: srv.URL, client: srv.Client()}, srv
}

func TestSearchBuildsFacets(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("query") != "better mc" {
			t.Errorf("query = %q", q.Get("query"))
		}
		if q.Get("limit") != "5" {
			t.Errorf("limit = %q", q.Get("limit"))
		}
		var facets [][]string
		if err := json.Unmarshal([]byte(q.Get("facets")), &facets); err != nil {
			t.Errorf("facets: %v", err)
		}
		joined := q.Get("facets")
		for _, want := range []string{"project_type:modpack", "versions:1.20.1", "categories:fabric"} {
			if !strings.Contains(joined, want) {
				t.Errorf("facets %q missing %q", joined, want)
			}
		}
		_, _ = io.WriteString(w, `{"hits":[{"project_id":"abc","slug":"better-mc","title":"Better MC","description":"d","downloads":42}]}`)
	})
	got, err := p.Search(context.Background(), modpack.SearchFilters{Query: "better mc", MCVersion: "1.20.1", Loader: instance.LoaderFabric, Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "abc" || got[0].Name != "Better MC" || got[0].Downloads != 42 || got[0].Provider != modpack.ProviderModrinth {
		t.Fatalf("unexpected projects: %+v", got)
	}
}

func TestSearchErrorStatus(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	if _, err := p.Search(context.Background(), modpack.SearchFilters{Query: "x"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestGetVersions(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/project/proj/version" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[
			{"id":"v2","name":"New","version_number":"2.0","game_versions":["1.21","1.20.1"],"loaders":["neoforge","fabric"],
			 "files":[{"url":"https://example.com/second.jar","filename":"second.jar","primary":false,"size":2,"hashes":{"sha1":"aa","sha512":"bb"}},
			          {"url":"https://example.com/first.jar","filename":"first.jar","primary":true,"size":1,"hashes":{"sha1":"cc","sha512":"dd"}}]},
			{"id":"v1","name":"Old","version_number":"1.0","game_versions":["1.20.1"],"loaders":["fabric"],
			 "files":[{"url":"https://example.com/old.jar","filename":"old.jar","primary":false,"size":3,"hashes":{"sha1":"ee"}}]}
		]`)
	})
	got, err := p.GetVersions(context.Background(), "proj", "1.20.1", instance.LoaderFabric)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("versions = %d", len(got))
	}
	v := got[0]
	if v.ID != "v2" || v.ProjectID != "proj" || v.MCVersion != "1.20.1" || v.Loader != instance.LoaderFabric {
		t.Fatalf("v2 = %+v", v)
	}
	if v.FileName != "first.jar" || v.DownloadURL != "https://example.com/first.jar" || v.SHA1 != "cc" || v.SHA512 != "dd" || v.Size != 1 {
		t.Fatalf("primary file not picked: %+v", v)
	}
	if got[1].FileName != "old.jar" || got[1].Loader != instance.LoaderFabric {
		t.Fatalf("v1 = %+v", got[1])
	}
}

func TestIdentifyFiles(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/version_files":
			var req struct {
				Hashes    []string `json:"hashes"`
				Algorithm string   `json:"algorithm"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Errorf("decode: %v", err)
			}
			if req.Algorithm != "sha1" || len(req.Hashes) != 1 || req.Hashes[0] != "hash1" {
				t.Errorf("request = %+v", req)
			}
			_, _ = io.WriteString(w, `{"hash1":{"id":"ver1","project_id":"proj1","name":"v","version_number":"1.2.3"}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/projects":
			if !strings.Contains(r.URL.Query().Get("ids"), "proj1") {
				t.Errorf("ids = %q", r.URL.Query().Get("ids"))
			}
			_, _ = io.WriteString(w, `[{"id":"proj1","title":"Cool Mod"}]`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	got, err := p.IdentifyFiles(context.Background(), []string{"hash1"})
	if err != nil {
		t.Fatal(err)
	}
	f, ok := got["hash1"]
	if !ok {
		t.Fatal("hash1 not identified")
	}
	if f.ProjectID != "proj1" || f.ProjectName != "Cool Mod" || f.VersionID != "ver1" || f.VersionName != "1.2.3" {
		t.Fatalf("identified = %+v", f)
	}
}

func TestIdentifyFilesEmpty(t *testing.T) {
	p := &Provider{}
	got, err := p.IdentifyFiles(context.Background(), nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestIdentifyFilesCachesResults(t *testing.T) {
	calls := 0
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/version_files":
			_, _ = io.WriteString(w, `{"h1":{"id":"ver1","project_id":"proj1","name":"v","version_number":"1"}}`)
		case "/projects":
			_, _ = io.WriteString(w, `[{"id":"proj1","title":"Cool Mod"}]`)
		default:
			http.NotFound(w, r)
		}
	})
	for i := 0; i < 3; i++ {
		got, err := p.IdentifyFiles(context.Background(), []string{"h1"})
		if err != nil {
			t.Fatal(err)
		}
		if got["h1"].ProjectName != "Cool Mod" {
			t.Fatalf("lookup %d = %+v", i, got)
		}
	}
	if calls != 2 {
		t.Fatalf("server received %d requests, want 2 (the lookup and the title, once)", calls)
	}
}

func TestProjectName(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/project/my project" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"title":"My Pack"}`)
	})
	// Spaces are escaped as %20 by PathEscape; the server decodes them back.
	name, err := p.ProjectName(context.Background(), "my project")
	if err != nil {
		t.Fatal(err)
	}
	if name != "My Pack" {
		t.Fatalf("name = %q", name)
	}
}

func TestCheckUpdate(t *testing.T) {
	p, _ := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `[{"id":"new","name":"New","version_number":"2","game_versions":["1.20.1"],"loaders":["fabric"],"files":[]}]`)
	})
	inst := instance.Instance{ModpackID: "proj", ModpackVersion: "old", MCVersion: "1.20.1", Loader: instance.LoaderFabric}
	v, has, err := p.CheckUpdate(context.Background(), inst)
	if err != nil {
		t.Fatal(err)
	}
	if !has || v.ID != "new" {
		t.Fatalf("update = %+v, %v", v, has)
	}
	inst.ModpackVersion = "new"
	if _, has, _ := p.CheckUpdate(context.Background(), inst); has {
		t.Fatal("reported an update when already current")
	}
}

func zipBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha512Hex(b []byte) string {
	sum := sha512.Sum512(b)
	return hex.EncodeToString(sum[:])
}

func TestInstallModpack(t *testing.T) {
	modContent := []byte("mod bytes")
	overrideContent := []byte("override")
	serverOverride := []byte("server override")
	clientOverride := []byte("client only")

	var packZip []byte
	p, srv := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pack.mrpack":
			_, _ = w.Write(packZip)
		case "/mods/mod.jar":
			_, _ = w.Write(modContent)
		case "/mods/client-only.jar":
			t.Error("client-only mod was downloaded")
		default:
			http.NotFound(w, r)
		}
	})

	index := map[string]any{
		"formatVersion": 1,
		"game":          "minecraft",
		"dependencies":  map[string]string{"minecraft": "1.20.1", "fabric-loader": "0.15.0"},
		"files": []map[string]any{
			{
				"path":      "mods/mod.jar",
				"hashes":    map[string]string{"sha1": "unused", "sha512": sha512Hex(modContent)},
				"downloads": []string{srv.URL + "/mods/mod.jar"},
				"fileSize":  len(modContent),
			},
			{
				"path":      "mods/client-only.jar",
				"hashes":    map[string]string{"sha512": sha512Hex([]byte("x"))},
				"downloads": []string{srv.URL + "/mods/client-only.jar"},
				"env":       map[string]string{"client": "required", "server": "unsupported"},
			},
			{
				"path":      "mods/no-url.jar",
				"hashes":    map[string]string{"sha512": sha512Hex([]byte("y"))},
				"downloads": []string{},
			},
		},
	}
	indexJSON, err := json.Marshal(index)
	if err != nil {
		t.Fatal(err)
	}
	packZip = zipBytes(t, map[string][]byte{
		"modrinth.index.json":                indexJSON,
		"overrides/config/foo.toml":          overrideContent,
		"overrides/config/both.txt":          overrideContent,
		"server-overrides/config/foo.toml":   serverOverride,
		"client-overrides/config/secret.txt": clientOverride,
	})

	serverDir := t.TempDir()
	v := modpack.Version{DownloadURL: srv.URL + "/pack.mrpack", SHA512: sha512Hex(packZip)}
	if err := p.Install(context.Background(), serverDir, v, nil); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(serverDir, "mods", "mod.jar"))
	if err != nil || !bytes.Equal(got, modContent) {
		t.Fatalf("mod = %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "client-only.jar")); !os.IsNotExist(err) {
		t.Error("client-only mod should be skipped")
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "no-url.jar")); !os.IsNotExist(err) {
		t.Error("file without URL should be skipped")
	}
	foo, err := os.ReadFile(filepath.Join(serverDir, "config", "foo.toml"))
	if err != nil || !bytes.Equal(foo, serverOverride) {
		t.Errorf("server-overrides should win: %q, %v", foo, err)
	}
	both, err := os.ReadFile(filepath.Join(serverDir, "config", "both.txt"))
	if err != nil || !bytes.Equal(both, overrideContent) {
		t.Errorf("overrides missing: %q, %v", both, err)
	}
	if _, err := os.Stat(filepath.Join(serverDir, "config", "secret.txt")); !os.IsNotExist(err) {
		t.Error("client-overrides should not be extracted")
	}
}

func TestInstallChecksumMismatch(t *testing.T) {
	var packZip []byte
	p, srv := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pack.mrpack" {
			_, _ = w.Write(packZip)
			return
		}
		_, _ = io.WriteString(w, "corrupt")
	})
	index := map[string]any{
		"files": []map[string]any{
			{"path": "mods/mod.jar", "hashes": map[string]string{"sha512": strings.Repeat("0", 128)}, "downloads": []string{srv.URL + "/mod.jar"}},
		},
	}
	indexJSON, _ := json.Marshal(index)
	packZip = zipBytes(t, map[string][]byte{"modrinth.index.json": indexJSON})
	serverDir := t.TempDir()
	err := p.Install(context.Background(), serverDir, modpack.Version{DownloadURL: srv.URL + "/pack.mrpack"}, nil)
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want checksum mismatch", err)
	}
	if _, statErr := os.Stat(filepath.Join(serverDir, "mods", "mod.jar")); !os.IsNotExist(statErr) {
		t.Error("corrupt file should not be installed")
	}
}

func TestInstallRejectsTraversal(t *testing.T) {
	var packZip []byte
	p, srv := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pack.mrpack" {
			_, _ = w.Write(packZip)
			return
		}
		_, _ = io.WriteString(w, "x")
	})
	index := map[string]any{
		"files": []map[string]any{
			{"path": "../escape.jar", "hashes": map[string]string{}, "downloads": []string{srv.URL + "/mod.jar"}},
		},
	}
	indexJSON, _ := json.Marshal(index)
	packZip = zipBytes(t, map[string][]byte{"modrinth.index.json": indexJSON})
	parent := t.TempDir()
	serverDir := filepath.Join(parent, "server")
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	err := p.Install(context.Background(), serverDir, modpack.Version{DownloadURL: srv.URL + "/pack.mrpack"}, nil)
	if err == nil {
		t.Fatal("expected a traversal error")
	}
	if _, statErr := os.Stat(filepath.Join(parent, "escape.jar")); !os.IsNotExist(statErr) {
		t.Fatal("file escaped the server directory")
	}
}

func TestInstallMissingIndex(t *testing.T) {
	packZip := zipBytes(t, map[string][]byte{"overrides/a.txt": []byte("a")})
	p, srv := testProvider(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(packZip)
	})
	err := p.Install(context.Background(), t.TempDir(), modpack.Version{DownloadURL: srv.URL + "/pack.mrpack"}, nil)
	if err == nil || !strings.Contains(err.Error(), "modrinth.index.json missing") {
		t.Fatalf("err = %v", err)
	}
}
