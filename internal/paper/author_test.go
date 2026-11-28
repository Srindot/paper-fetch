package paper

import "testing"

func TestParseName(t *testing.T) {
	cases := []struct {
		in                    string
		given, family, suffix string
	}{
		{"Ada Lovelace", "Ada", "Lovelace", ""},
		{"Lovelace, Ada", "Ada", "Lovelace", ""},
		{"Jonathan Ho", "Jonathan", "Ho", ""},
		{"Ludwig van Beethoven", "Ludwig", "van Beethoven", ""},
		{"Jan van der Berg", "Jan", "van der Berg", ""},
		{"Martin Luther King Jr.", "Martin Luther", "King", "Jr."},
		{"King, Martin Luther, Jr.", "Martin Luther", "King", "Jr."},
		{"Yann LeCun", "Yann", "LeCun", ""},
		{"Smith", "", "Smith", ""},
		{"J. R. R. Tolkien", "J. R. R.", "Tolkien", ""},
		{"Ana María Gómez de la Cruz", "Ana María Gómez", "de la Cruz", ""},
	}
	for _, c := range cases {
		got := ParseName(c.in)
		if got.Given != c.given || got.Family != c.family || got.Suffix != c.suffix {
			t.Errorf("ParseName(%q) = {%q %q %q}, want {%q %q %q}",
				c.in, got.Given, got.Family, got.Suffix, c.given, c.family, c.suffix)
		}
	}
}

// The shell version took the last whitespace-separated word as the surname,
// which turned "van der Berg" into "Berg" and dropped every particle.
func TestSortableKeepsParticles(t *testing.T) {
	if got := ParseName("Jan van der Berg").Sortable(); got != "van der Berg" {
		t.Errorf("Sortable() = %q, want %q", got, "van der Berg")
	}
}

func TestParseNameList(t *testing.T) {
	cases := []struct {
		in   string
		want []string // expected family names, in order
	}{
		{"Ho, Jonathan and Jain, Ajay and Abbeel, Pieter", []string{"Ho", "Jain", "Abbeel"}},
		{"Jonathan Ho; Ajay Jain; Pieter Abbeel", []string{"Ho", "Jain", "Abbeel"}},
		{"Jonathan Ho, Ajay Jain, Pieter Abbeel", []string{"Ho", "Jain", "Abbeel"}},
		{"Ho, J., Jain, A.", []string{"Ho", "Jain"}},
		{"Jonathan Ho", []string{"Ho"}},
	}
	for _, c := range cases {
		got := ParseNameList(c.in)
		if len(got) != len(c.want) {
			t.Errorf("ParseNameList(%q) returned %d authors, want %d (%v)", c.in, len(got), len(c.want), got)
			continue
		}
		for i := range got {
			if got[i].Family != c.want[i] {
				t.Errorf("ParseNameList(%q)[%d].Family = %q, want %q", c.in, i, got[i].Family, c.want[i])
			}
		}
	}
}

func TestBibTeXOrdering(t *testing.T) {
	a := ParseName("Jan van der Berg")
	if got := a.BibTeX(); got != "van der Berg, Jan" {
		t.Errorf("BibTeX() = %q", got)
	}
	group := Author{Literal: "The LIGO Collaboration"}
	if got := group.BibTeX(); got != "{The LIGO Collaboration}" {
		t.Errorf("group BibTeX() = %q", got)
	}
}
