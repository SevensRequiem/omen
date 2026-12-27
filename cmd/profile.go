package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/places"
	"github.com/spf13/cobra"
)

const maxImportBytes = 1 << 20

// A profile holds the parameters of the natal oracle, so its flags come from
// that registration.
func natal() oracle.Oracle {
	o, _ := oracle.Find("natal")
	return o
}

// withProfiles makes a command body from one that needs the open store.
func withProfiles(fn func(cmd *cobra.Command, args []string, st *history.Store) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		st, err := openHistory(cmd)
		if err != nil {
			return fmt.Errorf("open profiles: %w", err)
		}
		if st == nil {
			return errors.New("profiles live in the history database, which --no-history turns off")
		}
		defer st.Close()
		return fn(cmd, args, st)
	}
}

func printJSON(cmd *cobra.Command, v any) error {
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// fillPlace puts the coordinates and zone of the city that text names into v,
// leaves a zone given there alone, and returns the city's full name.
func fillPlace(v url.Values, text string) (string, error) {
	found := places.Best(text)
	if len(found) == 0 {
		return "", fmt.Errorf("no city matches %q; a region or country goes after it as a code, as in \"paris, fr\", or give --lat, --lon and --tz", text)
	}
	if len(found) > 1 {
		var b strings.Builder
		fmt.Fprintf(&b, "%q could be any of these:\n", text)
		for i, p := range found {
			if i == 10 {
				fmt.Fprintf(&b, "  and %d more\n", len(found)-i)
				break
			}
			fmt.Fprintf(&b, "  %s  (%s, %s, %s)\n", p, p.Lat, p.Lon, p.TZ)
		}
		// Cities that share a name, region and country can't be narrowed by a code.
		if slices.ContainsFunc(found, func(p places.Place) bool { return p.String() != found[0].String() }) {
			b.WriteString("add the region or country code, or give --lat, --lon and --tz")
		} else {
			b.WriteString("give --lat, --lon and --tz of the one you mean")
		}
		return "", errors.New(b.String())
	}
	p := found[0]
	v.Set("lat", p.Lat)
	v.Set("lon", p.Lon)
	if !v.Has("tz") {
		v.Set("tz", p.TZ)
	}
	return p.String(), nil
}

var profileCmd = &cobra.Command{
	Use:   "profile",
	Short: "Save birth data under a name for natal and transits",
	Long: `Keep a birth time and place under a name, then cast with --profile NAME
instead of typing them again. With no birth date and no --profile, natal and
transits use the default profile: the one chosen with omen profile default,
or the only one saved. Profiles are stored in the history database, on
this machine only.`,
	Example: `  omen profile set me "1990-05-17 14:30" --place "chicago, il"
  omen natal
  omen transits --profile me
  omen profile default me
  omen profile export > profiles.json`,
}

var profileSetCmd = &cobra.Command{
	Use:   "set NAME DATE",
	Short: "Save or replace a profile",
	Long: `Save a birth time and place under NAME, replacing everything any profile
there held. --place looks the city up offline and fills in its coordinates and
time zone; a region or country code narrows it. With --lat and --lon given
the place is only a note of where that is.`,
	Example: `  omen profile set me "1990-05-17 14:30" --place "chicago, il" --label "Me"
  omen profile set mum 1960-03-03 --place "paris fr" --note "time unknown"
  omen profile set me "1990-05-17 14:30" --tz America/Chicago --lat 41.88 --lon -87.63`,
	Args: cobra.ExactArgs(2),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		p := history.Profile{Name: args[0], Params: url.Values{"date": {args[1]}}}
		for _, d := range natal().Params {
			if f := cmd.Flags().Lookup(d.Name); f != nil && f.Changed {
				p.Params.Set(d.Name, f.Value.String())
			}
		}
		p.Label, _ = cmd.Flags().GetString("label")
		p.Note, _ = cmd.Flags().GetString("note")
		p.Place, _ = cmd.Flags().GetString("place")
		// One coordinate alone is left for validation to refuse, not paired with the city's other one.
		if p.Place != "" && !p.Params.Has("lat") && !p.Params.Has("lon") {
			var err error
			if p.Place, err = fillPlace(p.Params, p.Place); err != nil {
				return err
			}
		}
		if err := st.SetProfile(cmd.Context(), p); err != nil {
			return err
		}
		at := ""
		if p.Place != "" {
			at = ", born in " + safe(p.Place)
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "saved %s%s\n", p.Name, at)
		return err
	}),
}

var profileShowCmd = &cobra.Command{
	Use:   "show NAME",
	Short: "Show one profile in full",
	Args:  cobra.ExactArgs(1),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		p, err := st.Profile(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return printJSON(cmd, p)
		}
		var b strings.Builder
		row := func(name, value string) {
			if value != "" {
				fmt.Fprintf(&b, "%-7s %s\n", name, safe(value))
			}
		}
		row("name", p.Name)
		if p.Default {
			row("default", "yes")
		}
		row("label", p.Label)
		row("place", p.Place)
		for _, d := range natal().Params {
			row(d.Name, p.Params.Get(d.Name))
		}
		if p.Note != "" {
			name := "note"
			for line := range strings.SplitSeq(p.Note, "\n") {
				fmt.Fprintf(&b, "%-7s %s\n", name, safe(line))
				name = ""
			}
		}
		_, err = io.WriteString(cmd.OutOrStdout(), b.String())
		return err
	}),
}

