package commands

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

var InstanceCmd = &cobra.Command{
	Use:   "instance",
	Short: "Manage server instances",
}

func init() {
	InstanceCmd.AddCommand(instanceListCmd)
	InstanceCmd.AddCommand(instanceCreateCmd)
	InstanceCmd.AddCommand(instanceStartCmd)
	InstanceCmd.AddCommand(acceptEULACmd)
	InstanceCmd.AddCommand(instanceSetRCONCmd)
	InstanceCmd.AddCommand(instanceStopCmd)
	InstanceCmd.AddCommand(instanceRestartCmd)
	InstanceCmd.AddCommand(instanceDeleteCmd)
	InstanceCmd.AddCommand(instanceSendCmd)
	InstanceCmd.AddCommand(instanceLogsCmd)
	InstanceCmd.AddCommand(instanceConsoleCmd)
	InstanceCmd.AddCommand(instanceBackupCmd)
	InstanceCmd.AddCommand(instanceRestoreCmd)
	InstanceCmd.AddCommand(instancePlayersCmd)
	InstanceCmd.AddCommand(instanceRCONCmd)
	InstanceCmd.AddCommand(instanceCrashLogsCmd)
	InstanceCmd.AddCommand(instanceBackupsCmd)
	InstanceCmd.AddCommand(instancePropsCmd)
}

var instanceListCmd = &cobra.Command{
	Use:   "list",
	Short: "List instances",
	RunE: func(cmd *cobra.Command, args []string) error {
		list, err := state.Inst.List()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("No instances.")
			return nil
		}
		for _, in := range list {
			fmt.Printf("%s\t%s\t%s\t%s\tport=%d\n", in.ID, in.Name, in.MCVersion, in.Loader, in.Port)
		}
		return nil
	},
}

var (
	createName          string
	createMC            string
	createLoader        string
	createLoaderVersion string
	createPort          int
	createMemory        int
	createAcceptEULA    bool
	createDisableRCON   bool
)

var instanceCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new server instance",
	Long: `Create a new server instance.

Minecraft requires the operator to accept its end user license agreement
(https://aka.ms/MinecraftEULA) before a server may run. Pass --accept-eula to
accept it now, or accept it later with ` + "`anvil instance accept-eula`" + `.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		in, err := state.Inst.Create(cmd.Context(), instance.CreateRequest{
			Name:          createName,
			MCVersion:     createMC,
			Loader:        instance.LoaderKind(createLoader),
			LoaderVersion: createLoaderVersion,
			Port:          createPort,
			MemoryMB:      createMemory,
			AcceptEULA:    createAcceptEULA,
			DisableRCON:   createDisableRCON,
		})
		if err != nil {
			return err
		}
		fmt.Printf("Created instance %s (%s)\n", in.ID, in.Name)
		if in.EULAAcceptedAt.IsZero() {
			fmt.Printf("The Minecraft EULA has not been accepted yet; run `anvil instance accept-eula %s` before starting.\n", in.ID)
		}
		return nil
	},
}

func init() {
	instanceCreateCmd.Flags().StringVar(&createName, "name", "", "Instance name")
	instanceCreateCmd.Flags().StringVar(&createMC, "mc", "", "Minecraft version")
	instanceCreateCmd.Flags().StringVar(&createLoader, "loader", "vanilla", "Loader: vanilla|fabric|quilt|forge|neoforge")
	instanceCreateCmd.Flags().StringVar(&createLoaderVersion, "loader-version", "", "Loader version (optional)")
	instanceCreateCmd.Flags().IntVar(&createPort, "port", 25565, "Server port")
	instanceCreateCmd.Flags().IntVar(&createMemory, "memory", 2048, "Memory MB")
	instanceCreateCmd.Flags().BoolVar(&createAcceptEULA, "accept-eula", false, "Accept the Minecraft EULA (https://aka.ms/MinecraftEULA) for this instance")
	instanceCreateCmd.Flags().BoolVar(&createDisableRCON, "no-rcon", false, "Do not enable RCON (player management and remote stop need it)")
	_ = instanceCreateCmd.MarkFlagRequired("name")
	_ = instanceCreateCmd.MarkFlagRequired("mc")
}

func init() {
	instanceStartCmd.Flags().BoolVar(&startAcceptEULA, "accept-eula", false, "Accept the Minecraft EULA (https://aka.ms/MinecraftEULA) before starting")
}

var instanceSetRCONCmd = &cobra.Command{
	Use:   "set-rcon [id] on|off",
	Short: "Enable or disable an instance's RCON console",
	Long: `Enable or disable RCON for an instance. Vanilla RCON always listens on every
