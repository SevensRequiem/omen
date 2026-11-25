package oracle

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Seconds representable with a four-digit year, which RFC3339 requires.
const (
	minUnix = -62135596800
	maxUnix = 253402300799
)

type Epoch struct {
	Unix       int64  `json:"unix"`
	UnixMillis int64  `json:"unix_ms"`
	UTC        string `json:"utc"`
	Local      string `json:"local"`
	Unit       string `json:"unit,omitempty"`
	fromNumber bool
}

func (e Epoch) Text() string {
	if e.fromNumber {
		return e.Local
	}
	return strconv.FormatInt(e.Unix, 10)
}

var unitScale = map[string]int64{"s": 1, "ms": 1e3, "us": 1e6, "ns": 1e9}

// guessUnit picks seconds, milliseconds, microseconds or nanoseconds by
// magnitude. 1e10 seconds is the year 2286, so anything larger is read as the
// next finer unit.
func guessUnit(n int64) string {
	a := n
	if a < 0 {
		a = -a
	}
	switch {
	case a < 0: // MinInt64 has no positive counterpart
		return "ns"
	case a < 1e10:
		return "s"
	case a < 1e13:
		return "ms"
	case a < 1e16:
		return "us"
	}
	return "ns"
}

func newEpoch(t time.Time, unit string, fromNumber bool) Epoch {
	return Epoch{t.Unix(), t.UnixMilli(), t.UTC().Format(time.RFC3339), t.Local().Format(time.RFC3339), unit, fromNumber}
}

func parseEpoch(s, unit string) (Epoch, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		if unit == "auto" {
			unit = guessUnit(n)
		}
		scale, ok := unitScale[unit]
		if !ok {
			return Epoch{}, fmt.Errorf("unit must be one of auto, s, ms, us, ns")
		}
		if secs := n / scale; secs < minUnix || secs > maxUnix {
			return Epoch{}, fmt.Errorf("%d %s is outside the years 0000 to 9999; try --unit", n, unit)
		}
		var t time.Time
		switch unit {
		case "s":
			t = time.Unix(n, 0)
		case "ms":
			t = time.UnixMilli(n)
		case "us":
			t = time.UnixMicro(n)
		default:
			t = time.Unix(0, n)
		}
		return newEpoch(t, unit, true), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return newEpoch(t, "", false), nil
	}
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return newEpoch(t, "", false), nil
	}
	return Epoch{}, fmt.Errorf("time must be an integer timestamp, an RFC3339 time or a YYYY-MM-DD date")
}

func init() {
	register(Oracle{
		Name:  "epoch",
		Short: "Convert unix timestamps and dates",
		Long: "The time, unmasked. With no argument, the current time. An integer is read as a unix timestamp; " +
			"a date (RFC3339 such as 2023-11-14T22:13:20Z, or YYYY-MM-DD in UTC) is converted to one.\n\n" +
			"--unit auto guesses the unit of an integer by magnitude: under 1e10 is seconds, under 1e13 milliseconds, " +
			"under 1e16 microseconds, otherwise nanoseconds. The result names the unit it used; set --unit to override the guess.\n\n" +
			"A negative timestamp looks like a flag, so put -- before it: omen epoch -- -1",
		Example: "  omen epoch\n  omen epoch 1700000000\n  omen epoch --unit ms 1700000000000\n  omen epoch 2023-11-14\n  omen epoch -- -1",
		Params: []Param{
			{Name: "time", Usage: "timestamp or date to convert, `TIME`"},
			{Name: "unit", Default: "auto", Usage: "unit of an integer timestamp: auto, s, ms, us or ns, `UNIT`"},
		},
		Positional: "time",
		Cast: func(p Params) (Reading, error) {
			if _, ok := unitScale[p.Str("unit")]; !ok && p.Str("unit") != "auto" {
				return nil, fmt.Errorf("unit must be one of auto, s, ms, us, ns")
			}
			s := strings.TrimSpace(p.Str("time"))
			if s == "" {
				return newEpoch(time.Now(), "", false), nil
			}
			return parseEpoch(s, p.Str("unit"))
		},
	})
}
