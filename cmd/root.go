package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime/debug"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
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
	var profiles []string
	if st, err := openHistory(cmd); err == nil && st != nil {
		saved, _ := st.Profiles(cmd.Context())
		_ = st.Close()
		for _, p := range saved {
			profiles = append(profiles, p.Name)
		}
	}
	return tui.Run(in, out, func(o oracle.Oracle, v url.Values) (string, error) {
		env, err := cast(cmd, o, v)
		if err != nil {
			return "", err
		}
		return env.Result.Text(), nil
	}, profiles)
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
