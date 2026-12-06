package commands

import (
	"context"
	"fmt"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/spf13/cobra"
)

var ModpackCmd = &cobra.Command{
	Use:   "modpack",
	Short: "Manage modpacks",
}

func init() {
	ModpackCmd.AddCommand(modpackSearchCmd)
	ModpackCmd.AddCommand(modpackVersionsCmd)
	ModpackCmd.AddCommand(modpackInstallCmd)
	ModpackCmd.AddCommand(modpackUpdateCmd)
	ModpackCmd.AddCommand(modpackSyncCmd)
	ModpackCmd.AddCommand(modpackExportCmd)
}

var (
	mpProvider string
	mpMC       string
	mpLoader   string
	mpLimit    int
)

var modpackSearchCmd = &cobra.Command{
	Use:   "search [query]",
	Short: "Search modpacks",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		kind := modpack.ProviderKind(mpProvider)
		loader := instance.LoaderKind(mpLoader)
		res, err := state.Modpack.Search(context.Background(), kind, modpack.SearchFilters{
			Query:     strings.Join(args, " "),
			MCVersion: mpMC,
			Loader:    loader,
			Limit:     mpLimit,
		})
		if err != nil {
			return err
		}
		for _, p := range res {
			fmt.Printf("%s\t%s\t%s\t(downloads=%d)\n", p.ID, p.Provider, p.Name, p.Downloads)
		}
		return nil
	},
}

func init() {
	modpackSearchCmd.Flags().StringVar(&mpProvider, "provider", "modrinth", "Provider: modrinth|curseforge")
	modpackSearchCmd.Flags().StringVar(&mpMC, "mc", "", "Minecraft version filter")
	modpackSearchCmd.Flags().StringVar(&mpLoader, "loader", "", "Loader filter")
	modpackSearchCmd.Flags().IntVar(&mpLimit, "limit", 20, "Result limit")
}

var modpackVersionsCmd = &cobra.Command{
	Use:   "versions [project-id]",
	Short: "List versions for a modpack project",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		kind := modpack.ProviderKind(mpProvider)
		versions, err := state.Modpack.GetVersions(context.Background(), kind, args[0], mpMC, instance.LoaderKind(mpLoader))
		if err != nil {
			return err
		}
		for _, v := range versions {
			fmt.Printf("%s\t%s\tmc=%s\tloader=%s\n", v.ID, v.Name, v.MCVersion, v.Loader)
		}
		return nil
	},
}

func init() {
	modpackVersionsCmd.Flags().StringVar(&mpProvider, "provider", "modrinth", "Provider")
	modpackVersionsCmd.Flags().StringVar(&mpMC, "mc", "", "Minecraft version filter")
	modpackVersionsCmd.Flags().StringVar(&mpLoader, "loader", "", "Loader filter")
}

var (
	mpInstallName   string
	mpInstallPort   int
	mpInstallMemory int
)

var modpackInstallCmd = &cobra.Command{
	Use:   "install [provider] [project-id] [version-id]",
	Short: "Install a modpack into a new instance",
	Args:  cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		kind := modpack.ProviderKind(args[0])
		in, err := state.Modpack.Install(context.Background(), kind, args[1], args[2], mpInstallName, mpInstallPort, mpInstallMemory)
		if err != nil {
			return err
		}
		fmt.Printf("Installed modpack into instance %s\n", in.ID)
		return nil
	},
}

func init() {
	modpackInstallCmd.Flags().StringVar(&mpInstallName, "name", "", "Instance name")
	modpackInstallCmd.Flags().IntVar(&mpInstallPort, "port", 25565, "Server port")
	modpackInstallCmd.Flags().IntVar(&mpInstallMemory, "memory", 2048, "Memory MB")
}

var modpackUpdateCmd = &cobra.Command{
	Use:   "update [instance-id]",
	Short: "Update an instance's modpack",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		v, updated, err := state.Modpack.Update(context.Background(), args[0])
		if err != nil {
			return err
		}
		if updated {
			fmt.Printf("Updated to %s\n", v.Name)
		} else {
			fmt.Println("Already up to date")
		}
		return nil
	},
}

var modpackSyncCmd = &cobra.Command{
	Use:   "sync [instance-id]",
	Short: "Sync an instance's mods to its modpack",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := state.Modpack.Sync(context.Background(), args[0]); err != nil {
			return err
		}
		fmt.Println("Synced")
		return nil
	},
}

var (
	mpExportFormat string
	mpExportOut    string
)

var modpackExportCmd = &cobra.Command{
	Use:   "export [instance-id]",
	Short: "Export an instance as a modpack",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		out, err := state.Modpack.Export(context.Background(), args[0], mpExportFormat, mpExportOut)
		if err != nil {
			return err
		}
		fmt.Printf("Exported to %s\n", out)
		return nil
	},
}

func init() {
	modpackExportCmd.Flags().StringVar(&mpExportFormat, "format", "modrinth", "Format: modrinth|curseforge")
	modpackExportCmd.Flags().StringVar(&mpExportOut, "out", "", "Output path")
}
