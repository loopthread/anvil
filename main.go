package main

import (
	"fmt"
	"os"

	"codeberg.org/loopthread/anvil/internal/cli"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] != "gui" {
		if err := cli.Execute(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}

	// Explicit `gui` subcommand: drop it and launch the GUI.
	if len(os.Args) > 1 && os.Args[1] == "gui" {
		os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
	}

	runGUI()
}
