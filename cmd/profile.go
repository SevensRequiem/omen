package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/spf13/cobra"
)

var profileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// A profile holds the parameters of the natal oracle, so its flags and its
// validation come from that registration.
func natal() oracle.Oracle {
	o, _ := oracle.Find("natal")
	return o
}

func openProfiles(cmd *cobra.Command) (*history.Store, error) {
	st, err := openHistory(cmd)
	if err != nil {
		return nil, fmt.Errorf("open profiles: %w", err)
	}
	if st == nil {
		return nil, errors.New("profiles live in the history database, which --no-history turns off")
	}
	return st, nil
}

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Save birth data under a name for natal and transits",
	Long: `Keep a birth time and place under a name, then cast with --profile NAME
instead of typing them again. With no birth date and no --profile, natal and
transits use the default profile: the one chosen with omen profile default,
or the only one saved. Profiles are stored in the history database, on
this machine only.`,
	Example: `  omen profile set me "1990-05-17 14:30" --tz America/Chicago --lat 41.88 --lon -87.63
  omen natal
  omen transits --profile me
  omen profile default me
  omen profile list
  omen profile rm me`,
}

var profileSetCmd = &cobra.Command{
	Use:   "set NAME DATE",
	Short: "Save or replace a profile",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if !profileName.MatchString(args[0]) {
			return errors.New("a profile name is 1 to 32 lowercase letters, digits, - or _, starting with a letter or digit")
		}
		v := url.Values{"date": {args[1]}}
		for _, p := range natal().Params {
			if f := cmd.Flags().Lookup(p.Name); f != nil && f.Changed {
				v.Set(p.Name, f.Value.String())
			}
		}
		if _, err := natal().Run(v); err != nil {
			return err
		}
		st, err := openProfiles(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.SetProfile(cmd.Context(), history.Profile{Name: args[0], Params: v}); err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "saved %s\n", args[0])
		return err
	},
}

var profileListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the saved profiles",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		st, err := openProfiles(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		profiles, err := st.Profiles(cmd.Context())
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(profiles)
		}
		for _, p := range profiles {
			parts := []string{p.Name}
			if p.Default {
				parts[0] += " (default)"
			}
			for _, d := range natal().Params {
				if p.Params.Has(d.Name) {
					parts = append(parts, d.Name+"="+safe(p.Params.Get(d.Name)))
				}
			}
			fmt.Fprintln(out, strings.Join(parts, "  "))
		}
		return nil
	},
}

var profileDefaultCmd = &cobra.Command{
	Use:   "default NAME",
	Short: "Choose the profile used when a cast names none",
	Long: `Choose the profile that natal and transits use when given no birth date and
no --profile. A lone profile is the default without being chosen.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st, err := openProfiles(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.SetDefaultProfile(cmd.Context(), args[0]); err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s is the default\n", args[0])
		return err
	},
}

var profileRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Remove a profile",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		st, err := openProfiles(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		found, err := st.DeleteProfile(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if !found {
			return history.ErrNoProfile
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", args[0])
		return err
	},
}

func init() {
	for _, p := range natal().Params {
		if p.Name != "date" && p.Name != "profile" {
			profileSetCmd.Flags().String(p.Name, p.Default, p.Usage)
		}
	}
	profileCmd.AddCommand(profileSetCmd, profileListCmd, profileDefaultCmd, profileRmCmd)
	rootCmd.AddCommand(profileCmd)
}
