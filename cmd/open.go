package cmd

import (
	"fmt"

	"github.com/SevensRequiem/omen/internal/daemon"
	"github.com/spf13/cobra"
)

var openCmd = &cobra.Command{
	Use:   "open",
	Short: "Open the web page, signed in",
	Long: `Check that the running daemon is this user's own, then open the web page in
the desktop's browser with a sign-in code that works once, for a minute.
A browser in a sandbox may not be able to read the private file that carries
the code; paste the address from --print there.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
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
	openCmd.Flags().String("addr", "", addrUsage)
	openCmd.Flags().Bool("print", false, "print the address instead of opening it")
	rootCmd.AddCommand(openCmd)
}
