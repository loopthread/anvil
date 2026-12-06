package commands

import (
	"fmt"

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
}

var instanceListCmd = &cobra.Command{
	Use:   "list",
	Short: "List instances",
	RunE: func(cmd *cobra.Command, args []string) error {
		repo := instance.NewRepository(state.DB)
		list, err := repo.List()
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("No instances.")
			return nil
		}
		for _, in := range list {
			fmt.Printf("%s\t%s\t%s\t%s\n", in.ID, in.Name, in.MCVersion, in.Loader)
		}
		return nil
	},
}
