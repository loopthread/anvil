package commands

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/loopthread/anvil/internal/state"
	"github.com/loopthread/anvil/internal/web"

	"github.com/spf13/cobra"
)

// WebCmd serves the browser UI over HTTP.
var WebCmd = &cobra.Command{
	Use:   "web",
	Short: "Serve the Anvil web UI",
	Long: `Serve the Anvil web UI over HTTP.

The login token comes from --token, then ANVIL_WEB_TOKEN, then a generated
token saved as web-token in the Anvil data directory. The server listens on
loopback by default; pass --addr to expose it on the network.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		addr, _ := cmd.Flags().GetString("addr")
		assets, _ := cmd.Flags().GetString("assets")
		override, _ := cmd.Flags().GetString("token")

		token, generated, err := resolveWebToken(override)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Anvil web UI: http://%s\n", addr)
		fmt.Fprintf(os.Stderr, "Web token: %s\n", token)
		if generated {
			fmt.Fprintf(os.Stderr, "Token saved to %s\n", webTokenPath())
		}
		if !isLoopbackAddr(addr) {
			fmt.Fprintf(os.Stderr, "Warning: listening on %s, not loopback; anyone who can reach it and knows the token can manage your servers.\n", addr)
		}
		return web.Serve(cmd.Context(), web.Options{Addr: addr, Token: token, AssetsDir: assets})
	},
}

func init() {
	WebCmd.Flags().String("addr", "127.0.0.1:8080", "Listen address for the web UI")
	WebCmd.Flags().String("token", "", "Login token (default: $ANVIL_WEB_TOKEN, else a generated token saved in the data dir)")
	WebCmd.Flags().String("assets", "frontend/dist", "Frontend build directory, used when the binary has no embedded assets")
}

// resolveWebToken picks the login token: explicit flag, environment, a token
// saved by an earlier run, or a fresh random one.
func resolveWebToken(override string) (token string, generated bool, err error) {
	if t := strings.TrimSpace(override); t != "" {
		return t, false, nil
	}
	if t := strings.TrimSpace(os.Getenv("ANVIL_WEB_TOKEN")); t != "" {
		return t, false, nil
	}
	path := webTokenPath()
	if b, err := os.ReadFile(path); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" {
			return t, false, nil
		}
	}
	token, err = web.NewToken()
	if err != nil {
		return "", false, err
	}
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		return "", false, fmt.Errorf("save web token: %w", err)
	}
	return token, true, nil
}

func webTokenPath() string {
	return filepath.Join(state.Paths.DataDir, "web-token")
}

// isLoopbackAddr reports whether addr only listens on the local machine.
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return host == "localhost"
}
