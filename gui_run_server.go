//go:build server

package main

import (
	"fmt"
	"os"

	"github.com/loopthread/anvil/internal/cli"
)

func runGUI() {
	// A headless build has no window to open: a bare `anvil` means the same
	// thing as `anvil --help`, not an error.
	if err := cli.Help(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
