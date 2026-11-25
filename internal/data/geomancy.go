package data

type GeoFigure struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
	Element string `json:"element"`
	Planet  string `json:"planet"`
	// Nature is favourable, unfavourable or mixed.
	Nature string `json:"nature"`
	// Lines are the points on Fire, Air, Water and Earth, each 1 or 2.
	Lines [4]int `json:"lines"`
}

var GeoFigures = []GeoFigure{
	{"Via", "Road", "Water", "Moon", "mixed", [4]int{1, 1, 1, 1}},
	{"Populus", "People", "Water", "Moon", "mixed", [4]int{2, 2, 2, 2}},
	{"Albus", "White", "Water", "Mercury", "favourable", [4]int{2, 2, 1, 2}},
	{"Coniunctio", "Conjunction", "Air", "Mercury", "mixed", [4]int{2, 1, 1, 2}},
	{"Puella", "Girl", "Water", "Venus", "favourable", [4]int{1, 2, 1, 1}},
	{"Amissio", "Loss", "Fire", "Venus", "unfavourable", [4]int{1, 2, 1, 2}},
	{"Fortuna Major", "Greater Fortune", "Earth", "Sun", "favourable", [4]int{2, 2, 1, 1}},
	{"Fortuna Minor", "Lesser Fortune", "Fire", "Sun", "mixed", [4]int{1, 1, 2, 2}},
	{"Puer", "Boy", "Fire", "Mars", "mixed", [4]int{1, 1, 2, 1}},
	{"Rubeus", "Red", "Air", "Mars", "unfavourable", [4]int{2, 1, 2, 2}},
	{"Acquisitio", "Gain", "Air", "Jupiter", "favourable", [4]int{2, 1, 2, 1}},
	{"Laetitia", "Joy", "Air", "Jupiter", "favourable", [4]int{1, 2, 2, 2}},
	{"Carcer", "Prison", "Earth", "Saturn", "unfavourable", [4]int{1, 2, 2, 1}},
	{"Tristitia", "Sorrow", "Earth", "Saturn", "unfavourable", [4]int{2, 2, 2, 1}},
	{"Caput Draconis", "Head of the Dragon", "Earth", "North Node", "favourable", [4]int{2, 1, 1, 1}},
	{"Cauda Draconis", "Tail of the Dragon", "Fire", "South Node", "unfavourable", [4]int{1, 1, 1, 2}},
}

// GeoFigureByLines finds the figure with the given points per line.
func GeoFigureByLines(lines [4]int) GeoFigure {
	for _, f := range GeoFigures {
		if f.Lines == lines {
			return f
		}
	}
	panic("geomancy: unreachable, all 16 line patterns are present")
}
