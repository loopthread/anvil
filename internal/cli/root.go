package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/loopthread/anvil/internal/cli/commands"
	"github.com/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

// Version is the application version printed by `anvil version`. Release
// builds stamp it via -ldflags "-X github.com/loopthread/anvil/internal/cli.Version=<tag>".
var Version = "0.1.0-dev"

var rootCmd = &cobra.Command{
	Use:     "anvil",
	Short:   "Anvil — Minecraft server manager",
	Version: Version,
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
	rootCmd.AddCommand(commands.WebCmd)
}

func Execute() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Restore default signal handling once cancelled, so a second Ctrl+C can
	// always force quit a stuck operation.
	go func() {
		<-ctx.Done()
		stop()
	}()
	rootCmd.SetContext(ctx)
	var stopProgress func()
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		// skip init for version/help maybe, but init is cheap
		if err := state.Init(state.DataDir); err != nil {
			return err
		}
		stopProgress = startProgressRenderer(os.Stderr, state.Events)
		return nil
	}
	err := rootCmd.Execute()
	if stopProgress != nil {
		stopProgress()
	}
	return err
}

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("anvil", rootCmd.Version)
	},
}
