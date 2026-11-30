package cli

import (
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/citations"
	"github.com/srindot/paper-fetch/internal/index"
)

func TestSearchTypesAQueryAndShowsAResearchersRecord(t *testing.T) {
	t.Setenv("FETCHPAPER_LIBRARY", t.TempDir())
	unicodeOK = true
	b := &browser{w: 160, h: 40, marks: map[string]bool{}}
	b.all = []*item{{e: index.Entry{Title: "DiSCo-SLAM: Distributed Scan Context", DOI: "10.1109/lra.2021.3138156"}}}
	b.loc = paneLibrary

	b.key([]byte{'S'})
	if !b.searching() {
		t.Fatal("S should open a search to type into")
	}
	for _, c := range "brendan englot" {
		b.key([]byte(string(c)))
	}
	if b.cites.search.query != "brendan englot" {
		t.Fatalf("query = %q", b.cites.search.query)
	}
	if !strings.Contains(hintKeysOf(b.hints()), "⏎") {
		t.Error("typing hints should say how to search")
	}

	// As if the search had come back.
	sr := b.cites.search
	sr.editing, sr.ran, sr.papers, sr.people = false, "brendan englot", 120, 1
	b.cites.roots[tabRefs] = nodesOf([]citations.Work{
		{ID: "W1", Title: "DiSCo-SLAM: Distributed Scan Context", DOI: "10.1109/LRA.2021.3138156", Year: 2022},
	})
	b.cites.roots[tabAuthors] = authorNodes([]citations.Author{{
		Name: "Brendan Englot", ID: "A1", Institution: "Stevens Institute of Technology", Country: "US",
		Works: 109, Cited: 9986, HIndex: 33, I10: 65, MeanCited2y: 3.5, ORCID: "0000-0002-7966-2917",
		Topics: []string{"Robotics and Sensor-Based Localization"},
		Years:  []citations.YearCount{{Year: 2023, Works: 10, Cited: 900}, {Year: 2024, Works: 11, Cited: 1300}, {Year: 2025, Works: 9, Cited: 1400}},
	}})

	c := newCanvas(90, 34)
	b.drawCites(c, rect{0, 0, 90, 34})
	text := strings.Join(screen(c), "\n")
	for _, want := range []string{"papers 1", "researchers 1", "brendan englot", "120 papers", "DiSCo-SLAM"} {
		if !strings.Contains(text, want) {
			t.Errorf("papers view lacks %q:\n%s", want, text)
		}
	}
	if got, _ := cellOf(c, "DiSCo-SLAM"); got.st.fg != foam {
		t.Error("a paper you own should be marked in the search too")
	}

	b.key([]byte{9}) // researchers
	c = newCanvas(90, 34)
	b.drawCites(c, rect{0, 0, 90, 34})
	text = strings.Join(screen(c), "\n")
	for _, want := range []string{"Brendan Englot", "ORCID 0000-0002-7966-2917", "Stevens Institute of Technology · US",
		"h-index 33", "i10 65", "papers 109", "cited 9,986", "3.5 citations per paper", "Robotics and Sensor-Based", "cited a year", "2023–2025"} {
		if !strings.Contains(text, want) {
			t.Errorf("researcher view lacks %q:\n%s", want, text)
		}
	}

	b.key([]byte{'/'})
	if !b.searching() {
		t.Error("/ should edit the query again")
	}
	b.key([]byte{0x1b})
	if b.searching() || b.cites == nil {
		t.Error("esc while editing should stop editing, keeping the results")
	}
	b.key([]byte{0x1b})
	if b.cites != nil {
		t.Error("esc should then close the search")
	}
}

func TestCommasAndNames(t *testing.T) {
	if commas(9986) != "9,986" || commas(1234567) != "1,234,567" || commas(12) != "12" {
		t.Error("commas")
	}
	if !looksLikeName("B. Englot", "Brendan Englot") || looksLikeName("distributed mpc", "Brendan Englot") {
		t.Error("looksLikeName")
	}
}