interface, so disabling it is the only way to keep the port closed. Player
management and RCON commands need it; a server started by another Anvil process
is then stopped with a signal instead. The change applies on the next start.`,
	Args: cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		enabled, err := parseOnOff(args[1])
		if err != nil {
			return err
		}
		in, err := state.Inst.SetRCONEnabled(args[0], enabled)
		if err != nil {
			return err
		}
		label := "disabled"
		if in.RCONEnabled {
			label = "enabled"
		}
		fmt.Printf("RCON %s for %s; restart the server to apply.\n", label, in.ID)
		return nil
	},
}

// parseOnOff accepts the spellings people type for a boolean flag.
func parseOnOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "true", "yes", "enable", "enabled":
		return true, nil
	case "off", "false", "no", "disable", "disabled":
		return false, nil
	}
	return false, fmt.Errorf("expected on or off, got %q", v)
}

var acceptEULACmd = &cobra.Command{
	Use:   "accept-eula [id]",
	Short: "Accept the Minecraft EULA for an instance",
	Long: `Accept the Minecraft EULA (https://aka.ms/MinecraftEULA) on behalf of the
server's operator. Anvil never accepts it for you.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		in, err := state.Inst.AcceptEULA(args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Accepted the Minecraft EULA for %s at %s\n",
			in.ID, in.EULAAcceptedAt.Format("2006-01-02 15:04 MST"))
		return nil
	},
}

var startAcceptEULA bool

var instanceStartCmd = &cobra.Command{
	Use:   "start [id]",
	Short: "Start an instance (foreground)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		if startAcceptEULA {
			if _, err := state.Inst.AcceptEULA(id); err != nil {
				return err
			}
		}
		if err := state.Inst.Start(context.WithoutCancel(cmd.Context()), id); err != nil {
			return err
		}
		fmt.Println("Started", id, "(Ctrl+C to stop)")
		done := make(chan struct{})
		go followLogs(id, done)
		// signal handling
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sigCh
			fmt.Println("\nStopping...")
			// Give a second Ctrl+C back its default meaning (force quit)
			// while the graceful stop below is running.
			signal.Stop(sigCh)
			if err := state.Inst.Stop(id); err != nil {
				fmt.Fprintln(os.Stderr, "stop:", err)
			}
		}()
		for state.Inst.Status(id).Running {
			time.Sleep(500 * time.Millisecond)
		}
		time.Sleep(600 * time.Millisecond) // let the follower print the final lines
		close(done)
		if st := state.Inst.Status(id); st.HasExited && st.ExitCode != 0 {
			fmt.Printf("Instance exited with code %d\n", st.ExitCode)
		}
		fmt.Println("Instance stopped.")
		return nil
	},
}

var instanceStopCmd = &cobra.Command{
	Use:   "stop [id]",
	Short: "Stop an instance",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := state.Inst.Stop(args[0]); err != nil {
			return err
		}
		fmt.Println("Stopped", args[0])
		return nil
	},
}

var instanceRestartCmd = &cobra.Command{
	Use:   "restart [id]",
	Short: "Restart an instance",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := state.Inst.Restart(cmd.Context(), args[0]); err != nil {
			return err
		}
		fmt.Println("Restarted", args[0])
		return nil
	},
}

var instanceDeleteCmd = &cobra.Command{
	Use:   "delete [id]",
	Short: "Delete an instance",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		deleteFiles := true
		if err := state.Inst.Delete(args[0], deleteFiles); err != nil {
			return err
		}
		fmt.Println("Deleted", args[0])
		return nil
	},
}

var instanceSendCmd = &cobra.Command{
	Use:   "send [id] [command...]",
	Short: "Send a command to a running instance",
	Args:  cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		command := strings.Join(args[1:], " ")
		if err := state.Inst.SendCommand(args[0], command); err != nil {
			return err
		}
		fmt.Println("Sent")
		return nil
	},
}

var instanceLogsCmd = &cobra.Command{
	Use:   "logs [id]",
	Short: "Show recent logs",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		for _, l := range state.Inst.Logs(args[0], 100) {
			fmt.Println(l)
		}
		return nil
	},
}

var instanceBackupCmd = &cobra.Command{
	Use:   "backup [id]",
	Short: "Create a world backup for an instance",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		bk, err := state.Backup.Create(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Created backup %s (%d bytes)\n", bk.ID, bk.Size)
		return nil
	},
}

var restoreFile string

var instanceRestoreCmd = &cobra.Command{
	Use:   "restore [id]",
	Short: "Restore an instance from a backup zip",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if restoreFile == "" {
			// use latest
			bks, err := state.Backup.List(args[0])
			if err != nil || len(bks) == 0 {
				return fmt.Errorf("no backups found")
			}
			restoreFile = bks[0].Path
		}
		if err := state.Backup.Restore(cmd.Context(), args[0], restoreFile); err != nil {
			return err
		}
		fmt.Println("Restored", args[0], "from", restoreFile)
		return nil
	},
}

