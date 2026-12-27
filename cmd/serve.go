package cmd

import (
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/SevensRequiem/omen/internal/server"
	"github.com/spf13/cobra"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Serve the oracles and the history as JSON over HTTP, with a web UI",
	Long: `Serve every oracle, the profiles and the history on a local HTTP port, in the
foreground. It listens on this machine only, on 127.0.0.1 and [::1] at the same
port, and refuses any other address. Run omen open for the web UI, signed in.
Other TCP clients need the bearer token in the file named token next to the
database. A unix:PATH address needs no token; the socket is 0600 in a 0700
directory.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		addr, _ := cmd.Flags().GetString("addr")
		st, err := openHistory(cmd)
		if err != nil {
			return fmt.Errorf("open history (use --no-history to run without it): %w", err)
		}
		if st != nil {
			defer st.Close()
		}
		var h slog.Handler = slog.NewJSONHandler(cmd.ErrOrStderr(), nil)
		if fi, err := os.Stderr.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			h = slog.NewTextHandler(cmd.ErrOrStderr(), nil)
		}
		logger := slog.New(h)
		token := ""
		if !strings.HasPrefix(addr, "unix:") {
			db, err := dbPath(cmd)
			if err != nil {
				return err
			}
			if token, err = server.EnsureToken(server.TokenPath(db)); err != nil {
				return err
			}
			logger.Info("clients send the token in this file as a bearer token", slog.String("token_file", server.TokenPath(db)))
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return server.Serve(ctx, addr, st, logger, token, version)
	},
}

func init() {
	serveCmd.Flags().String("addr", "127.0.0.1:7666", "address to listen on: 127.0.0.1, localhost or [::1] with a port, or unix:PATH for a socket")
	rootCmd.AddCommand(serveCmd)
}