var profileListCmd = &cobra.Command{
	Use:   "list",
	Short: "List the saved profiles",
	Args:  cobra.NoArgs,
	RunE: withProfiles(func(cmd *cobra.Command, _ []string, st *history.Store) error {
		profiles, err := st.Profiles(cmd.Context())
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return printJSON(cmd, profiles)
		}
		for _, p := range profiles {
			parts := []string{p.Name}
			if p.Default {
				parts[0] += " (default)"
			}
			for _, s := range []string{p.Label, p.Place} {
				if s != "" {
					parts = append(parts, safe(s))
				}
			}
			for _, d := range natal().Params {
				if p.Params.Has(d.Name) {
					parts = append(parts, d.Name+"="+safe(p.Params.Get(d.Name)))
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), strings.Join(parts, "  "))
		}
		return nil
	}),
}

var profileDefaultCmd = &cobra.Command{
	Use:   "default NAME",
	Short: "Choose the profile used when a cast names none",
	Long: `Choose the profile that natal and transits use when given no birth date and
no --profile. A lone profile is the default without being chosen.`,
	Args: cobra.ExactArgs(1),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		if err := st.SetDefaultProfile(cmd.Context(), args[0]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s is the default\n", args[0])
		return err
	}),
}

var profileRenameCmd = &cobra.Command{
	Use:   "rename NAME NEW",
	Short: "Rename a profile, which stays the default if it was",
	Args:  cobra.ExactArgs(2),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		if err := st.RenameProfile(cmd.Context(), args[0], args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s is now %s\n", args[0], args[1])
		return err
	}),
}

var profileCopyCmd = &cobra.Command{
	Use:   "copy NAME NEW",
	Short: "Copy a profile to a new name",
	Args:  cobra.ExactArgs(2),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		if err := st.CopyProfile(cmd.Context(), args[0], args[1]); err != nil {
			return err
		}
		_, err := fmt.Fprintf(cmd.OutOrStdout(), "copied %s to %s\n", args[0], args[1])
		return err
	}),
}

var profileExportCmd = &cobra.Command{
	Use:   "export",
	Short: "Print every profile as JSON for omen profile import",
	Args:  cobra.NoArgs,
	RunE: withProfiles(func(cmd *cobra.Command, _ []string, st *history.Store) error {
		profiles, err := st.Profiles(cmd.Context())
		if err != nil {
			return err
		}
		// A revision names what this database holds, which is no use in a file.
		for i := range profiles {
			profiles[i].Rev = ""
		}
		return printJSON(cmd, profiles)
	}),
}

var profileImportCmd = &cobra.Command{
	Use:   "import FILE|-",
	Short: "Save the profiles in an exported file, or from standard input",
	Long: `Read the JSON that omen profile export prints and save every profile in it, or
none if any is wrong. A name already taken is an error unless --replace is
given. The entry marked as the default becomes the default here.`,
	Args: cobra.ExactArgs(1),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		in := cmd.InOrStdin()
		if args[0] != "-" {
			f, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer f.Close()
			in = f
		}
		raw, err := io.ReadAll(io.LimitReader(in, maxImportBytes+1))
		if err != nil {
			return fmt.Errorf("read profiles: %w", err)
		}
		if len(raw) > maxImportBytes {
			return errors.New("the file is over 1 MiB, which no profile export is")
		}
		dec := json.NewDecoder(strings.NewReader(string(raw)))
		dec.DisallowUnknownFields()
		var profiles []history.Profile
		if err := dec.Decode(&profiles); err != nil {
			return fmt.Errorf("not a profile export: %w", err)
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return errors.New("not a profile export: there is something after the list")
		}
		replace, _ := cmd.Flags().GetBool("replace")
		if err := st.ImportProfiles(cmd.Context(), profiles, replace); err != nil {
			if errors.Is(err, history.ErrProfileExists) {
				return fmt.Errorf("%w; nothing was imported, use --replace to overwrite", err)
			}
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "imported %d\n", len(profiles))
		return err
	}),
}

var profileRmCmd = &cobra.Command{
	Use:   "rm NAME",
	Short: "Remove a profile",
	Args:  cobra.ExactArgs(1),
	RunE: withProfiles(func(cmd *cobra.Command, args []string, st *history.Store) error {
		found, err := st.DeleteProfile(cmd.Context(), args[0])
		if err != nil {
			return err
		}
		if !found {
			return history.ErrNoProfile
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "removed %s\n", args[0])
		return err
	}),
}

func init() {
	for _, p := range natal().Params {
		if p.Name != "date" && p.Name != "profile" {
			profileSetCmd.Flags().String(p.Name, p.Default, p.Usage)
		}
	}
	profileSetCmd.Flags().String("place", "", "birthplace; fills in lat, lon and tz unless given, e.g. \"springfield, il\"")
	profileSetCmd.Flags().String("label", "", "display name, at most 64 bytes")
	profileSetCmd.Flags().String("note", "", "anything worth keeping beside it, at most 1024 bytes")
	profileImportCmd.Flags().Bool("replace", false, "overwrite profiles whose names are taken")
	profileCmd.AddCommand(profileSetCmd, profileShowCmd, profileListCmd, profileDefaultCmd, profileRenameCmd,
		profileCopyCmd, profileExportCmd, profileImportCmd, profileRmCmd)
	rootCmd.AddCommand(profileCmd)
}
