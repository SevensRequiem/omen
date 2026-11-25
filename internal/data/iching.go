package data

type Trigram struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	// Lines run bottom to top; true is yang.
	Lines [3]bool `json:"-"`
}

type Hexagram struct {
	Number  int     `json:"number"`
	Name    string  `json:"name"`
	English string  `json:"english"`
	Glyph   string  `json:"glyph"`
	Upper   Trigram `json:"upper"`
	Lower   Trigram `json:"lower"`
}

// Lines returns the six lines bottom to top, true for yang.
func (h Hexagram) Lines() [6]bool {
	return [6]bool{h.Lower.Lines[0], h.Lower.Lines[1], h.Lower.Lines[2], h.Upper.Lines[0], h.Upper.Lines[1], h.Upper.Lines[2]}
}

var trigrams = [8]Trigram{
	{"Qian", "Heaven", [3]bool{true, true, true}},
	{"Kun", "Earth", [3]bool{false, false, false}},
	{"Zhen", "Thunder", [3]bool{true, false, false}},
	{"Kan", "Water", [3]bool{false, true, false}},
	{"Gen", "Mountain", [3]bool{false, false, true}},
	{"Xun", "Wind", [3]bool{false, true, true}},
	{"Li", "Fire", [3]bool{true, false, true}},
	{"Dui", "Lake", [3]bool{true, true, false}},
}

const (
	hv, ea, th, wa, mo, wi, fi, la = 0, 1, 2, 3, 4, 5, 6, 7
)

// kingWen is the traditional order: pinyin, English, upper trigram, lower trigram.
var kingWen = [64]struct {
	name, english string
	upper, lower  int
}{
	{"Qian", "The Creative", hv, hv}, {"Kun", "The Receptive", ea, ea},
	{"Zhun", "Difficulty at the Beginning", wa, th}, {"Meng", "Youthful Folly", mo, wa},
	{"Xu", "Waiting", wa, hv}, {"Song", "Conflict", hv, wa},
	{"Shi", "The Army", ea, wa}, {"Bi", "Holding Together", wa, ea},
	{"Xiao Chu", "Small Taming", wi, hv}, {"Lu", "Treading", hv, la},
	{"Tai", "Peace", ea, hv}, {"Pi", "Standstill", hv, ea},
	{"Tong Ren", "Fellowship with Men", hv, fi}, {"Da You", "Great Possession", fi, hv},
	{"Qian", "Modesty", ea, mo}, {"Yu", "Enthusiasm", th, ea},
	{"Sui", "Following", la, th}, {"Gu", "Work on the Decayed", mo, wi},
	{"Lin", "Approach", ea, la}, {"Guan", "Contemplation", wi, ea},
	{"Shi He", "Biting Through", fi, th}, {"Bi", "Grace", mo, fi},
	{"Bo", "Splitting Apart", mo, ea}, {"Fu", "Return", ea, th},
	{"Wu Wang", "Innocence", hv, th}, {"Da Chu", "Great Taming", mo, hv},
	{"Yi", "Nourishment", mo, th}, {"Da Guo", "Great Exceeding", la, wi},
	{"Kan", "The Abysmal", wa, wa}, {"Li", "The Clinging", fi, fi},
	{"Xian", "Influence", la, mo}, {"Heng", "Duration", th, wi},
	{"Dun", "Retreat", hv, mo}, {"Da Zhuang", "Great Power", th, hv},
	{"Jin", "Progress", fi, ea}, {"Ming Yi", "Darkening of the Light", ea, fi},
	{"Jia Ren", "The Family", wi, fi}, {"Kui", "Opposition", fi, la},
	{"Jian", "Obstruction", wa, mo}, {"Jie", "Deliverance", th, wa},
	{"Sun", "Decrease", mo, la}, {"Yi", "Increase", wi, th},
	{"Guai", "Breakthrough", la, hv}, {"Gou", "Coming to Meet", hv, wi},
	{"Cui", "Gathering Together", la, ea}, {"Sheng", "Pushing Upward", ea, wi},
	{"Kun", "Oppression", la, wa}, {"Jing", "The Well", wa, wi},
	{"Ge", "Revolution", la, fi}, {"Ding", "The Cauldron", fi, wi},
	{"Zhen", "The Arousing", th, th}, {"Gen", "Keeping Still", mo, mo},
	{"Jian", "Development", wi, mo}, {"Gui Mei", "The Marrying Maiden", th, la},
	{"Feng", "Abundance", th, fi}, {"Lu", "The Wanderer", fi, mo},
	{"Xun", "The Gentle", wi, wi}, {"Dui", "The Joyous", la, la},
	{"Huan", "Dispersion", wi, wa}, {"Jie", "Limitation", wa, la},
	{"Zhong Fu", "Inner Truth", wi, la}, {"Xiao Guo", "Small Exceeding", th, mo},
	{"Ji Ji", "After Completion", wa, fi}, {"Wei Ji", "Before Completion", fi, wa},
}

var Hexagrams = buildHexagrams()

func buildHexagrams() []Hexagram {
	hs := make([]Hexagram, len(kingWen))
	for i, k := range kingWen {
		hs[i] = Hexagram{i + 1, k.name, k.english, string(rune(0x4DC0 + i)), trigrams[k.upper], trigrams[k.lower]}
	}
	return hs
}

// HexagramByLines finds the hexagram with the given lines, bottom to top.
func HexagramByLines(lines [6]bool) Hexagram {
	for _, h := range Hexagrams {
		if h.Lines() == lines {
			return h
		}
	}
	panic("iching: unreachable, all 64 line patterns are present")
}
