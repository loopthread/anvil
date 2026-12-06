package commands

import (
	"context"
	"fmt"
	"os"

	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

var JavaCmd = &cobra.Command{
	Use:   "java",
	Short: "Manage Java runtimes",
}

func init() {
	JavaCmd.AddCommand(javaListCmd)
	JavaCmd.AddCommand(javaInstallCmd)
	JavaCmd.AddCommand(javaRemoveCmd)
}

var javaListCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed Java runtimes",
	RunE: func(cmd *cobra.Command, args []string) error {
		rts, err := state.Java.List()
		if err != nil {
			return err
		}
		if len(rts) == 0 {
			fmt.Println("No Java runtimes installed.")
			return nil
		}
		for _, r := range rts {
			fmt.Printf("%s\tjava%d\t%s\n", r.ID, r.Major, r.Path)
		}
		return nil
	},
}

var javaInstallMajor int

var javaInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install a Temurin Java runtime",
	RunE: func(cmd *cobra.Command, args []string) error {
		rt, err := state.Java.Ensure(context.Background(), javaInstallMajor)
		if err != nil {
			return err
		}
		fmt.Printf("Installed %s at %s\n", rt.ID, rt.Path)
		return nil
	},
}

func init() {
	javaInstallCmd.Flags().IntVar(&javaInstallMajor, "major", 21, "Java major version (8,17,21)")
}

var javaRemoveID string

var javaRemoveCmd = &cobra.Command{
	Use:   "remove [id]",
	Short: "Remove a Java runtime",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		// best-effort: remove dir
		rts, _ := state.Java.List()
		for _, r := range rts {
			if r.ID == args[0] {
				os.RemoveAll(r.Path)
				fmt.Println("Removed", args[0])
				return nil
			}
		}
		return fmt.Errorf("runtime %s not found", args[0])
	},
}
