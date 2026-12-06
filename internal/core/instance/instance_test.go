package instance

import (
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
