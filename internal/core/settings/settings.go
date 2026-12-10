// Package settings loads and saves Anvil's global configuration
// (config.toml in the data directory).
package settings

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/loopthread/anvil/internal/core/fsutil"
)

// Settings is the global configuration. It is stored as a flat TOML document.
type Settings struct {
	DefaultPort      int
	DefaultMemoryMB  int
	DefaultLoader    string
	DefaultMCVersion string
	// JarCacheMB is the size budget of the shared server-jar cache in MiB.
	JarCacheMB       int
	CheckJavaUpdates bool
	CheckAppUpdates  bool
	UpdateChannel    string // "stable" or "unstable" (see core/update)
}

// DefaultJarCacheMB is the default server-jar cache budget: enough for a
// handful of server jars and installers, small enough to be unremarkable.
const DefaultJarCacheMB = 2048

var loaders = []string{"vanilla", "fabric", "quilt", "forge", "neoforge"}

// Defaults returns the settings used when nothing is configured.
func Defaults() Settings {
	return Settings{
		DefaultPort:      25565,
		DefaultMemoryMB:  2048,
		DefaultLoader:    "vanilla",
		JarCacheMB:       DefaultJarCacheMB,
		CheckJavaUpdates: true,
		CheckAppUpdates:  true,
		UpdateChannel:    "stable",
	}
}

// Normalize clamps values into usable ranges.
func (s Settings) Normalize() Settings {
	// RCON listens 10 ports above the game port, so the default must leave
	// room for it (same limit as instance creation).
	if s.DefaultPort < 1 || s.DefaultPort > 65525 {
		s.DefaultPort = 25565
	}
	if s.DefaultMemoryMB < 512 {
		s.DefaultMemoryMB = 2048
	}
	// A cache budget of zero would mean "keep nothing", which reads as broken
	// rather than useful; fall back to the default instead.
	if s.JarCacheMB < 1 {
		s.JarCacheMB = DefaultJarCacheMB
	}
	if s.JarCacheMB > 51200 {
		s.JarCacheMB = 51200 // 50 GiB
	}
	validLoader := false
	for _, l := range loaders {
		if s.DefaultLoader == l {
			validLoader = true
			break
		}
	}
	if !validLoader {
		s.DefaultLoader = "vanilla"
	}
	s.DefaultMCVersion = strings.TrimSpace(s.DefaultMCVersion)
	switch strings.ToLower(strings.TrimSpace(s.UpdateChannel)) {
	case "unstable":
		s.UpdateChannel = "unstable"
	default:
		s.UpdateChannel = "stable"
	}
	return s
}

// Load reads path, returning defaults when it does not exist. Unknown keys are
// ignored.
func Load(path string) (Settings, error) {
	s := Defaults()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return s, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		key, raw, ok := parseLine(line)
		if !ok {
			continue
		}
		switch key {
		case "default_port":
			if v, err := strconv.Atoi(raw); err == nil {
				s.DefaultPort = v
			}
		case "default_memory_mb":
			if v, err := strconv.Atoi(raw); err == nil {
				s.DefaultMemoryMB = v
			}
		case "default_loader":
			if v, ok := parseString(raw); ok {
				s.DefaultLoader = v
			}
		case "default_mc_version":
			if v, ok := parseString(raw); ok {
				s.DefaultMCVersion = v
			}
		case "jar_cache_mb":
			if v, err := strconv.Atoi(raw); err == nil {
				s.JarCacheMB = v
			}
		case "check_java_updates":
			switch raw {
			case "true":
				s.CheckJavaUpdates = true
			case "false":
				s.CheckJavaUpdates = false
			}
		case "check_app_updates":
			switch raw {
			case "true":
				s.CheckAppUpdates = true
			case "false":
				s.CheckAppUpdates = false
			}
		case "update_channel":
			if v, ok := parseString(raw); ok {
				s.UpdateChannel = v
			}
		}
	}
	return s.Normalize(), nil
}

// Save writes the settings to path.
func (s Settings) Save(path string) error {
	s = s.Normalize()
	var b strings.Builder
	b.WriteString("# Anvil settings. Managed by the Settings page.\n")
	fmt.Fprintf(&b, "default_port = %d\n", s.DefaultPort)
	fmt.Fprintf(&b, "default_memory_mb = %d\n", s.DefaultMemoryMB)
	fmt.Fprintf(&b, "default_loader = %s\n", quote(s.DefaultLoader))
	fmt.Fprintf(&b, "default_mc_version = %s\n", quote(s.DefaultMCVersion))
	fmt.Fprintf(&b, "jar_cache_mb = %d\n", s.JarCacheMB)
	fmt.Fprintf(&b, "check_java_updates = %t\n", s.CheckJavaUpdates)
	fmt.Fprintf(&b, "check_app_updates = %t\n", s.CheckAppUpdates)
	fmt.Fprintf(&b, "update_channel = %s\n", quote(s.UpdateChannel))
	return fsutil.WriteFileAtomic(path, []byte(b.String()), 0o644)
}

// parseLine splits "key = value # comment" into its parts.
func parseLine(line string) (key, raw string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	idx := strings.Index(line, "=")
	if idx < 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:idx])
	raw = strings.TrimSpace(line[idx+1:])
	if cut := indexUnquoted(raw, '#'); cut >= 0 {
		raw = strings.TrimSpace(raw[:cut])
	}
	if key == "" || raw == "" {
		return "", "", false
	}
	return key, raw, true
}

func indexUnquoted(s string, want byte) int {
	inString := false
	escaped := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case escaped:
			escaped = false
		case c == '\\' && inString:
			escaped = true
		case c == '"':
			inString = !inString
		case c == want && !inString:
			return i
		}
	}
	return -1
}

// parseString decodes a TOML basic string. It only accepts double-quoted
// values; everything else is rejected.
func parseString(raw string) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", false
	}
	v, err := strconv.Unquote(raw)
	if err != nil {
		return "", false
	}
	return v, true
}

// quote encodes a TOML basic string.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04X`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
