package instance

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EULAURL is the canonical Minecraft end user license agreement. It is shown
// wherever the operator is asked to accept it.
const EULAURL = "https://aka.ms/MinecraftEULA"

// ErrEULANotAccepted is returned when an instance would be started although
// its operator has not accepted the Minecraft EULA.
var ErrEULANotAccepted = errors.New("the Minecraft EULA has not been accepted")

// eulaPath is where the server itself looks for the operator's acceptance.
func eulaPath(serverDir string) string { return filepath.Join(serverDir, "eula.txt") }

// EULAFileAccepted reports whether eula.txt already records an acceptance.
// The file is what the server reads, so an operator who accepted by editing it
// is not asked again.
func EULAFileAccepted(serverDir string) bool {
	data, err := os.ReadFile(eulaPath(serverDir))
	if err != nil {
		return false
	}
	accepted := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "eula") {
			continue
		}
		// Java properties give the last duplicate key precedence.
		accepted = strings.EqualFold(strings.TrimSpace(value), "true")
	}
	return accepted
}

// WriteEULA records the operator's decision in eula.txt. Anvil only writes
// eula=true after an explicit acceptance (see Manager.AcceptEULA); it is never
// implied by creating an instance.
func WriteEULA(serverDir string, accepted bool) error {
	status := "false"
	if accepted {
		status = "true"
	}
	content := fmt.Sprintf(
		"# Minecraft EULA: %s\n"+
			"# Anvil sets this only after you accept the EULA in the app or with\n"+
			"# `anvil instance accept-eula`. You may also edit it yourself.\n"+
			"eula=%s\n", EULAURL, status)
	return os.WriteFile(eulaPath(serverDir), []byte(content), 0o644)
}
