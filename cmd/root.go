package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"runtime/debug"
	"strings"

	"github.com/SevensRequiem/omen/internal/daemon"
	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/places"
	"github.com/SevensRequiem/omen/internal/tui"
	"github.com/spf13/cobra"
)

var version = "dev"

var rootCmd = &cobra.Command{
	Use:   "omen",
	Short: "A pocket oracle for the terminal.",
	Long: `omen casts lots and reads signs: dice, coins, cards, the moon,
and a few plain tools kept on the same altar.

Run it with no command on a terminal for the full-screen interface.

One binary. Nothing leaves your machine.`,
	SilenceErrors: true,
	SilenceUsage:  true,
	Args:          cobra.NoArgs,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "omen:", err)
		os.Exit(1)
	}
}

// cast is the one path from parameters to a reading for the terminal front
// ends: it resolves a profile, runs the oracle and journals the casting.
func cast(cmd *cobra.Command, o oracle.Oracle, v url.Values) (oracle.Envelope, error) {
	if history.TakesProfile(o) {
		st, err := openHistory(cmd)
		// A broken database only matters to a cast that asked for a profile.
		if err != nil && v.Has("profile") {
			return oracle.Envelope{}, fmt.Errorf("open profiles: %w", err)
		}
		if err == nil && st != nil {
			err = st.ApplyProfile(cmd.Context(), o, v)
			_ = st.Close()
			if err != nil {
				return oracle.Envelope{}, err
			}
		}
	}
	env, err := o.Run(v)
	if err != nil {
		return oracle.Envelope{}, err
	}
	if o.Record {
		record(cmd, env)
	}
	return env, nil
}

// A bare omen on a terminal opens the full-screen interface; piped or
// redirected it prints the help, as before.
func runRoot(cmd *cobra.Command, _ []string) error {
	in, inOK := cmd.InOrStdin().(*os.File)
	out, outOK := cmd.OutOrStdout().(*os.File)
	if !inOK || !outOK || !tui.Supported(in, out) {
		return cmd.Help()
	}
	return tui.Run(in, out, tuiEnv(cmd))
}

func tuiEnv(cmd *cobra.Command) tui.Env {
	// A warning printed to stderr would land in the middle of the screen. The
	// interface casts one at a time, so one buffer serves.
	var warnings bytes.Buffer
	cmd.SetErr(&warnings)
	env := tui.Env{
		Places: places.Search,
		Cast: func(o oracle.Oracle, v url.Values) (string, error) {
			warnings.Reset()
			env, err := cast(cmd, o, v)
			if err != nil {
				return "", err
			}
			if warnings.Len() > 0 {
				return env.Result.Text() + "\n\n" + strings.TrimSpace(warnings.String()), nil
			}
			return env.Result.Text(), nil
		},
	}
	env.Status = func(ctx context.Context) tui.DaemonStatus {
		_, addr, err := daemonTarget(cmd)
		if err != nil {
			return tui.DaemonStatus{}
		}
		s := daemon.Get(ctx, addr, version)
		return tui.DaemonStatus{Installed: s.Installed, Up: s.Version != "", Current: s.Current, Version: s.Version, Addr: s.Addr}
	}
	env.Install = func(ctx context.Context, w io.Writer) error {
		db, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
		return daemon.Install(ctx, daemon.Options{DB: db, Addr: addr, Version: version}, w)
	}
	env.OpenPage = func(ctx context.Context) error {
		db, addr, err := daemonTarget(cmd)
		if err != nil {
			return err
		}
		return daemon.OpenPage(ctx, db, addr)
	}
	if off, _ := cmd.Flags().GetBool("no-history"); off {
		return env
	}
	env.Profiles = func(ctx context.Context) (out []history.Profile, err error) {
		err = withStore(cmd, func(st *history.Store) error {
			out, err = st.Profiles(ctx)
			return err
		})
		return out, err
	}
	env.CreateProfile = func(ctx context.Context, p history.Profile) error {
		return withStore(cmd, func(st *history.Store) error { return st.CreateProfile(ctx, p) })
	}
	env.UpdateProfile = func(ctx context.Context, oldName string, p history.Profile) error {
		return withStore(cmd, func(st *history.Store) error { return st.UpdateProfile(ctx, oldName, p) })
	}
	env.CopyProfile = func(ctx context.Context, from, to string) error {
		return withStore(cmd, func(st *history.Store) error { return st.CopyProfile(ctx, from, to) })
	}
	env.DeleteProfile = func(ctx context.Context, name string) (found bool, err error) {
		err = withStore(cmd, func(st *history.Store) error {
			found, err = st.DeleteProfile(ctx, name)
			return err
		})
		return found, err
	}
	env.SetDefaultProfile = func(ctx context.Context, name string) error {
		return withStore(cmd, func(st *history.Store) error { return st.SetDefaultProfile(ctx, name) })
	}
	env.Readings = func(ctx context.Context, q history.Query) (out []history.Entry, err error) {
		err = withStore(cmd, func(st *history.Store) error {
			out, err = st.List(ctx, q)
			return err
		})
		return out, err
	}
	env.DeleteReading = func(ctx context.Context, id int64) (found bool, err error) {
		err = withStore(cmd, func(st *history.Store) error {
			found, err = st.DeleteReading(ctx, id)
			return err
		})
		return found, err
	}
	env.ClearReadings = func(ctx context.Context) (n int64, err error) {
		err = withStore(cmd, func(st *history.Store) error {
			n, err = st.ClearReadings(ctx)
			return err
		})
		return n, err
	}
	return env
}

