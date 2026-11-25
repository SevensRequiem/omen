package oracle

import (
	"net/url"
	"strconv"
	"testing"

	"github.com/SevensRequiem/omen/internal/data"
)

func run(t *testing.T, name string, kv ...string) (Reading, error) {
	t.Helper()
	o, ok := Find(name)
	if !ok {
		t.Fatalf("%s not registered", name)
	}
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	env, err := o.Run(v)
	if err != nil {
		return nil, err
	}
	return env.Result, nil
}

func TestTarotSpreads(t *testing.T) {
	cases := []struct {
		spread string
		name   string
		labels []string
	}{
		{"one", "one", spreads["one"]},
		{"three", "three", spreads["three"]},
		{"cross", "cross", spreads["cross"]},
		{"celtic", "celtic", spreads["celtic"]},
		{"CELTIC", "celtic", spreads["celtic"]},
		{"3", "three", spreads["three"]},
		{"10", "celtic", spreads["celtic"]},
		{"1", "one", spreads["one"]},
		{"7", "7 cards", nil},
	}
	for _, c := range cases {
		r, err := run(t, "tarot", "spread", c.spread)
		if err != nil {
			t.Fatalf("%s: %v", c.spread, err)
		}
		got := r.(Tarot)
		n := len(c.labels)
		if n == 0 {
			n, _ = strconv.Atoi(c.spread)
		}
		if got.Spread != c.name || len(got.Cards) != n {
			t.Fatalf("%s: spread %q with %d cards", c.spread, got.Spread, len(got.Cards))
		}
		for i, card := range got.Cards {
			want := ""
			if c.labels != nil {
				want = c.labels[i]
			}
			if card.Position != want {
				t.Fatalf("%s: card %d position %q, want %q", c.spread, i, card.Position, want)
			}
		}
	}
}

func TestTarotErrors(t *testing.T) {
	for _, s := range []string{"0", "11", "-1", "bogus", ""} {
		if _, err := run(t, "tarot", "spread", s); err == nil {
			t.Errorf("spread %q accepted", s)
		}
	}
	if _, err := run(t, "tarot", "upright", "maybe"); err == nil {
		t.Error("bad upright accepted")
	}
}

func TestTarotUprightAndUnique(t *testing.T) {
	for range 200 {
		r, err := run(t, "tarot", "spread", "celtic", "upright", "true")
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for _, c := range r.(Tarot).Cards {
			if c.Reversed {
				t.Fatal("reversed card with --upright")
			}
			if seen[c.Name] {
				t.Fatalf("%s repeated", c.Name)
			}
			seen[c.Name] = true
		}
	}
	reversed := false
	for range 200 {
		r, _ := run(t, "tarot", "spread", "10")
		for _, c := range r.(Tarot).Cards {
			reversed = reversed || c.Reversed
		}
	}
	if !reversed {
		t.Error("nothing reversed without --upright")
	}
}

func TestTarotDeck(t *testing.T) {
	if len(data.TarotDeck) != 78 {
		t.Fatalf("%d cards", len(data.TarotDeck))
	}
	seen := map[string]bool{}
	for i, c := range data.TarotDeck {
		if seen[c.Name] {
			t.Errorf("duplicate %s", c.Name)
		}
		seen[c.Name] = true
		if i < 22 {
			if c.Arcana != "Major" || c.Number != i || c.Attribution == "" {
				t.Errorf("bad major %d %+v", i, c)
			}
			continue
		}
		want := c.Rank + " of " + c.Suit
		if c.Arcana != "Minor" || c.Name != want || c.Element == "" {
			t.Errorf("bad minor %d %+v", i, c)
		}
	}
	if data.Roman(16) != "XVI" || data.Roman(0) != "0" || data.Roman(19) != "XIX" {
		t.Error("roman numerals")
	}
}

