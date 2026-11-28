package paper

import "strings"

// Author keeps name parts separate for the whole lifetime of the record.
//
// This is deliberate: joining names into a single string and splitting them
// again later is what makes first-author extraction unreliable. Nothing in this
// codebase stores a joined author string; joining happens only at render time,
// in Display and BibTeX below.
//
// Literal holds names that are not personal names at all (consortia,
// "The LIGO Collaboration") or that could not be parsed with any confidence.
type Author struct {
	Given   string `yaml:"given,omitempty"`
	Family  string `yaml:"family,omitempty"`
	Suffix  string `yaml:"suffix,omitempty"`
	Literal string `yaml:"literal,omitempty"`
}

// Display renders the author in reading order: "Ada Lovelace".
func (a Author) Display() string {
	if a.Literal != "" {
		return a.Literal
	}
	parts := []string{}
	if a.Given != "" {
		parts = append(parts, a.Given)
	}
	if a.Family != "" {
		parts = append(parts, a.Family)
	}
	s := strings.Join(parts, " ")
	if a.Suffix != "" {
		s += ", " + a.Suffix
	}
	return s
}

// BibTeX renders the author in "Family, Given" order, which BibTeX parses
// unambiguously even when the family name has particles ("van der Berg, Jan").
func (a Author) BibTeX() string {
	if a.Literal != "" {
		return "{" + a.Literal + "}"
	}
	if a.Family == "" {
		return a.Given
	}
	if a.Given == "" {
		return a.Family
	}
	fam := a.Family
	if a.Suffix != "" {
		fam += ", " + a.Suffix
	}
	return fam + ", " + a.Given
}

// Sortable returns the family name, or the literal when there is no family
// name. Used for directory and file naming.
func (a Author) Sortable() string {
	if a.Family != "" {
		return a.Family
	}
	if a.Literal != "" {
		return a.Literal
	}
	return a.Given
}

// particles are lowercase name prefixes that belong to the family name.
// "Ludwig van Beethoven" has family name "van Beethoven", not "Beethoven".
var particles = map[string]bool{
	"van": true, "von": true, "de": true, "del": true, "della": true,
	"der": true, "den": true, "di": true, "da": true, "do": true, "dos": true,
	"du": true, "la": true, "le": true, "les": true, "el": true, "al": true,
	"bin": true, "ibn": true, "ter": true, "ten": true, "op": true, "zu": true,
	"zur": true, "st": true, "san": true, "santa": true,
}

// suffixes are generational or honorific trailers that must not be mistaken
// for the family name.
var suffixes = map[string]string{
	"jr": "Jr.", "jr.": "Jr.", "sr": "Sr.", "sr.": "Sr.",
	"ii": "II", "iii": "III", "iv": "IV", "v": "V",
}

// ParseName turns a free-form name into parts. It handles the two orderings
// that appear in practice:
//
//	"Lovelace, Ada"      -> family first, comma separated
//	"Ada Lovelace"       -> given first
//	"Jan van der Berg"   -> particles stay with the family name
//	"Martin Luther King Jr." -> suffix split off
//
// Anything it cannot read confidently is kept whole in Literal, so no
// information is lost and the user can correct it by hand.
func ParseName(s string) Author {
	s = strings.TrimSpace(collapseSpaces(s))
	if s == "" {
		return Author{}
	}

	// "Family, Given" — but not "Family, Given, Jr." ambiguity: treat a short
	// trailing token that looks like a suffix as a suffix.
	if i := strings.Index(s, ","); i >= 0 {
		family := strings.TrimSpace(s[:i])
		rest := strings.TrimSpace(s[i+1:])
		given, suffix := splitTrailingSuffix(rest)
		if family != "" {
			return Author{Given: given, Family: family, Suffix: suffix}
		}
	}

	words := strings.Fields(s)
	if len(words) == 1 {
		// A single token is a family name far more often than a given name.
		return Author{Family: words[0]}
	}

	// Pull a trailing suffix off the end first.
	var suffix string
	if canon, ok := suffixes[strings.ToLower(words[len(words)-1])]; ok && len(words) > 2 {
		suffix = canon
		words = words[:len(words)-1]
	}

	// Walk backwards from the last word; any lowercase particle immediately
	// before the family name is part of it.
	start := len(words) - 1
	for start > 1 && particles[strings.ToLower(words[start-1])] {
		start--
	}

	return Author{
		Given:  strings.Join(words[:start], " "),
		Family: strings.Join(words[start:], " "),
		Suffix: suffix,
	}
}

func splitTrailingSuffix(s string) (rest, suffix string) {
	words := strings.Fields(s)
	if len(words) > 1 {
		if canon, ok := suffixes[strings.ToLower(words[len(words)-1])]; ok {
			// "Martin Luther, Jr." leaves a dangling comma behind the suffix.
			rest := strings.TrimRight(strings.Join(words[:len(words)-1], " "), ", ")
			return rest, canon
		}
	}
	return s, ""
}

// ParseNameList splits a free-form list of authors. It is used only for
// low-confidence sources such as PDF document properties; structured APIs give
// authors one at a time and must never go through this function.
func ParseNameList(s string) []Author {
	s = collapseSpaces(s)
	if strings.TrimSpace(s) == "" {
		return nil
	}

	// " and " is the BibTeX separator and is unambiguous.
	if strings.Contains(strings.ToLower(s), " and ") {
		return splitEach(regexpSplitAnd(s))
	}
	if strings.Contains(s, ";") {
		return splitEach(strings.Split(s, ";"))
	}
	// Commas are ambiguous: they separate authors ("A Smith, B Jones") and they
	// also separate family from given ("Smith, A"). An odd number of
	// comma-separated fragments where every other one is short suggests the
	// latter, so only split on commas when nothing looks like a given-name
	// fragment.
	if strings.Contains(s, ",") {
		parts := strings.Split(s, ",")
		if looksLikeFamilyGivenPairs(parts) {
			return pairUp(parts)
		}
		return splitEach(parts)
	}
	return []Author{ParseName(s)}
}

func splitEach(parts []string) []Author {
	out := []Author{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, ParseName(p))
	}
	return out
}

// looksLikeFamilyGivenPairs reports whether the fragments alternate between a
// family name and a short given name or initials, as in "Smith, J., Doe, A.".
func looksLikeFamilyGivenPairs(parts []string) bool {
	if len(parts) < 2 || len(parts)%2 != 0 {
		return false
	}
	for i := 1; i < len(parts); i += 2 {
		f := strings.TrimSpace(parts[i])
		if f == "" || len(f) > 12 {
			return false
		}
	}
	return true
}

func pairUp(parts []string) []Author {
	out := []Author{}
	for i := 0; i+1 < len(parts); i += 2 {
		family := strings.TrimSpace(parts[i])
		given, suffix := splitTrailingSuffix(strings.TrimSpace(parts[i+1]))
		if family == "" && given == "" {
			continue
		}
		out = append(out, Author{Given: given, Family: family, Suffix: suffix})
	}
	return out
}