// withStore opens the database for one operation, as each CLI command does, so
// a change made elsewhere is always seen.
func withStore(cmd *cobra.Command, fn func(*history.Store) error) error {
	st, err := openJournal(cmd)
	if err != nil {
		return err
	}
	defer st.Close()
	return fn(st)
}

func oracleCmd(o oracle.Oracle) *cobra.Command {
	use, args := o.Name, cobra.NoArgs
	switch {
	case o.Variadic:
		use, args = o.Name+" ["+o.Positional+"...]", cobra.ArbitraryArgs
	case o.Positional != "":
		use, args = o.Name+" ["+o.Positional+"]", cobra.MaximumNArgs(1)
	}
	c := &cobra.Command{
		Use:     use,
		Aliases: o.Aliases,
		Short:   o.Short,
		Long:    o.Long,
		Example: o.Example,
		Args:    args,
		RunE: func(cmd *cobra.Command, args []string) error {
			v := url.Values{}
			for _, p := range o.Params {
				if f := cmd.Flags().Lookup(p.Name); f != nil && f.Changed {
					v.Set(p.Name, f.Value.String())
				}
			}
			if len(args) > 0 {
				v[o.Positional] = args
			}
			env, err := cast(cmd, o, v)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
				enc := json.NewEncoder(out)
				enc.SetIndent("", "  ")
				return enc.Encode(env)
			}
			text := env.Result.Text()
			if h, ok := env.Result.(oracle.Hex); ok && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" {
				if f, ok := out.(*os.File); ok {
					if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
						text += " " + h.Swatch()
					}
				}
			}
			_, err = fmt.Fprintln(out, text)
			return err
		},
	}
	for _, p := range o.Params {
		switch {
		case p.Name == o.Positional:
		case p.Bool:
			c.Flags().BoolP(p.Name, p.Short, false, p.Usage)
		default:
			c.Flags().StringP(p.Name, p.Short, p.Default, p.Usage)
		}
	}
	return c
}

func init() {
	if info, ok := debug.ReadBuildInfo(); ok && version == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
		version = info.Main.Version
	}
	rootCmd.Version = version
	rootCmd.RunE = runRoot
	rootCmd.PersistentFlags().Bool("json", false, "print the reading as JSON")
	rootCmd.PersistentFlags().String("db", "", "history database (default $OMEN_DB, else $XDG_DATA_HOME/omen/history.db, else ~/.local/share/omen/history.db)")
	rootCmd.PersistentFlags().Bool("no-history", false, "do not read or write the history")
	for _, o := range oracle.All() {
		rootCmd.AddCommand(oracleCmd(o))
	}
}
