//go:build server

package main

import (
	"fmt"
	"os"
)

func runGUI() {
	fmt.Fprintln(os.Stderr, "GUI is not available in server builds. Use the CLI subcommands.")
	os.Exit(1)
}
