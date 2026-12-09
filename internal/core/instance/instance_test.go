package instance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequiredJava(t *testing.T) {
	cases := map[string]int{
		"1.16.5":  8,
		"1.18.2":  17,
		"1.20.1":  17,
		"1.20.4":  17,
		"1.21.1":  21,
		"1.21.11": 21,
		"26.1":    25,
		"26.3":    25,
	}
	for version, want := range cases {
		if got := RequiredJava(version); got != want {
			t.Errorf("RequiredJava(%q) = %d, want %d", version, got, want)
		}
	}
}

func TestCmpVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.21", "1.21.1", -1},
		{"1.21.1", "1.21", 1},
		{"26.3", "1.21.11", 1},
		{"26", "26.0", 0},
		{"1.20.5", "1.17", 1},
	}
	for _, c := range cases {
		if got := cmpVersion(c.a, c.b); got != c.want {
			t.Errorf("cmpVersion(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSlug(t *testing.T) {
	cases := map[string]string{
		"My Server":   "my-server",
		"  hello__x ": "hello-x",
		"Ünïcode":     "ncode",
		"---":         "",
	}
	for in, want := range cases {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParsePlayerList(t *testing.T) {
	cases := []struct {
		raw     string
		online  int
		max     int
		players []string
	}{
		{"There are 2 of 20 players online: alice, bob", 2, 20, []string{"alice", "bob"}},
		{"There are 1 of a max of 10 players online: alice", 1, 10, []string{"alice"}},
		{"There are 0 of 20 players online:", 0, 20, []string{}},
		{"There are 0 of a max of 20 players online: ", 0, 20, []string{}},
		{"unexpected output", 0, 0, []string{}},
	}
	for _, c := range cases {
		got := parsePlayerList(c.raw)
		if got.Raw != c.raw || got.Online != c.online || got.Max != c.max {
			t.Errorf("parsePlayerList(%q) = %+v", c.raw, got)
		}
		if len(got.Players) != len(c.players) {
			t.Errorf("parsePlayerList(%q) players = %v, want %v", c.raw, got.Players, c.players)
			continue
		}
		for i := range c.players {
			if got.Players[i] != c.players[i] {
				t.Errorf("parsePlayerList(%q) players = %v, want %v", c.raw, got.Players, c.players)
			}
		}
		if got.Players == nil {
			t.Errorf("parsePlayerList(%q) returned nil players; the JSON should be []", c.raw)
		}
	}
}

func TestCreateRequestValidation(t *testing.T) {
	m := &Manager{}
	cases := []struct {
		name string
		req  CreateRequest
	}{
		{"missing name", CreateRequest{MCVersion: "1.20.1"}},
		{"missing mc version", CreateRequest{Name: "x"}},
		{"unsupported loader", CreateRequest{Name: "x", MCVersion: "1.20.1", Loader: LoaderKind("bedrock")}},
		{"negative port", CreateRequest{Name: "x", MCVersion: "1.20.1", Port: -1}},
		{"port too high for rcon", CreateRequest{Name: "x", MCVersion: "1.20.1", Port: 65526}},
		{"negative memory", CreateRequest{Name: "x", MCVersion: "1.20.1", MemoryMB: -1}},
	}
	for _, c := range cases {
		if _, err := m.CreateWith(context.Background(), c.req, nil); err == nil {
			t.Errorf("%s: expected an error", c.name)
		}
	}
}

func TestNeoForgeVersionPrefix(t *testing.T) {
	cases := map[string]string{
		"1.21":   "21.0",
		"1.21.1": "21.1",
		"1.20.2": "20.2",
		"1.20.6": "20.6",
		"26.1":   "26.1.0",
		"26.1.2": "26.1.2",
	}
	for mc, want := range cases {
		if got := neoforgeVersionPrefix(mc); got != want {
			t.Errorf("neoforgeVersionPrefix(%q) = %q, want %q", mc, got, want)
		}
	}
}

func TestLoaderArgsFile(t *testing.T) {
	dir := t.TempDir()
	lib := filepath.Join(dir, "libraries", "net", "neoforged", "neoforge", "21.1.80")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	name := "unix_args.txt"
	if os.PathSeparator == '\\' {
		name = "win_args.txt"
	}
	argsPath := filepath.Join(lib, name)
	content := "--add-opens java.base/java.lang.invoke=ALL-UNNAMED\n-classpath\nlibraries/a.jar;libraries/b.jar\n-p /opt/My Server/libs\n-Dexample.home=/opt/example\nnet.neoforged.fml.startup.Server\n"
	if err := os.WriteFile(argsPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := loaderArgsFile(dir); got != argsPath {
		t.Fatalf("loaderArgsFile = %q, want %q", got, argsPath)
	}
	args, err := readArgsFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--add-opens", "java.base/java.lang.invoke=ALL-UNNAMED", "-classpath", "libraries/a.jar;libraries/b.jar", "-p", "/opt/My Server/libs", "-Dexample.home=/opt/example", "net.neoforged.fml.startup.Server"}
	if len(args) != len(want) {
		t.Fatalf("args = %v, want %v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("args = %v, want %v", args, want)
		}
	}
}

func TestPreferLoaderVersion(t *testing.T) {
	if !preferLoaderVersion("0.24.0", "0.25.0-beta.3") {
		t.Error("a release should win over a higher prerelease")
	}
	if !preferLoaderVersion("0.25.0-beta.3", "0.25.0-beta.1") {
		t.Error("the higher prerelease should win")
	}
	if preferLoaderVersion("0.20.0", "0.24.0") {
		t.Error("the lower release should lose")
	}
}

func TestManagedServerPropertiesSanitizesMOTD(t *testing.T) {
	props := ManagedServerProperties(Instance{Name: "line one\r\nline two", Port: 25565, RCONPort: 25575, RCONPassword: "x"})
	motd := ""
	for _, kv := range props {
		if kv[0] == "motd" {
			motd = kv[1]
		}
	}
	if motd != "line one  line two" {
		t.Fatalf("motd = %q", motd)
	}
}

func TestWriteServerPropertiesMerges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "server.properties")
	existing := "difficulty=hard\nmotd=old\nserver-port=1\nlevel-name=world\n"
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	in := Instance{Name: "Test", Port: 25570, RCONPort: 25580, RCONPassword: "secret"}
	if err := WriteServerProperties(dir, in); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	for _, want := range []string{
		"server-port=25570",
		"rcon.port=25580",
		"rcon.password=secret",
		"enable-rcon=true",
		"motd=Test",
		"difficulty=hard",
		"level-name=world",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("server.properties missing %q:\n%s", want, content)
		}
	}
	if strings.Count(content, "motd=") != 1 || strings.Contains(content, "motd=old") {
		t.Errorf("motd not replaced exactly once:\n%s", content)
	}
	if _, err := os.Stat(filepath.Join(dir, "eula.txt")); err != nil {
		t.Errorf("eula.txt not written: %v", err)
	}
}
