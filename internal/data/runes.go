package data

type Rune struct {
	Glyph      string
	Name       string
	Sound      string
	Upright    string
	Merkstave  string
	Reversible bool
}

// Elder Futhark in aett order: Freyr's, Heimdall's, Tyr's.
var Runes = []Rune{
	{"ᚠ", "Fehu", "f", "Wealth, abundance, new income", "Loss, stagnation, greed", true},
	{"ᚢ", "Uruz", "u", "Strength, vitality, health", "Weakness, missed chance, sickness", true},
	{"ᚦ", "Thurisaz", "th", "Defence, a gateway, protection", "Danger, spite, compulsion", true},
	{"ᚨ", "Ansuz", "a", "Message, wisdom, inspiration", "Misunderstanding, manipulation", true},
	{"ᚱ", "Raidho", "r", "Journey, rhythm, right action", "Delay, crisis, a broken path", true},
	{"ᚲ", "Kenaz", "k", "Torch, knowledge, creativity", "Extinguished fire, ignorance, a blocked craft", true},
	{"ᚷ", "Gebo", "g", "Gift, exchange, partnership", "", false},
	{"ᚹ", "Wunjo", "w", "Joy, harmony, fellowship", "Sorrow, strife, alienation", true},
	{"ᚺ", "Hagalaz", "h", "Hail, disruption, forces beyond control", "", false},
	{"ᚾ", "Nauthiz", "n", "Need, constraint, endurance", "", false},
	{"ᛁ", "Isa", "i", "Ice, stillness, a pause", "", false},
	{"ᛃ", "Jera", "j", "Harvest, cycles, reward in due season", "", false},
	{"ᛇ", "Eihwaz", "ei", "Yew, endurance, defence, transition", "", false},
	{"ᛈ", "Perthro", "p", "Mystery, chance, the hidden revealed", "Stagnation, bad luck, secrets kept", true},
	{"ᛉ", "Algiz", "z", "Protection, the elk, a higher connection", "Vulnerability, hidden danger", true},
	{"ᛊ", "Sowilo", "s", "Sun, success, life force", "", false},
	{"ᛏ", "Tiwaz", "t", "Justice, honour, victory through sacrifice", "Injustice, imbalance, defeat", true},
	{"ᛒ", "Berkano", "b", "Birch, growth, renewal, family", "Stagnation, family troubles, carelessness", true},
	{"ᛖ", "Ehwaz", "e", "Horse, trust, steady progress", "Restlessness, mistrust, a stalled journey", true},
	{"ᛗ", "Mannaz", "m", "Humanity, the self, cooperation", "Isolation, manipulation, self-deceit", true},
	{"ᛚ", "Laguz", "l", "Water, flow, intuition", "Confusion, fear, a drained flow", true},
	{"ᛜ", "Ingwaz", "ng", "Fertility, gestation, potential stored", "", false},
	{"ᛞ", "Dagaz", "d", "Day, breakthrough, awakening", "", false},
	{"ᛟ", "Othala", "o", "Heritage, home, inherited wealth", "Loss of home, prejudice, bondage to the past", true},
}
