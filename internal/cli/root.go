package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"

	"github.com/loopthread/anvil/internal/cli/commands"
	"github.com/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

// Version is the application version printed by `anvil version`. Release
// builds stamp it via -ldflags "-X github.com/loopthread/anvil/internal/cli.Version=<tag>".
var Version = "0.1.0-dev"

// Commit is the source commit the binary was built from, stamped at release
// time via -ldflags "-X github.com/loopthread/anvil/internal/cli.Commit=<sha>"
// (scripts/release.sh). It must stay a plain string var: a computed
// initializer would run at startup and overwrite the ldflags stamp.
var Commit string

// EffectiveCommit returns the stamped commit, falling back to the VCS
// revision embedded in local builds (release builds use -buildvcs=false).
func EffectiveCommit() string {
	if Commit != "" {
		return Commit
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}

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
	rootCmd.AddCommand(commands.UpdateCmd)
	rootCmd.AddCommand(commands.InstanceCmd)
	rootCmd.AddCommand(commands.JavaCmd)
	rootCmd.AddCommand(commands.ModpackCmd)
	rootCmd.AddCommand(commands.WebCmd)
}

// Help prints the root command's help. Headless builds use it for a bare
// `anvil` invocation, which has no GUI to open.
func Help() error {
	return rootCmd.Help()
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
		state.AppVersion = Version
		state.AppCommit = EffectiveCommit()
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

var versionVerbose bool

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("anvil", rootCmd.Version)
		if versionVerbose {
			if c := EffectiveCommit(); c != "" {
				fmt.Println("commit", c)
			}
		}
	},
}

func init() {
	versionCmd.Flags().BoolVar(&versionVerbose, "verbose", false, "Also print the source commit")
}
