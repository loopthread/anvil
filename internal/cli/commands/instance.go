package commands

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/state"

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
	InstanceCmd.AddCommand(instanceStopCmd)
	InstanceCmd.AddCommand(instanceRestartCmd)
	InstanceCmd.AddCommand(instanceDeleteCmd)
	InstanceCmd.AddCommand(instanceSendCmd)
	InstanceCmd.AddCommand(instanceLogsCmd)
	InstanceCmd.AddCommand(instanceConsoleCmd)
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
)

var instanceCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new server instance",
	RunE: func(cmd *cobra.Command, args []string) error {
		in, err := state.Inst.Create(context.Background(), instance.CreateRequest{
			Name:          createName,
			MCVersion:     createMC,
			Loader:        instance.LoaderKind(createLoader),
			LoaderVersion: createLoaderVersion,
			Port:          createPort,
			MemoryMB:      createMemory,
		})
		if err != nil {
			return err
		}
		fmt.Printf("Created instance %s (%s)\n", in.ID, in.Name)
		return nil
	},
}

func init() {
	instanceCreateCmd.Flags().StringVar(&createName, "name", "", "Instance name")
	instanceCreateCmd.Flags().StringVar(&createMC, "mc", "", "Minecraft version")
	instanceCreateCmd.Flags().StringVar(&createLoader, "loader", "vanilla", "Loader: vanilla|fabric|forge")
	instanceCreateCmd.Flags().StringVar(&createLoaderVersion, "loader-version", "", "Loader version (optional)")
	instanceCreateCmd.Flags().IntVar(&createPort, "port", 25565, "Server port")
	instanceCreateCmd.Flags().IntVar(&createMemory, "memory", 2048, "Memory MB")
	_ = instanceCreateCmd.MarkFlagRequired("name")
	_ = instanceCreateCmd.MarkFlagRequired("mc")
}

var instanceStartCmd = &cobra.Command{
	Use:   "start [id]",
	Short: "Start an instance (foreground)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		if err := state.Inst.Start(context.Background(), id); err != nil {
			return err
		}
		fmt.Println("Started", id, "(Ctrl+C to stop)")
		// signal handling
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
		go func() {
			<-sigCh
			fmt.Println("\nStopping...")
			_ = state.Inst.Stop(id)
		}()
		seen := 0
		for state.Inst.Status(id).Running {
			logs := state.Inst.Logs(id, 10000)
			if len(logs) > seen {
				for i := seen; i < len(logs); i++ {
					fmt.Println(logs[i])
				}
				seen = len(logs)
			}
			time.Sleep(500 * time.Millisecond)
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
		if err := state.Inst.Restart(context.Background(), args[0]); err != nil {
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

var instanceConsoleCmd = &cobra.Command{
	Use:   "console [id]",
	Short: "Attach to instance console (tail logs; type commands)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id := args[0]
		// tail logs
		done := make(chan struct{})
		go func() {
			// simple poll
			seen := 0
			for {
				select {
				case <-done:
					return
				default:
				}
				logs := state.Inst.Logs(id, 1000)
				if len(logs) > seen {
					for i := seen; i < len(logs); i++ {
						fmt.Println(logs[i])
					}
					seen = len(logs)
				}
				// read stdin
				// handled below
				time.Sleep(500 * time.Millisecond)
			}
		}()
		// read stdin lines
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			line := scanner.Text()
			if line == "exit" {
				close(done)
				return nil
			}
			_ = state.Inst.SendCommand(id, line)
		}
		close(done)
		return nil
	},
}
