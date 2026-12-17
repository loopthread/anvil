package commands

import (
	"errors"
	"fmt"
	"strings"

	"github.com/loopthread/anvil/internal/core/update"
	"github.com/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

var UpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update Anvil itself",
	Long: `Check GitHub Releases for a newer Anvil and install it.

The channel follows the update_channel setting (stable or unstable); use
--channel to override for one run. Raw binaries are replaced in place after
checksum verification. Packaged installs (the Windows installer, a macOS
.dmg/.app, a Linux AppImage, Docker) are only reported, with a link to the
release. Restart Anvil afterwards to run the new binary.

With --check, only report whether an update is available.`,
	RunE: runUpdate,
}

var (
	updateCheckOnly bool
	updateChannel   string
)

func init() {
	UpdateCmd.Flags().BoolVar(&updateCheckOnly, "check", false, "Only report whether an update is available")
	UpdateCmd.Flags().StringVar(&updateChannel, "channel", "", "Channel to check: stable or unstable (default: the update_channel setting)")
}

func runUpdate(cmd *cobra.Command, args []string) error {
	channel := state.Settings.UpdateChannel
	if updateChannel != "" {
		switch strings.ToLower(strings.TrimSpace(updateChannel)) {
		case update.ChannelStable, update.ChannelUnstable:
			channel = strings.ToLower(strings.TrimSpace(updateChannel))
		default:
			return fmt.Errorf("unknown update channel %q (want stable or unstable)", updateChannel)
		}
	}
	channel = update.NormalizeChannel(channel)

	st, err := state.Update.Check(cmd.Context(), channel, true)
	if err != nil {
		return err
	}

	if !st.Available {
		fmt.Printf("Anvil %s is up to date on the %s channel.\n", st.CurrentVersion, channel)
		return nil
	}
	fmt.Printf("Anvil %s available (channel: %s, you have %s).\n", st.LatestVersion, channel, st.CurrentVersion)
	if updateCheckOnly {
		printUpdateInstallHint(st)
		return nil
	}

	st, err = state.Update.Apply(cmd.Context(), channel)
	if err != nil {
		if errors.Is(err, update.ErrNotSelfInstall) {
			printUpdateInstallHint(st)
			return nil
		}
		return err
	}
	if st.Available && st.SelfInstall {
		fmt.Printf("Updated to %s. Restart Anvil to use the new binary.\n", st.LatestVersion)
	} else if !st.Available {
		fmt.Printf("Anvil %s is up to date on the %s channel.\n", st.CurrentVersion, channel)
	}
	return nil
}

func printUpdateInstallHint(st update.Status) {
	if st.SelfInstall {
		fmt.Println("Run `anvil update` to install it.")
		return
	}
	fmt.Printf("This install updates via %s: %s\n", st.Method, st.Reason)
	if st.LatestURL != "" {
		fmt.Printf("Release page: %s\n", st.LatestURL)
	}
}
