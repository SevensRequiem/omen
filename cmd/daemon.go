package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/SevensRequiem/omen/internal/daemon"
	"github.com/spf13/cobra"
)

var daemonCmd = &cobra.Command{
	Use:   "daemon",
	Short: "Run omen serve from boot as a systemd user service",
}

var daemonInstallCmd = &cobra.Command{
	Use:   "install",
	Short: "Install or upgrade the service and start it",
	Long: `Write the systemd user unit for this binary and database, start it,
enable lingering so it runs from boot, and wait until it answers.
Run it again after upgrading omen.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, err := dbPath(cmd)
		if err != nil {
			return err
		}
		addr, _ := cmd.Flags().GetString("addr")
		force, _ := cmd.Flags().GetBool("force")
		return daemon.Install(cmd.Context(), daemon.Options{DB: db, Addr: addr, Version: version, Force: force}, cmd.OutOrStdout())
	},
}

var daemonStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show whether the service is installed, running and current",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		addr, _ := cmd.Flags().GetString("addr")
		s := daemon.Get(cmd.Context(), addr, version)
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(s)
		}
		yes := map[bool]string{true: "yes", false: "no"}
		running := "not answering"
		if s.Version != "" {
			running = s.Version + " (this binary is " + version + ", "
			if s.Current {
				running += "current)"
			} else {
				running += "not the same build)"
			}
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "installed  %s\nactive     %s\nlinger     %s\naddress    %s\nrunning    %s\n",
			yes[s.Installed], yes[s.Active], yes[s.Linger], s.Addr, running)
		return err
	},
}

var daemonRestartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Restart the service",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		addr, _ := cmd.Flags().GetString("addr")
		return daemon.Restart(cmd.Context(), addr, cmd.OutOrStdout())
	},
}

var daemonUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Stop and remove the service, keeping the database and token",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, err := dbPath(cmd)
		if err != nil {
			return err
		}
		force, _ := cmd.Flags().GetBool("force")
		return daemon.Uninstall(cmd.Context(), db, force, cmd.OutOrStdout())
	},
}

func init() {
	daemonCmd.PersistentFlags().String("addr", daemon.DefaultAddr, "loopback host:port the service listens on")
	daemonInstallCmd.Flags().Bool("force", false, "replace a unit file omen did not write")
	daemonUninstallCmd.Flags().Bool("force", false, "remove a unit file omen did not write")
	daemonCmd.AddCommand(daemonInstallCmd, daemonStatusCmd, daemonRestartCmd, daemonUninstallCmd)
	rootCmd.AddCommand(daemonCmd)
}
