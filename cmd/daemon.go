package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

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
Run it again after upgrading omen; it keeps the installed address and
database unless --addr or --db is given.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
		force, _ := cmd.Flags().GetBool("force")
		// Caught, so that ctrl-c between the stop and the start doesn't leave the daemon down.
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer stop()
		return daemon.Install(ctx, daemon.Options{DB: db, Addr: addr, Version: version, Force: force}, cmd.OutOrStdout())
	},
}

var daemonStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show whether the service is installed, running and current",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		_, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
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
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "installed  %s\nactive     %s\nlinger     %s\naddress    %s\nrunning    %s\n",
			yes[s.Installed], yes[s.Active], yes[s.Linger], s.Addr, running)
		return err
	},
}

var daemonRestartCmd = &cobra.Command{
	Use:   "restart",
	Short: "Restart the service",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		_, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
		return daemon.Restart(cmd.Context(), addr, cmd.OutOrStdout())
	},
}

var daemonUninstallCmd = &cobra.Command{
	Use:   "uninstall",
	Short: "Stop and remove the service, keeping the database and token",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		db, _, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
		force, _ := cmd.Flags().GetBool("force")
		return daemon.Uninstall(cmd.Context(), db, force, cmd.OutOrStdout())
	},
}

const addrUsage = "loopback host:port of the service (default the installed one's, else " + daemon.DefaultAddr + ")"

// daemonTarget is the database and address a command means: the flags, then
// $OMEN_DB, then what the installed service uses, then the defaults.
func daemonTarget(cmd *cobra.Command) (db, addr string, err error) {
	db, addr, ok := daemon.Configured()
	if !ok {
		addr = daemon.DefaultAddr
	}
	if given, _ := cmd.Flags().GetString("db"); given != "" || os.Getenv("OMEN_DB") != "" || !ok {
		if db, err = dbPath(cmd); err != nil {
			return "", "", err
		}
	}
	if given, err := cmd.Flags().GetString("addr"); err == nil && given != "" { // the bare omen has no such flag
		addr = given
	}
	return db, addr, nil
}

func init() {
	daemonCmd.PersistentFlags().String("addr", "", addrUsage)
	daemonInstallCmd.Flags().Bool("force", false, "replace a unit file omen did not write")
	daemonUninstallCmd.Flags().Bool("force", false, "remove a unit file omen did not write")
	daemonCmd.AddCommand(daemonInstallCmd, daemonStatusCmd, daemonRestartCmd, daemonUninstallCmd)
	rootCmd.AddCommand(daemonCmd)
}