func TestRunes(t *testing.T) {
	if len(data.Runes) != 24 {
		t.Fatalf("%d runes", len(data.Runes))
	}
	fixed := 0
	for _, r := range data.Runes {
		if !r.Reversible {
			fixed++
		}
		if r.Reversible != (r.Merkstave != "") {
			t.Errorf("%s merkstave mismatch", r.Name)
		}
	}
	if fixed != 9 {
		t.Errorf("%d non-reversible runes", fixed)
	}
	for _, c := range []struct {
		n   string
		err bool
		len int
	}{{"0", true, 0}, {"10", true, 0}, {"x", true, 0}, {"1", false, 1}, {"3", false, 3}, {"9", false, 9}} {
		r, err := run(t, "runes", "count", c.n)
		if (err != nil) != c.err {
			t.Fatalf("count %s: %v", c.n, err)
		}
		if err == nil && len(r.(Runes).Runes) != c.len {
			t.Fatalf("count %s: %d runes", c.n, len(r.(Runes).Runes))
		}
	}
	for range 200 {
		r, _ := run(t, "runes", "count", "9", "upright", "true")
		seen := map[string]bool{}
		for _, d := range r.(Runes).Runes {
			if d.Reversed || seen[d.Name] {
				t.Fatalf("bad draw %+v", d)
			}
			seen[d.Name] = true
		}
	}
	r, _ := run(t, "runes", "count", "3")
	want := []string{"Urd (past)", "Verdandi (present)", "Skuld (future)"}
	for i, d := range r.(Runes).Runes {
		if d.Position != want[i] {
			t.Errorf("norn %d: %q", i, d.Position)
		}
	}
	for range 500 {
		r, _ := run(t, "runes", "count", "9")
		for _, d := range r.(Runes).Runes {
			if d.Reversed && d.Meaning == "" {
				t.Fatalf("%s reversed without meaning", d.Name)
			}
			for _, fx := range data.Runes {
				if fx.Name == d.Name && !fx.Reversible && d.Reversed {
					t.Fatalf("%s reversed", d.Name)
				}
			}
		}
	}
}

func TestHexagramData(t *testing.T) {
	if len(data.Hexagrams) != 64 {
		t.Fatalf("%d hexagrams", len(data.Hexagrams))
	}
	seen := map[[6]bool]int{}
	for i, h := range data.Hexagrams {
		if h.Number != i+1 || h.Glyph != string(rune(0x4DC0+i)) {
			t.Errorf("hexagram %d misnumbered", i+1)
		}
		if j, dup := seen[h.Lines()]; dup {
			t.Errorf("hexagram %d duplicates %d", h.Number, j)
		}
		seen[h.Lines()] = h.Number
	}
	if data.Hexagrams[10].Name != "Tai" || data.Hexagrams[10].Upper.Image != "Earth" || data.Hexagrams[10].Lower.Image != "Heaven" {
		t.Error("hexagram 11 is not Tai")
	}
}

func TestIChing(t *testing.T) {
	for _, m := range []string{"coins", "yarrow"} {
		counts := map[int]int{}
		for range 3000 {
			r, err := run(t, "iching", "method", m)
			if err != nil {
				t.Fatal(err)
			}
			ic := r.(IChing)
			if len(ic.Lines) != 6 {
				t.Fatalf("%d lines", len(ic.Lines))
			}
			var changing []int
			for i, v := range ic.Lines {
				if v < 6 || v > 9 {
					t.Fatalf("line value %d", v)
				}
				counts[v]++
				if v == 6 || v == 9 {
					changing = append(changing, i+1)
				}
			}
			if len(changing) != len(ic.Changing) {
				t.Fatalf("changing %v vs %v", changing, ic.Changing)
			}
			if len(changing) == 0 {
				if ic.Relating != nil {
					t.Fatal("relating without changing lines")
				}
				continue
			}
			p, q := ic.Primary.Lines(), ic.Relating.Lines()
			for i := range p {
				isChanging := ic.Lines[i] == 6 || ic.Lines[i] == 9
				if (p[i] != q[i]) != isChanging {
					t.Fatalf("line %d: primary %v relating %v value %d", i+1, p[i], q[i], ic.Lines[i])
				}
			}
		}
		if counts[8] < counts[6]*2 {
			t.Errorf("%s: odds look wrong %v", m, counts)
		}
	}
	if _, err := run(t, "iching", "method", "dice"); err == nil {
		t.Error("bad method accepted")
	}
}

