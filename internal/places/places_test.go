package places

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
)

func names(ps []Place) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.String()
	}
	return strings.Join(out, "; ")
}

func TestSearch(t *testing.T) {
	cases := []struct {
		q     string
		limit int
		want  string
	}{
		{"chicago", 1, "Chicago, IL, US"},
		{"portland", 2, "Portland, OR, US; Portland, ME, US"},
		{"Springfield, IL", 5, "Springfield, IL, US"},
		{"springfield, il, us", 5, "Springfield, IL, US"},
		{"springfield il", 5, "Springfield, IL, US"},
		{"springfield,", 1, "Springfield, MO, US"},
		{"paris fr", 1, "Paris, FR"},
		{"paris, us", 1, "Paris, TX, US"},
		{"new york ny", 1, "New York City, NY, US"},
		{"new de", 1, "New Delhi, IN"},
		{"SAO PAULO", 1, "São Paulo, BR"},
		{"łódź", 1, "Łódź, PL"},
		{"lodz", 1, "Łódź, PL"},
		{"zu\u0308rich", 1, "Zürich, ZH, CH"},
		{"zuerich", 1, "Zürich, ZH, CH"},
		{"xian", 1, "Xi’an, CN"},
		{"  paris   ", 1, "Paris, FR"},
		{"paris, zz", 5, ""},
		{"paris, france", 1, "Paris, FR"},
		{"paris france", 1, "Paris, FR"},
		{"chicago, illinois", 1, "Chicago, IL, US"},
		{"chicago illinois usa", 1, "Chicago, IL, US"},
		{"london, united kingdom", 1, "London, ENG, GB"},
		{"london uk", 1, "London, ENG, GB"},
		{"london, England", 1, "London, ENG, GB"},
		{"toronto canada", 1, "Toronto, CA"},
		{"seoul south korea", 1, "Seoul, KR"},
		{"moscow, russia", 1, "Moscow, RU"},
		{"sarajevo, bosnia & herzegovina", 1, "Sarajevo, BA"},
		{"abidjan ivory coast", 1, "Abidjan, CI"},
		{"tbilisi georgia", 1, "Tbilisi, GE"},
		{"atlanta, georgia", 1, "Atlanta, GA, US"},
		{"albany new york", 1, "Albany, NY, US"},
		{"washington, d. c.", 1, "Washington, DC, US"},
		{"washington d. c.", 1, "Washington, DC, US"},
		{"washington, dc.us", 1, "Washington, DC, US"},
		{"washington dc.us", 1, "Washington, DC, US"},
		{"washington, d.c. u.s.a.", 1, "Washington, DC, US"},
		{"washington, d.c", 1, "Washington, DC, US"},
		{"paris, narnia", 5, ""},
		{"paris narnia", 5, ""},
		{"paris, france narnia", 5, ""},
		{"london, scotland", 5, ""},
		{"port washington", 1, "Port Washington, NY, US"},
		{strings.Repeat("a ", maxQueryBytes/2), 1, ""},
		{strings.Repeat(".", maxQueryBytes), 1, ""},
		{"", 5, ""},
		{" ,fr", 5, ""},
		{"%", 5, ""},
		{"\xff", 5, ""},
		{"paris", 0, ""},
		{"paris" + strings.Repeat(" ", maxQueryBytes-5), 1, "Paris, FR"},
		{"paris" + strings.Repeat(" ", maxQueryBytes-4), 1, ""},
	}
	for _, c := range cases {
		if got := names(Search(c.q, c.limit)); got != c.want {
			t.Errorf("Search(%.40q, %d) = %q, want %q", c.q, c.limit, got, c.want)
		}
	}
}

func TestSearchOrder(t *testing.T) {
	all := cities()
	at := func(p Place) int { return slices.IndexFunc(all, func(c city) bool { return c.Place == p }) }
	got := Search("york", 1000)
	last, later := -1, false
	for _, p := range got {
		if starts := strings.HasPrefix(fold(p.Name), "york"); starts && later {
			t.Fatalf("%s comes after a word-start match", p)
		} else if !starts && !later {
			last, later = -1, true
		}
		if i := at(p); i <= last {
			t.Errorf("%s is out of population order", p)
		} else {
			last = i
		}
	}
	if !later || len(got) < 5 {
		t.Errorf("%d matches, word starts among them: %v", len(got), later)
	}
	if short := Search("york", 5); !slices.Equal(short, got[:5]) {
		t.Errorf("limit 5 gave %s", names(short))
	}
}

func TestBest(t *testing.T) {
	cases := []struct{ q, want string }{
		{"paris", "Paris, FR; Paris, TX, US"},
		// A bigger city that only starts with it doesn't win over the exact name.
		{"bath", "Bath, ENG, GB"},
		{"new york", "New York City, NY, US"},
		{"paris fr", "Paris, FR"},
		{"washington, d.c.", "Washington, DC, US"},
		{"washington d.c.", "Washington, DC, US"},
		{"st. louis, mo", "St. Louis, MO, US"},
		{"nowhere at all", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := names(Best(c.q)); got != c.want {
			t.Errorf("Best(%q) = %q, want %q", c.q, got, c.want)
		}
	}
}

// A misspelled code in the table would silently narrow to nothing.
func TestAreas(t *testing.T) {
	known := map[area]bool{}
	for _, c := range cities() {
		known[area{c.Country, ""}] = true
		known[area{c.Country, c.Region}] = true
	}
	states := 0
	for name, as := range areas() {
		if name == "" || len(strings.Fields(name)) > maxTailWords-2 {
			t.Errorf("unusable name %q", name)
		}
		for _, a := range as {
			if len(a.country) != 2 || a.region != "" && !known[a] {
				t.Errorf("%q: no cities in %v", name, a)
			}
			if a.country == "US" && a.region != "" {
				states++
			}
		}
	}
	if states != 51 {
		t.Errorf("%d states", states)
	}
}

func TestData(t *testing.T) {
	if n := len(cities()); n < 30000 {
		t.Fatalf("%d cities", n)
	}
	zones := map[string]bool{}
	for _, c := range cities() {
		if !zones[c.TZ] {
			if _, err := time.LoadLocation(c.TZ); err != nil || c.TZ == "" || c.TZ == "Local" {
				t.Errorf("%s: zone %q: %v", c, c.TZ, err)
			}
			zones[c.TZ] = true
		}
		lat, errLat := strconv.ParseFloat(c.Lat, 64)
		lon, errLon := strconv.ParseFloat(c.Lon, 64)
		if errLat != nil || errLon != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			t.Errorf("%s: at %s, %s", c, c.Lat, c.Lon)
		}
		if len(c.Country) != 2 || len(c.String()) > 128 || strings.Contains(c.Name, "://") || !strings.ContainsFunc(c.Name, unicode.IsLetter) {
			t.Errorf("%s: unusable", c)
		}
		for _, k := range c.keys {
			if k == "  " || strings.ContainsFunc(k, func(r rune) bool { return r > unicode.MaxASCII }) {
				t.Errorf("%s can't be typed on a plain keyboard: %q", c, k)
			}
		}
	}
}

func BenchmarkSearch(b *testing.B) {
	for b.Loop() {
		Search("springfield il", 10)
	}
}
