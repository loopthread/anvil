package modmeta

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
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

// makeRawJar builds a jar from raw (possibly binary) entries.
func makeRawJar(t *testing.T, name string, entries map[string][]byte) string {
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
		if _, err := w.Write(content); err != nil {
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

// classFile builds a minimal class file whose only annotation is
// @Mod(value="example"[, dist=<dist>]). A nil dist means the dist element
// is absent (the annotation default, i.e. both sides). extraUTF8 entries
// are added to the constant pool unused, like stray Dist.CLIENT references
// in method bodies would be.
func classFile(t *testing.T, dist *string, extraUTF8 []string) []byte {
	t.Helper()
	type cpEntry struct {
		tag  byte
		data []byte
	}
	var cp []cpEntry
	utf8Idx := map[string]int{}
	addUTF8 := func(s string) int {
		if idx, ok := utf8Idx[s]; ok {
			return idx
		}
		var lenBuf [2]byte
		binary.BigEndian.PutUint16(lenBuf[:], uint16(len(s)))
		cp = append(cp, cpEntry{tag: 1, data: append(append([]byte{}, lenBuf[:]...), s...)})
		utf8Idx[s] = len(cp)
		return len(cp)
	}
	addU2 := func(tag byte, v int) int {
		var buf [2]byte
		binary.BigEndian.PutUint16(buf[:], uint16(v))
		cp = append(cp, cpEntry{tag: tag, data: buf[:]})
		return len(cp)
	}
	modDesc := addUTF8("Lnet/minecraftforge/fml/common/Mod;")
	_ = addUTF8("value")
	modIDIdx := addUTF8("example")
	distNameIdx := addUTF8("dist")
	distTypeIdx := addUTF8("Lnet/minecraftforge/api/distmarker/Dist;")
	var distConstIdx int
	if dist != nil {
		distConstIdx = addUTF8(*dist)
	}
	for _, s := range extraUTF8 {
		addUTF8(s)
	}
	thisIdx := addU2(7, addUTF8("ExampleMod"))
	superIdx := addU2(7, addUTF8("java/lang/Object"))
	attrNameIdx := addUTF8("RuntimeVisibleAnnotations")

	var ann bytes.Buffer
	u2 := func(b *bytes.Buffer, v int) {
		var buf [2]byte
		binary.BigEndian.PutUint16(buf[:], uint16(v))
		b.Write(buf[:])
	}
	u2(&ann, 1) // num_annotations
	u2(&ann, modDesc)
	pairs := 1
	if dist != nil {
		pairs++
	}
	u2(&ann, pairs)
	u2(&ann, utf8Idx["value"])
	ann.WriteByte('s')
	u2(&ann, modIDIdx)
	if dist != nil {
		u2(&ann, distNameIdx)
		ann.WriteByte('e')
		u2(&ann, distTypeIdx)
		u2(&ann, distConstIdx)
	}

	var out bytes.Buffer
	out.Write([]byte{0xCA, 0xFE, 0xBA, 0xBE})
	u2(&out, 0)  // minor
	u2(&out, 65) // major (Java 21)
	u2(&out, len(cp)+1)
	for _, e := range cp {
		out.WriteByte(e.tag)
		out.Write(e.data)
	}
	u2(&out, 0x0021) // public super
	u2(&out, thisIdx)
	u2(&out, superIdx)
	u2(&out, 0) // interfaces
	u2(&out, 0) // fields
	u2(&out, 0) // methods
	u2(&out, 1) // attributes
	u2(&out, attrNameIdx)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(ann.Len()))
	out.Write(lenBuf[:])
	out.Write(ann.Bytes())
	return out.Bytes()
}

func strPtr(s string) *string { return &s }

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

func TestInspectFabricEnvironmentStarClientEntrypointOnly(t *testing.T) {
	jar := makeJar(t, "star.jar", map[string]string{
		"fabric.mod.json": `{"id":"star","version":"1","environment":"*","entrypoints":{"client":["x"]}}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideClient {
		t.Fatalf("side = %s, want client (environment * with only a client entrypoint)", info.Side)
	}
}

func TestInspectFabricBothEntrypoints(t *testing.T) {
	jar := makeJar(t, "both.jar", map[string]string{
		"fabric.mod.json": `{"id":"bothmod","version":"1","environment":"*","entrypoints":{"main":["x"],"client":["y"]}}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideBoth {
		t.Fatalf("side = %s, want both", info.Side)
	}
}

func TestInspectFabricSingleStringEntrypoint(t *testing.T) {
	// Some mods write a bare string instead of a one-element array; that
	// must not discard the rest of the metadata.
	jar := makeJar(t, "single.jar", map[string]string{
		"fabric.mod.json": `{"id":"single","name":"Single","version":"1","entrypoints":{"client":"com.example.Client"}}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModID != "single" {
		t.Fatalf("mod id = %q, want single", info.ModID)
	}
	if info.Side != SideClient {
		t.Fatalf("side = %s, want client", info.Side)
	}
}

func TestInspectQuiltClientEntrypointOnly(t *testing.T) {
	jar := makeJar(t, "quiltclient.jar", map[string]string{
		"quilt.mod.json": `{
			"quilt_loader": {
				"id": "quiltclient",
				"version": "1.0.0",
				"entrypoints": {"client_init": ["com.example.Client"]}
			}
		}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideClient {
		t.Fatalf("side = %s, want client (client_init-only quilt mod)", info.Side)
	}
}

func TestInspectQuiltInitAndClientEntrypoints(t *testing.T) {
	jar := makeJar(t, "quiltboth.jar", map[string]string{
		"quilt.mod.json": `{
			"quilt_loader": {
				"id": "quiltboth",
				"version": "1.0.0",
				"entrypoints": {"init": "com.example.Main", "client_init": ["com.example.Client"]}
			}
		}`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideBoth {
		t.Fatalf("side = %s, want both", info.Side)
	}
}

func TestInspectForgeClientSideOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		file string
	}{
		{"forge", "META-INF/mods.toml"},
		{"neoforge", "META-INF/neoforge.mods.toml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jar := makeJar(t, tc.name+".jar", map[string]string{
				tc.file: `modLoader="javafml"
clientSideOnly=true
[[mods]]
modId="clientmod"
version="1.0"
displayName="Client Mod"
[[dependencies.clientmod]]
modId="minecraft"
mandatory=true
side="CLIENT"
`,
			})
			info, err := Inspect(jar)
			if err != nil {
				t.Fatal(err)
			}
			if info.ModID != "clientmod" {
				t.Fatalf("mod id = %q, want clientmod", info.ModID)
			}
			if info.Side != SideClient {
				t.Fatalf("side = %s, want client (clientSideOnly=true)", info.Side)
			}
		})
	}
}

func TestInspectForgeDependencySideAloneIsNotClientOnly(t *testing.T) {
	// A dependency's side says where the dependency must be present, not
	// where the mod itself runs, so it alone must not strip the mod.
	jar := makeJar(t, "dep.jar", map[string]string{
		"META-INF/mods.toml": `modLoader="javafml"
[[mods]]
modId="bothmod"
version="1.0"
[[dependencies.bothmod]]
modId="minecraft"
mandatory=true
side="CLIENT"
`,
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side == SideClient {
		t.Fatal("dependency side=CLIENT alone must not mark the mod client-only")
	}
}

func TestInspectForgeModAnnotationDistClient(t *testing.T) {
	jar := makeRawJar(t, "annot.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`modLoader="javafml"
[[mods]]
modId="example"
version="1.0"
`),
		"com/example/ExampleMod.class": classFile(t, strPtr("CLIENT"), nil),
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.Side != SideClient {
		t.Fatalf("side = %s, want client (@Mod(dist=Dist.CLIENT) only)", info.Side)
	}
}

func TestInspectForgeModAnnotationDefaultDistIsBoth(t *testing.T) {
	// A both-sides @Mod whose class merely references Dist.CLIENT in its
	// body (present here as an unused constant-pool entry) is not
	// client-only: only the annotation's dist element counts.
	jar := makeRawJar(t, "bothannot.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`modLoader="javafml"
[[mods]]
modId="example"
version="1.0"
`),
		"com/example/ExampleMod.class": classFile(t, nil, []string{"CLIENT", "Lnet/minecraftforge/api/distmarker/Dist;"}),
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ClientOnly() {
		t.Fatalf("side = %s, want not client-only (@Mod without dist defaults to both)", info.Side)
	}
}

func TestInspectForgeModAnnotationMixedDists(t *testing.T) {
	jar := makeRawJar(t, "mixed.jar", map[string][]byte{
		"META-INF/mods.toml": []byte(`modLoader="javafml"
[[mods]]
modId="example"
version="1.0"
`),
		"com/example/ClientMod.class": classFile(t, strPtr("CLIENT"), nil),
		"com/example/CommonMod.class": classFile(t, nil, nil),
	})
	info, err := Inspect(jar)
	if err != nil {
		t.Fatal(err)
	}
	if info.ClientOnly() {
		t.Fatalf("side = %s, want not client-only (one @Mod defaults to both)", info.Side)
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
