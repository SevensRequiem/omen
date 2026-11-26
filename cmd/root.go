package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime/debug"

	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/spf13/cobra"
)

var version = "dev"

var rootCmd = &cobra.Command{
	Use:   "omen",
	Short: "A pocket oracle for the terminal.",
	Long: `omen casts lots and reads signs: dice, coins, cards, the moon,
and a few plain tools kept on the same altar.

One binary. Nothing leaves your machine.`,
	SilenceErrors: true,
	SilenceUsage:  true,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "omen:", err)
		os.Exit(1)
	}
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
			if v.Has("profile") {
				st, err := openHistory(cmd)
				if err != nil {
					return fmt.Errorf("open profiles: %w", err)
				}
				if st != nil {
					err = st.ApplyProfile(cmd.Context(), o, v)
					_ = st.Close()
					if err != nil {
						return err
					}
				}
			}
			env, err := o.Run(v)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if o.Record {
				record(cmd, env)
			}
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
	rootCmd.PersistentFlags().Bool("json", false, "print the reading as JSON")
	rootCmd.PersistentFlags().String("db", "", "history database (default $OMEN_DB, else $XDG_DATA_HOME/omen/history.db, else ~/.local/share/omen/history.db)")
	rootCmd.PersistentFlags().Bool("no-history", false, "do not read or write the history")
	for _, o := range oracle.All() {
		rootCmd.AddCommand(oracleCmd(o))
	}
}
