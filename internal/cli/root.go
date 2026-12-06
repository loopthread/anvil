package cli

import (
	"fmt"

	"codeberg.org/loopthread/anvil/internal/cli/commands"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:     "anvil",
	Short:   "Anvil — Minecraft server manager",
	Version: "0.1.0-dev",
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

func init() {
	rootCmd.PersistentFlags().StringVar(&state.DataDir, "data-dir", "", "Override Anvil data directory")
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(commands.InstanceCmd)
	rootCmd.AddCommand(commands.JavaCmd)
	rootCmd.AddCommand(commands.ModpackCmd)
}

func Execute() error {
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		// skip init for version/help maybe, but init is cheap
		return state.Init(state.DataDir)
	}
	return rootCmd.Execute()
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("anvil", rootCmd.Version)
	},
}
