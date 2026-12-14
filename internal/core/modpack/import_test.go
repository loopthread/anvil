package modpack

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopthread/anvil/internal/core/instance"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pack.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func makeJar(t *testing.T, path, fabricJSON string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(fabricJSON)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestZipRootPrefix(t *testing.T) {
	cases := []struct {
		name    string
		entries map[string]string
		want    string
	}{
		{"wrapper", map[string]string{"Pack/mods/a.jar": "x", "Pack/config/b.txt": "y"}, "Pack/"},
		{"root", map[string]string{"mods/a.jar": "x", "server.properties": "y"}, ""},
		{"mods-only", map[string]string{"mods/a.jar": "x"}, ""},
		{"manifest-wrapper", map[string]string{"Pack/manifest.json": "{}"}, "Pack/"},
		{"opaque", map[string]string{"Only/file.txt": "x"}, ""},
		{"dot-wrapper", map[string]string{"./Pack/mods/a.jar": "x", "./Pack/config/b.txt": "y"}, "Pack/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := zip.OpenReader(makeZip(t, tc.entries))
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if got := zipRootPrefix(r); got != tc.want {
				t.Fatalf("prefix = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGuessMCVersion(t *testing.T) {
	cases := map[string]string{
		">=1.20.1":      "1.20.1",
		"[1.20.1,1.21)": "1.20.1",
		"1.20.x":        "1.20",
		"":              "",
		"any":           "",
	}
	for in, want := range cases {
		if got := guessMCVersion(in); got != want {
			t.Errorf("guessMCVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIncludeServerPackEntry(t *testing.T) {
	yes := []string{"mods/a.jar", "config/x.toml", "kubejs/a.js", "server.properties"}
	no := []string{"libraries/lib.jar", "manifest.json", "eula.txt", "startserver.sh", "mods-backup/a.jar"}
	for _, name := range yes {
		if !includeServerPackEntry(name) {
			t.Errorf("%q should be included", name)
		}
	}
	for _, name := range no {
		if includeServerPackEntry(name) {
			t.Errorf("%q should be excluded", name)
		}
	}
}

func TestExtractServerPack(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"Pack/mods/a.jar":        "a",
		"Pack/mods/b.jar":        "b",
		"Pack/config/foo.toml":   "c",
		"Pack/libraries/lib.jar": "lib",
		"Pack/manifest.json":     "{}",
		"Pack/server.properties": "level-name=world\n",
		"Pack/eula.txt":          "eula=false\n",
	})
	dest := t.TempDir()
	mods, err := extractServerPack(context.Background(), zipPath, dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if mods != 2 {
		t.Fatalf("mods = %d, want 2", mods)
	}
	for _, rel := range []string{"mods/a.jar", "mods/b.jar", "config/foo.toml", "server.properties"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s missing: %v", rel, err)
		}
	}
	for _, rel := range []string{"libraries/lib.jar", "manifest.json", "eula.txt"} {
		if _, err := os.Stat(filepath.Join(dest, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s should not be extracted", rel)
		}
	}
}

func TestExtractServerPackDotPrefix(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"./Pack/mods/a.jar": "./Pack/mods/a.jar",
	})
	dest := t.TempDir()
	mods, err := extractServerPack(context.Background(), zipPath, dest, nil)
	if err != nil {
		t.Fatal(err)
	}
	if mods != 1 {
		t.Fatalf("mods = %d, want 1", mods)
	}
	if _, err := os.Stat(filepath.Join(dest, "mods", "a.jar")); err != nil {
		t.Fatalf("mods/a.jar missing: %v", err)
	}
}

func TestExtractServerPackRejectsTraversal(t *testing.T) {
	zipPath := makeZip(t, map[string]string{
		"mods/../../escape.jar": "evil",
	})
	parent := t.TempDir()
	dest := filepath.Join(parent, "server")
	if err := os.MkdirAll(dest, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := extractServerPack(context.Background(), zipPath, dest, nil); err == nil {
		t.Fatal("expected a traversal error")
	}
	if _, err := os.Stat(filepath.Join(parent, "escape.jar")); !os.IsNotExist(err) {
		t.Fatal("file escaped the destination directory")
	}
}

func TestInspectServerPackNotAZip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pack.zip")
	if err := os.WriteFile(path, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{}
	if _, err := m.InspectServerPack(path); err == nil {
		t.Fatal("expected an error")
	}
}

func TestInspectServerPackNeoForgeManifest(t *testing.T) {
	manifest := `{"minecraft":{"version":"1.21.1","modLoaders":[{"id":"neoforge-21.1.0","primary":true}]},"name":"Pack"}`
	zipPath := makeZip(t, map[string]string{"manifest.json": manifest})
	m := &Manager{}
	info, err := m.InspectServerPack(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Loader != instance.LoaderNeoForge || info.LoaderVersion != "21.1.0" || info.MCVersion != "1.21.1" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestInspectServerPackLoaderFromLibraries(t *testing.T) {
	cases := []struct {
		name        string
		entry       string
		wantLoader  instance.LoaderKind
		wantVersion string
		wantMC      string
	}{
		{
			name:        "forge",
			entry:       "libraries/net/minecraftforge/forge/1.20.1-47.2.0/forge-1.20.1-47.2.0-installer.jar",
			wantLoader:  instance.LoaderForge,
			wantVersion: "47.2.0",
			wantMC:      "1.20.1",
		},
		{
			name:        "fabric",
			entry:       "libraries/net/fabricmc/fabric-loader/0.15.0/fabric-loader-0.15.0.jar",
			wantLoader:  instance.LoaderFabric,
			wantVersion: "0.15.0",
		},
		{
			name:        "quilt",
			entry:       "libraries/org/quiltmc/quilt-loader/0.24.0/quilt-loader-0.24.0.jar",
			wantLoader:  instance.LoaderQuilt,
			wantVersion: "0.24.0",
		},
		{
			name:        "neoforge",
			entry:       "libraries/net/neoforged/neoforge/21.1.80/neoforge-21.1.80-universal.jar",
			wantLoader:  instance.LoaderNeoForge,
			wantVersion: "21.1.80",
		},
		{
			name:        "neoforge legacy",
			entry:       "libraries/net/neoforged/forge/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar",
			wantLoader:  instance.LoaderNeoForge,
			wantVersion: "1.20.1-47.1.106",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			zipPath := makeZip(t, map[string]string{c.entry: "x"})
			m := &Manager{}
			info, err := m.InspectServerPack(zipPath)
			if err != nil {
				t.Fatal(err)
			}
			if info.Loader != c.wantLoader || info.LoaderVersion != c.wantVersion {
				t.Fatalf("loader = %q %q, want %q %q", info.Loader, info.LoaderVersion, c.wantLoader, c.wantVersion)
			}
			if c.wantMC != "" && info.MCVersion != c.wantMC {
				t.Fatalf("MC = %q, want %q", info.MCVersion, c.wantMC)
			}
		})
	}
}

func TestInspectServerPackManifest(t *testing.T) {
	manifest := `{"minecraft":{"version":"1.20.1","modLoaders":[{"id":"forge-47.2.0","primary":true}]},"name":"Pack","manifestType":"minecraftModpack"}`
	zipPath := makeZip(t, map[string]string{
		"manifest.json": manifest,
		"mods/a.jar":    "x",
	})
	m := &Manager{}
	info, err := m.InspectServerPack(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasManifest || info.MCVersion != "1.20.1" || info.Loader != instance.LoaderForge || info.LoaderVersion != "47.2.0" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.Mods != 1 {
		t.Fatalf("mods = %d, want 1", info.Mods)
	}
}

func TestInspectServerPackInfersFromMods(t *testing.T) {
	// Build a jar with fabric metadata inside the pack zip.
	jarPath := filepath.Join(t.TempDir(), "fabric-mod.jar")
	makeJar(t, jarPath, `{"id":"example","name":"Example","version":"1","depends":{"minecraft":"1.20.1"}}`)
	jar, err := os.ReadFile(jarPath)
	if err != nil {
		t.Fatal(err)
	}
	zipPath := makeZip(t, map[string]string{"mods/fabric-mod.jar": string(jar)})
	m := &Manager{}
	info, err := m.InspectServerPack(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.HasManifest {
		t.Fatal("unexpected manifest detection")
	}
	if info.MCVersion != "1.20.1" {
		t.Fatalf("MC = %q, want 1.20.1", info.MCVersion)
	}
	if info.Loader != instance.LoaderFabric {
		t.Fatalf("loader = %q, want fabric", info.Loader)
	}
}

func TestInspectPrism(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("instance.cfg", "InstanceType=OneSix\nname=Test Pack\n")
	write("mmc-pack.json", `{"components":[
		{"uid":"net.minecraft","version":"1.20.1"},
		{"uid":"net.fabricmc.fabric-loader","version":"0.15.0"}
	]}`)
	makeJar(t, filepath.Join(dir, ".minecraft", "mods", "client.jar"), `{"id":"c","environment":"client"}`)
	makeJar(t, filepath.Join(dir, ".minecraft", "mods", "both.jar"), `{"id":"b","environment":"*"}`)

	m := &Manager{}
	info, err := m.InspectPrism(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Test Pack" || info.MCVersion != "1.20.1" || info.Loader != instance.LoaderFabric || info.LoaderVersion != "0.15.0" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.ModCount != 2 || len(info.ClientOnly) != 1 || info.ClientOnly[0] != "client.jar" {
		t.Fatalf("unexpected mods: %+v", info)
	}
}

func TestInspectPrismQuilt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mmc-pack.json"), []byte(`{"components":[{"uid":"org.quiltmc.quilt-loader","version":"0.20.0"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &Manager{}
	info, err := m.InspectPrism(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Loader != instance.LoaderQuilt || info.LoaderVersion != "0.20.0" || info.UnsupportedLoader != "" {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestCopyPrismModsSkipsClientOnly(t *testing.T) {
	src := t.TempDir()
	dest := t.TempDir()
	makeJar(t, filepath.Join(src, "client.jar"), `{"id":"c","environment":"client"}`)
	makeJar(t, filepath.Join(src, "both.jar"), `{"id":"b","environment":"*"}`)

	copied, skipped, err := copyPrismMods(context.Background(), src, dest, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 1 || len(skipped) != 1 || skipped[0] != "client.jar" {
		t.Fatalf("copied=%d skipped=%v", copied, skipped)
	}
	if _, err := os.Stat(filepath.Join(dest, "both.jar")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "client.jar")); !os.IsNotExist(err) {
		t.Fatal("client-only mod should not be copied")
	}

	copied, skipped, err = copyPrismMods(context.Background(), src, t.TempDir(), false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 || len(skipped) != 0 {
		t.Fatalf("copied=%d skipped=%v", copied, skipped)
	}
}

func TestCopyPrismModsRecursiveAndUppercase(t *testing.T) {
	src := t.TempDir()
	dest := t.TempDir()
	makeJar(t, filepath.Join(src, "both.jar"), `{"id":"b","environment":"*"}`)
	makeJar(t, filepath.Join(src, "sub", "client.JAR"), `{"id":"c","environment":"client"}`)
	makeJar(t, filepath.Join(src, "sub", "nested.jar"), `{"id":"n","environment":"*"}`)

	count, clientOnly := scanMods(src)
	if count != 3 {
		t.Fatalf("scanMods count = %d, want 3 (recursive, case-insensitive)", count)
	}
	if len(clientOnly) != 1 || clientOnly[0] != "sub/client.JAR" {
		t.Fatalf("clientOnly = %v, want [sub/client.JAR]", clientOnly)
	}

	copied, skipped, err := copyPrismMods(context.Background(), src, dest, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if copied != 2 || len(skipped) != 1 || skipped[0] != "sub/client.JAR" {
		t.Fatalf("copied=%d skipped=%v", copied, skipped)
	}
	if _, err := os.Stat(filepath.Join(dest, "sub", "nested.jar")); err != nil {
		t.Fatalf("nested server mod not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "sub", "client.JAR")); !os.IsNotExist(err) {
		t.Fatal("client-only mod in a subfolder should not be copied")
	}
}

func TestPrismGameDirRootFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := prismGameDir(dir); got != dir {
		t.Fatalf("prismGameDir = %q, want instance root %q", got, dir)
	}
}
