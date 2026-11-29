package cli

import (
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/digest"
	"github.com/srindot/paper-fetch/internal/index"
)

func TestDigestRootListsRankedPreprints(t *testing.T) {
	t.Setenv("FETCHPAPER_LIBRARY", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	unicodeOK = true
	b := &browser{w: 160, h: 40, marks: map[string]bool{}}
	b.all = []*item{{e: index.Entry{Title: "Mine", ArxivID: "2611.00002", LibraryPath: "/x"}}}
	b.digest = &digestView{items: []digest.Ranked{
		{Entry: digest.Entry{ID: "2611.00001", Title: "Inflow Modelling for Helicopter Rotors", Primary: "eess.SY",
			Authors: []string{"Marjan Dodic"}, Abstract: "Glauert inflow."}, Score: 1, Why: []string{"inflow", "rotor"}},
		{Entry: digest.Entry{ID: "2611.00002", Title: "One you already have", Primary: "cs.RO"}, Score: 0.4},
	}}
	b.goTo(paneDigest, "")

	if b.rowCount() != 2 || b.currentDigest().ID != "2611.00001" {
		t.Fatalf("rows %d, current %+v", b.rowCount(), b.currentDigest())
	}
	if b.current() != nil {
		t.Error("a preprint is not a library paper; paper actions must not see one")
	}

	c := newCanvas(80, 10)
	b.drawDigestList(c, rect{0, 0, 80, 10})
	text := strings.Join(screen(c), "\n")
	if !strings.Contains(text, "100%  eess.SY") || !strings.Contains(text, "40%  cs.RO") {
		t.Errorf("list:\n%s", text)
	}
	if got, _ := cellOf(c, b.g().check+" One you already have"); got.st.fg != foam {
		t.Error("a preprint you already own should be ticked in foam")
	}

	p := newCanvas(60, 24)
	b.previewDigest(p, rect{0, 0, 60, 24})
	pt := strings.Join(screen(p), "\n")
	for _, want := range []string{"Inflow Modelling", "Marjan Dodic", "matches your inflow · rotor", "ABSTRACT", "arxiv.org/abs/2611.00001"} {
		if !strings.Contains(pt, want) {
			t.Errorf("preview lacks %q:\n%s", want, pt)
		}
	}

	if !strings.Contains(hintKeysOf(b.hints()), "⏎ y u P s R") {
		t.Errorf("digest hints = %q", hintKeysOf(b.hints()))
	}
	b.key([]byte{'j'})
	if b.currentDigest().ID != "2611.00002" {
		t.Error("j should move down the digest")
	}
	b.key([]byte{'h'})
	if b.loc != paneRoot || b.cursor != 3 {
		t.Errorf("h should go back to the roots with digest selected: loc %v cursor %d", b.loc, b.cursor)
	}
}
