package cmd

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/spf13/cobra"
)

func dbPath(cmd *cobra.Command) (string, error) {
	if path, _ := cmd.Flags().GetString("db"); path != "" {
		return path, nil
	}
	return history.DefaultPath()
}

// openHistory returns nil, nil when --no-history is set.
func openHistory(cmd *cobra.Command) (*history.Store, error) {
	if off, _ := cmd.Flags().GetBool("no-history"); off {
		return nil, nil
	}
	path, err := dbPath(cmd)
	if err != nil {
		return nil, err
	}
	return history.Open(path)
}

// record never fails a casting: the journal is a courtesy.
func record(cmd *cobra.Command, env oracle.Envelope) {
	st, err := openHistory(cmd)
	if err == nil && st != nil {
		defer st.Close()
		_, err = st.Add(cmd.Context(), env)
	}
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "omen: warning: history not saved:", err)
	}
}

var historyCmd = &cobra.Command{
	Use:   "history [oracle]",
	Short: "Show past castings",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		n, _ := cmd.Flags().GetInt("count")
		if n < 1 || n > 1000 {
			return errors.New("count must be a whole number from 1 to 1000")
		}
		st, err := openHistory(cmd)
		if err != nil {
			return fmt.Errorf("open history: %w", err)
		}
		if st == nil {
			return errors.New("history is disabled by --no-history")
		}
		defer st.Close()
		name := ""
		if len(args) > 0 {
			o, ok := oracle.Find(args[0])
			if !ok {
				return fmt.Errorf("unknown oracle %q", args[0])
			}
			name = o.Name
		}
		entries, err := st.List(cmd.Context(), name, n)
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			enc := json.NewEncoder(out)
			enc.SetIndent("", "  ")
			return enc.Encode(entries)
		}
		for _, e := range entries {
			fmt.Fprintf(out, "%d  %s  %s  %s\n", e.ID, e.At.Local().Format(time.DateTime), safe(e.Oracle), summary(e.Text))
		}
		return nil
	},
}

// summary is the first line that is not a spread's position header. Stored
// rows may predate input validation, so control runes are neutralised.
func summary(text string) string {
	lines := strings.Split(text, "\n")
	line := lines[0]
	for _, l := range lines {
		if !strings.HasPrefix(l, "──") {
			line = l
			break
		}
	}
	return safe(line)
}

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '\uFFFD'
		}
		return r
	}, s)
}

func init() {
	historyCmd.Flags().IntP("count", "n", 20, "how many entries to show (1 to 1000)")
	rootCmd.AddCommand(historyCmd)
}
