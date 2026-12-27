package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/SevensRequiem/omen/internal/history"
	"github.com/SevensRequiem/omen/internal/oracle"
	"github.com/SevensRequiem/omen/internal/tui"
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
	Example: `  omen history tarot -n 5
  omen history --search "the tower"
  omen history rm 12
  omen history clear`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		n, _ := cmd.Flags().GetInt("count")
		if n < 1 || n > 1000 {
			return errors.New("count must be a whole number from 1 to 1000")
		}
		q := history.Query{Limit: n}
		q.Text, _ = cmd.Flags().GetString("search")
		if q.Before, _ = cmd.Flags().GetInt64("before"); cmd.Flags().Changed("before") && q.Before < 1 {
			return errors.New("before must be the number of an entry")
		}
		st, err := openJournal(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		if len(args) > 0 {
			o, ok := oracle.Find(args[0])
			if !ok {
				return fmt.Errorf("unknown oracle %q", args[0])
			}
			q.Oracle = o.Name
		}
		entries, err := st.List(cmd.Context(), q)
		if err != nil {
			return err
		}
		if asJSON, _ := cmd.Flags().GetBool("json"); asJSON {
			return printJSON(cmd, entries)
		}
		for _, e := range entries {
			fmt.Fprintf(cmd.OutOrStdout(), "%d  %s  %s  %s\n", e.ID, e.At.Local().Format(time.DateTime), safe(e.Oracle), summary(e.Text))
		}
		return nil
	},
}

// openJournal is openHistory for the commands that are pointless without it.
func openJournal(cmd *cobra.Command) (*history.Store, error) {
	st, err := openHistory(cmd)
	if err != nil {
		return nil, fmt.Errorf("open history: %w", err)
	}
	if st == nil {
		return nil, errors.New("history is disabled by --no-history")
	}
	return st, nil
}

var historyRmCmd = &cobra.Command{
	Use:   "rm ID",
	Short: "Remove one entry",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return errors.New("give the number of an entry, the first column of omen history")
		}
		st, err := openJournal(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		found, err := st.DeleteReading(cmd.Context(), id)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("there is no entry %d", id)
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "removed %d\n", id)
		return err
	},
}

var historyClearCmd = &cobra.Command{
	Use:   "clear",
	Short: "Remove every entry; profiles stay",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if yes, _ := cmd.Flags().GetBool("yes"); !yes {
			in, inOK := cmd.InOrStdin().(*os.File)
			out, outOK := cmd.OutOrStdout().(*os.File)
			if !inOK || !outOK || !tui.Supported(in, out) {
				return errors.New("this removes the whole history; confirm with --yes")
			}
			fmt.Fprint(out, "remove the whole history? this can't be undone [y/N] ")
			// End of input is an answer too: no.
			answer, _ := bufio.NewReader(in).ReadString('\n')
			if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
				return errors.New("nothing removed")
			}
		}
		st, err := openJournal(cmd)
		if err != nil {
			return err
		}
		defer st.Close()
		n, err := st.ClearReadings(cmd.Context())
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "removed %d\n", n)
		return err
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
	historyCmd.Flags().String("search", "", "only entries with this in the reading or its parameters, in any case")
	historyCmd.Flags().Int64("before", 0, "only entries older than this number")
	historyClearCmd.Flags().Bool("yes", false, "don't ask")
	historyCmd.AddCommand(historyRmCmd, historyClearCmd)
	rootCmd.AddCommand(historyCmd)
}
