package cli

import (
	"database/sql"
	"fmt"
	"os"

	"codeberg.org/loopthread/anvil/internal/cli/commands"
	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/store"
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
}

func Execute() error {
	if err := prepare(); err != nil {
		return err
	}
	return rootCmd.Execute()
}

func prepare() error {
	dir, err := config.ResolveDataDir(state.DataDir)
	if err != nil {
		return err
	}
	paths, err := config.NewPaths(dir)
	if err != nil {
		return err
	}
	state.Paths = paths
	db, err := store.Open(paths.DB)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	state.DB = db
	_ = sql.Open
	_ = os.Args
	return nil
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("anvil 0.1.0-dev")
	},
}
