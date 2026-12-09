package modmeta

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func makeJar(t *testing.T, name string, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for entry, content := range entries {
		w, err := zw.Create(entry)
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

func TestHashCacheIsBounded(t *testing.T) {
	old := maxHashCacheEntries
	maxHashCacheEntries = 2
	defer func() {
		maxHashCacheEntries = old
		hashMu.Lock()
		hashCache = map[string]cachedHash{}
		hashMu.Unlock()
	}()
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		path := filepath.Join(dir, string(rune('a'+i))+".jar")
		if err := os.WriteFile(path, []byte("jar"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Hashes(path); err != nil {
			t.Fatal(err)
		}
	}
	hashMu.Lock()
	n := len(hashCache)
	hashMu.Unlock()
	if n > maxHashCacheEntries {
		t.Fatalf("hash cache has %d entries, want at most %d", n, maxHashCacheEntries)
	}
}

func TestInspectFabric(t *testing.T) {
	jar := makeJar(t, "example-1.2.3.jar", map[string]string{
		"fabric.mod.json": `{
			"id": "example",
			"name": "Example Mod",
			"version": "1.2.3",
			"environment": "client",
			"authors": ["Alice", {"name": "Bob"}],
			"depends": {"minecraft": ">=1.20.1", "fabric-api": "*"}
		}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModID != "example" || info.Name != "Example Mod" || info.Version != "1.2.3" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.Loader != "fabric" || info.Side != SideClient {
		t.Fatalf("unexpected loader/side: %+v", info)
	}
	if len(info.Authors) != 2 || info.Authors[0] != "Alice" || info.Authors[1] != "Bob" {
		t.Fatalf("authors = %v", info.Authors)
	}
	if info.MinecraftVersion != ">=1.20.1" {
		t.Fatalf("mc = %q", info.MinecraftVersion)
	}
	if !info.ClientOnly() {
		t.Fatal("expected client-only")
	}
}

func TestInspectFabricClientEntrypointOnly(t *testing.T) {
	jar := makeJar(t, "shader.jar", map[string]string{
		"fabric.mod.json": `{"id":"shader","version":"1","entrypoints":{"client":["x"]}}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideClient {
		t.Fatalf("side = %s, want client", info.Side)
	}
}

func TestInspectForge(t *testing.T) {
	jar := makeJar(t, "forge-mod.jar", map[string]string{
		"META-INF/mods.toml": `modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="forgemod"
version="4.5.6"
displayName="Forge Mod"
authors="Carol, Dave"
[[dependencies.forgemod]]
modId="minecraft"
mandatory=true
versionRange="[1.20.1,1.21)"
side="BOTH"
`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Loader != "forge" || info.ModID != "forgemod" || info.Name != "Forge Mod" || info.Version != "4.5.6" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if len(info.Authors) != 2 {
		t.Fatalf("authors = %v", info.Authors)
	}
	if info.MinecraftVersion != "[1.20.1,1.21)" {
		t.Fatalf("mc = %q", info.MinecraftVersion)
	}
}

func TestInspectForgeMultipleModsBlocks(t *testing.T) {
	jar := makeJar(t, "multi.jar", map[string]string{
		"META-INF/mods.toml": `[[mods]]
modId="first"
displayName="First"
[[mods]]
modId="second"
displayName="Second"
[[dependencies.first]]
modId="minecraft"
versionRange="[1.20.1,1.21)"
`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModID != "first" || info.Name != "First" {
		t.Fatalf("first mod block was not used: %+v", info)
	}
	if info.MinecraftVersion != "[1.20.1,1.21)" {
		t.Fatalf("mc = %q; dependencies after a second [[mods]] block must still be read", info.MinecraftVersion)
	}
}

func TestInspectQuilt(t *testing.T) {
	jar := makeJar(t, "quilt.jar", map[string]string{
		"quilt.mod.json": `{
			"quilt_loader": {
				"id": "quiltmod",
				"version": "2.0.0",
				"metadata": {"name": "Quilt Mod"},
				"depends": [{"id": "minecraft", "versions": "1.20.x"}]
			},
			"minecraft": {"environment": "dedicated_server"}
		}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Loader != "quilt" || info.ModID != "quiltmod" || info.Side != SideServer {
		t.Fatalf("unexpected info: %+v", info)
	}
	if info.MinecraftVersion != "1.20.x" {
		t.Fatalf("mc = %q", info.MinecraftVersion)
	}
}

func TestInspectLegacyForge(t *testing.T) {
	jar := makeJar(t, "legacy.jar", map[string]string{
		"mcmod.info": `[{"modid":"legacy","name":"Legacy Mod","version":"1.0","authorList":["Eve"],"clientSideOnly":true}]`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Loader != "forge" || info.ModID != "legacy" || info.Side != SideClient {
		t.Fatalf("unexpected info: %+v", info)
	}
}

func TestInspectUnknownJar(t *testing.T) {
	jar := makeJar(t, "mystery-1.0.jar.disabled", map[string]string{"assets/something.txt": "x"})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModID != "" || info.Loader != "" {
		t.Fatalf("unexpected metadata: %+v", info)
	}
	if info.FileName != "mystery-1.0.jar.disabled" || info.Name != "mystery-1.0" {
		t.Fatalf("fallback name = %q / %q", info.FileName, info.Name)
	}
}