func init() {
	instanceRestoreCmd.Flags().StringVar(&restoreFile, "file", "", "Backup zip path (default: latest)")
}

var instancePlayersCmd = &cobra.Command{
	Use:   "players [id]",
	Short: "List online players",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		pl, err := state.Inst.Players(args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Online: %d/%d\n", pl.Online, pl.Max)
		for _, p := range pl.Players {
			fmt.Println(" -", p)
		}
		return nil
	},
}

var instanceRCONCmd = &cobra.Command{
	Use:   "rcon [id] [command...]",
	Short: "Run an RCON command",
	Args:  cobra.MinimumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		command := strings.Join(args[1:], " ")
		out, err := state.Inst.RCONCommand(args[0], command)
		if err != nil {
			return err
		}
		fmt.Println(out)
		return nil
	},
}

var instanceBackupsCmd = &cobra.Command{
	Use:   "backups [id]",
	Short: "List backups",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		bks, err := state.Backup.List(args[0])
		if err != nil {
			return err
		}
		for _, b := range bks {
			fmt.Printf("%s\t%d bytes\n", b.ID, b.Size)
		}
		if len(bks) == 0 {
			fmt.Println("No backups.")
		}
		return nil
	},
}
var instanceCrashLogsCmd = &cobra.Command{
	Use:   "crashlogs [id]",
	Short: "List crash report files",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		files, err := state.Inst.CrashReports(args[0])
		if err != nil {
			return err
		}
		for _, f := range files {
			fmt.Println(f)
		}
		if len(files) == 0 {
			fmt.Println("No crash reports.")
		}
		return nil
	},
}
var instanceConsoleCmd = &cobra.Command{
	Use:   "console [id]",
	Short: "Attach to instance console (tail logs; type commands)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		// Tail the persisted log; commands go through RCON/stdin below.
		done := make(chan struct{})
		go followLogs(id, done)
		// read stdin lines
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "exit" {
				close(done)
				return nil
			}
			if err := state.Inst.SendCommand(id, line); err != nil {
				fmt.Fprintln(os.Stderr, "error:", err)
			}
		}
		close(done)
		return nil
	},
}

var instancePropsCmd = &cobra.Command{
	Use:   "props",
	Short: "Read and edit server.properties",
}

var instancePropsGetCmd = &cobra.Command{
	Use:   "get [id] [key]",
	Short: "Show server.properties entries",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		doc, err := state.Inst.ReadServerProperties(args[0])
		if err != nil {
			return err
		}
		if len(args) == 2 {
			value, ok := doc.Get(args[1])
			if !ok {
				return fmt.Errorf("%s is not set", args[1])
			}
			fmt.Println(value)
			return nil
		}
		for _, line := range doc.Lines {
			if line.Kind == instance.PropertyEntry {
				fmt.Printf("%s=%s\n", line.Key, line.Value)
			}
		}
		return nil
	},
}

var instancePropsSetCmd = &cobra.Command{
	Use:   "set [id] key=value",
	Short: "Set a server.properties value",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		key, value, ok := strings.Cut(args[1], "=")
		if !ok || key == "" {
			return fmt.Errorf("expected key=value")
		}
		doc, err := state.Inst.ReadServerProperties(args[0])
		if err != nil {
			return err
		}
		doc.Set(key, value)
		if err := state.Inst.SaveServerProperties(args[0], doc); err != nil {
			return err
		}
		fmt.Printf("%s=%s\n", key, value)
		return nil
	},
}

func init() {
	instancePropsCmd.AddCommand(instancePropsGetCmd)
	instancePropsCmd.AddCommand(instancePropsSetCmd)
}

// followLogs prints the recent log tail, then streams new lines from the
// persisted server log until done is closed. Tailing by byte offset keeps
// working past the in-memory ring buffer's limit and across processes.
func followLogs(id string, done <-chan struct{}) {
	for _, l := range state.Inst.Logs(id, 50) {
		fmt.Println(l)
	}
	path := state.Inst.LogFilePath(id)
	var offset int64
	if path != "" {
		if fi, err := os.Stat(path); err == nil {
			offset = fi.Size()
		}
	}
	for {
		select {
		case <-done:
			return
		default:
		}
		if path != "" {
			// A rotated or truncated log starts over shorter than our offset.
			if fi, err := os.Stat(path); err == nil && fi.Size() < offset {
				offset = 0
			}
			if n, err := copyLogFrom(path, offset); err == nil {
				offset = n
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// copyLogFrom writes the file contents after offset to stdout and returns the
// new offset.
func copyLogFrom(path string, offset int64) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return offset, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	n, err := io.Copy(os.Stdout, f)
	return offset + n, err
}