func TestGeomancyData(t *testing.T) {
	if len(data.GeoFigures) != 16 {
		t.Fatalf("%d figures", len(data.GeoFigures))
	}
	seen := map[[4]int]bool{}
	names := map[string]bool{}
	for _, f := range data.GeoFigures {
		if seen[f.Lines] || names[f.Name] {
			t.Errorf("duplicate %s", f.Name)
		}
		seen[f.Lines], names[f.Name] = true, true
	}
}

func TestGeomancyInvariants(t *testing.T) {
	sum := func(a, b [4]int) [4]int {
		var o [4]int
		for i := range o {
			o[i] = 2 - (a[i]+b[i])%2
		}
		return o
	}
	for range 500 {
		r, err := run(t, "geomancy")
		if err != nil {
			t.Fatal(err)
		}
		f := r.(Geomancy).Figures
		if len(f) != 16 {
			t.Fatalf("%d figures", len(f))
		}
		points := 0
		for _, l := range f[14].Lines {
			points += l
		}
		if points%2 != 0 {
			t.Fatalf("judge has %d points", points)
		}
		for i := range 4 {
			for j := range 4 {
				if f[4+i].Lines[j] != f[j].Lines[i] {
					t.Fatal("daughters are not the transposed mothers")
				}
			}
		}
		parents := [][3]int{{8, 0, 1}, {9, 2, 3}, {10, 4, 5}, {11, 6, 7}, {12, 8, 9}, {13, 10, 11}, {14, 12, 13}, {15, 0, 14}}
		for _, p := range parents {
			if f[p[0]].Lines != sum(f[p[1]].Lines, f[p[2]].Lines) {
				t.Fatalf("%s is not %s + %s", f[p[0]].Position, f[p[1]].Position, f[p[2]].Position)
			}
		}
		if f[14].Name == "" || f[0].Meaning == "" {
			t.Fatal("figures not named")
		}
	}
}

// Anchors against the traditional tables, so a swapped pattern can't hide
// behind the structural checks above.
func TestHexagramAnchors(t *testing.T) {
	y, n := true, false
	cases := []struct {
		number int
		lines  [6]bool
	}{
		{11, [6]bool{y, y, y, n, n, n}},
		{28, [6]bool{n, y, y, y, y, n}},
		{57, [6]bool{n, y, y, n, y, y}},
		{58, [6]bool{y, y, n, y, y, n}},
		{61, [6]bool{y, y, n, n, y, y}},
		{63, [6]bool{y, n, y, n, y, n}},
	}
	for _, c := range cases {
		if got := data.HexagramByLines(c.lines).Number; got != c.number {
			t.Errorf("lines %v: got hexagram %d, want %d", c.lines, got, c.number)
		}
	}
}

func TestGeomancyAnchors(t *testing.T) {
	cases := []struct {
		name  string
		lines [4]int
	}{
		{"Via", [4]int{1, 1, 1, 1}},
		{"Populus", [4]int{2, 2, 2, 2}},
		{"Acquisitio", [4]int{2, 1, 2, 1}},
		{"Amissio", [4]int{1, 2, 1, 2}},
		{"Laetitia", [4]int{1, 2, 2, 2}},
		{"Tristitia", [4]int{2, 2, 2, 1}},
		{"Caput Draconis", [4]int{2, 1, 1, 1}},
		{"Cauda Draconis", [4]int{1, 1, 1, 2}},
		{"Fortuna Major", [4]int{2, 2, 1, 1}},
		{"Puer", [4]int{1, 1, 2, 1}},
		{"Puella", [4]int{1, 2, 1, 1}},
		{"Albus", [4]int{2, 2, 1, 2}},
		{"Rubeus", [4]int{2, 1, 2, 2}},
		{"Carcer", [4]int{1, 2, 2, 1}},
		{"Coniunctio", [4]int{2, 1, 1, 2}},
		{"Fortuna Minor", [4]int{1, 1, 2, 2}},
	}
	for _, c := range cases {
		if got := data.GeoFigureByLines(c.lines).Name; got != c.name {
			t.Errorf("lines %v: got %s, want %s", c.lines, got, c.name)
		}
	}
}
