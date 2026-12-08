package instance

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeMojang serves a version manifest listing ids and one shared version
// metadata document, and points versionManifestURL at itself. It returns a
// counter of manifest requests.
func fakeMojang(t *testing.T, ids []string, versionMeta string) *int {
	t.Helper()
	hits := new(int)
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/manifest.json", func(w http.ResponseWriter, r *http.Request) {
		*hits++
		var versions []string
		for _, id := range ids {
			versions = append(versions, fmt.Sprintf(`{"id":%q,"type":"release","releaseTime":"2024-08-08T00:00:00+00:00","url":%q}`, id, srv.URL+"/version.json"))
		}
		_, _ = fmt.Fprintf(w, `{"versions":[%s]}`, strings.Join(versions, ","))
	})
	mux.HandleFunc("/version.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(versionMeta))
	})
	old := versionManifestURL
	versionManifestURL = srv.URL + "/manifest.json"
	t.Cleanup(func() { versionManifestURL = old })
	return hits
}

func TestManifestIsCached(t *testing.T) {
	hits := fakeMojang(t, []string{"1.20.1"}, `{}`)
	for i := 0; i < 3; i++ {
		if _, err := ListMCVersions(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if *hits != 1 {
		t.Fatalf("manifest fetched %d times, want 1", *hits)
	}
}

func TestResolveJavaMajor(t *testing.T) {
	fakeMojang(t, []string{"1.20.1"}, `{"javaVersion":{"majorVersion":17}}`)
	if major, ok := ResolveJavaMajor(context.Background(), "1.20.1"); !ok || major != 17 {
		t.Fatalf("ResolveJavaMajor = %d, %v; want 17, true", major, ok)
	}
}

func TestResolveJavaMajorUnknownVersion(t *testing.T) {
	fakeMojang(t, nil, `{}`)
	if major, ok := ResolveJavaMajor(context.Background(), "1.20.1"); ok || major != 0 {
		t.Fatalf("ResolveJavaMajor = %d, %v; want 0, false", major, ok)
	}
}

func TestResolveJavaMajorFallsBack(t *testing.T) {
	fakeMojang(t, nil, `{}`)
	// The metadata is unavailable, so the heuristic is used.
	if got := ResolveRequiredJava(context.Background(), "1.20.1"); got != 17 {
		t.Fatalf("ResolveRequiredJava = %d, want the 17 fallback", got)
	}
	if got := ResolveRequiredJava(context.Background(), "26.1"); got != 25 {
		t.Fatalf("ResolveRequiredJava(26.1) = %d, want 25", got)
	}
}

func TestListMCVersions(t *testing.T) {
	fakeMojang(t, []string{"1.21.1", "1.20.1"}, `{}`)
	got, err := ListMCVersions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "1.21.1" || got[1].ID != "1.20.1" {
		t.Fatalf("versions = %+v", got)
	}
	if got[0].Type != "release" || got[0].ReleaseTime.IsZero() {
		t.Fatalf("first version = %+v", got[0])
	}
}
