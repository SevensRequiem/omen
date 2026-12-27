package cmd

import (
	"fmt"

	"github.com/SevensRequiem/omen/internal/daemon"
	"github.com/spf13/cobra"
)

var openCmd = &cobra.Command{
	Use:   "open",
	Short: "Open the web page, signed in",
	Long: `Ask the running daemon for a one-time sign-in code and open the web page
with it in the desktop's browser. The code works once, for a minute.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, err := dbPath(cmd)
		if err != nil {
			return err
		}
		addr, _ := cmd.Flags().GetString("addr")
		if only, _ := cmd.Flags().GetBool("print"); !only {
			return daemon.OpenPage(cmd.Context(), db, addr)
		}
		page, err := daemon.PageURL(cmd.Context(), db, addr)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), page)
		return err
	},
}

func init() {
	openCmd.Flags().String("addr", daemon.DefaultAddr, "loopback host:port of the daemon")
	openCmd.Flags().Bool("print", false, "print the address instead of opening it")
	rootCmd.AddCommand(openCmd)
}
