package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/srindot/paper-fetch/internal/digest"
	"github.com/srindot/paper-fetch/internal/index"
)

func digestBrowser(t *testing.T) *browser {
	t.Helper()
	t.Setenv("FETCHPAPER_LIBRARY", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	unicodeOK = true
	b := &browser{w: 160, h: 40, marks: map[string]bool{}}
	b.all = []*item{{e: index.Entry{Title: "Mine", ArxivID: "2611.00003", LibraryPath: "/x", Tags: []string{"rotors"}}}}
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	b.digest = &digestView{
		items: []digest.Ranked{
			{Entry: digest.Entry{ID: "2611.00001", Title: "Inflow Modelling for Helicopter Rotors", Primary: "eess.SY",
				Authors: []string{"Marjan Dodic"}, Abstract: "Glauert inflow."}, Score: 1, Why: []string{"inflow", "rotor"}, Topic: "#rotors"},
			{Entry: digest.Entry{ID: "2611.00002", Title: "Something general", Primary: "cs.LG"}, Score: 0.5},
			{Entry: digest.Entry{ID: "2611.00003", Title: "One you already have", Primary: "cs.RO"}, Score: 0.4, Topic: "#rotors"},
			{Entry: digest.Entry{ID: "2611.00004", Title: "Shown yesterday", Primary: "cs.RO"}, Score: 0.9, Topic: "#rotors"},
			{Entry: digest.Entry{ID: "2611.00005", Title: "A weak match", Primary: "cs.CV"}, Score: 0.05},
		},
		seen: digest.Seen{"2611.00004": yesterday},
	}
	b.goTo(paneDigest, "")
	return b
}

func digestText(b *browser) string {
	c := newCanvas(80, 12)
	b.drawDigestList(c, rect{0, 0, 80, 12})
	return strings.Join(screen(c), "\n")
}

func TestDigestIsGroupedUnderYourTags(t *testing.T) {
	b := digestBrowser(t)

	// #rotors and other close matches open, below the line folded;
	// yesterday's paper left out.
	if n := b.rowCount(); n != 6 {
		t.Fatalf("rows = %d, want 6:\n%s", n, digestText(b))
	}
	text := digestText(b)
	for _, want := range []string{"▾ #rotors", "100%  eess.SY", "▾ other close matches", "Something general", "▸ below the line"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Shown yesterday") {
		t.Error("a paper shown on an earlier day came back")
	}
	if got, _ := cellOf(newCanvasWith(b), b.g().check+" One you already have"); got.st.fg != foam {
		t.Error("a preprint you already own should be ticked in foam")
	}
	if b.currentDigest() != nil || b.current() != nil {
		t.Error("the cursor starts on a heading, which is no paper")
	}

	p := newCanvas(60, 24)
	b.previewDigest(p, rect{0, 0, 60, 24})
	if pt := strings.Join(screen(p), "\n"); !strings.Contains(pt, "most like your papers tagged #rotors") || !strings.Contains(pt, "Mine") {
		t.Errorf("heading preview:\n%s", pt)
	}

	b.key([]byte{'j'})
	if r := b.currentDigest(); r == nil || r.ID != "2611.00001" {
		t.Fatalf("j should reach the first paper, got %+v", r)
	}
	p = newCanvas(60, 24)
	b.previewDigest(p, rect{0, 0, 60, 24})
	pt := strings.Join(screen(p), "\n")
	for _, want := range []string{"Inflow Modelling", "Marjan Dodic", "tagged #rotors", "matches your inflow · rotor", "ABSTRACT"} {
		if !strings.Contains(pt, want) {
			t.Errorf("paper preview lacks %q:\n%s", want, pt)
		}
	}
}

func newCanvasWith(b *browser) *canvas {
	c := newCanvas(80, 12)
	b.drawDigestList(c, rect{0, 0, 80, 12})
	return c
}

func TestDigestSectionsFoldAndTheChoiceIsKept(t *testing.T) {
	b := digestBrowser(t)
	b.key([]byte{'l'}) // fold #rotors
	if n := b.rowCount(); n != 4 {
		t.Fatalf("rows after folding = %d, want 4", n)
	}
	if cfg := loadDigestConfig(); len(cfg.Folded) != 1 || cfg.Folded[0] != "#rotors" {
		t.Errorf("folding was not remembered: %+v", cfg)
	}
	b.key([]byte{'j'}) // other close matches
	b.key([]byte{'l'})
	if strings.Contains(digestText(b), "Something general") || !loadDigestConfig().OtherShut {
		t.Error("other close matches did not fold, or it was not remembered")
	}

	// A new session (no choices made in it yet) starts the way you left it.
	b.digest.opened = map[string]bool{}
	b.relayout(func(*digestView) {})
	if strings.Contains(digestText(b), "Inflow Modelling") {
		t.Error("#rotors should stay folded from the saved choice")
	}
}

func TestDigestFilterSeenAndHeadingKeys(t *testing.T) {
	b := digestBrowser(t)
	b.key([]byte{'j'}) // the first paper
	b.key([]byte{'f'})
	text := digestText(b)
	if strings.Contains(text, "other close matches") || !strings.Contains(text, "#rotors") {
		t.Errorf("f should keep only #rotors:\n%s", text)
	}
	if r := b.currentDigest(); r == nil || r.ID != "2611.00001" {
		t.Error("the cursor should stay on its paper through a filter")
	}
	b.key([]byte{'f'})
	b.key([]byte{'a'})
	if !strings.Contains(digestText(b), "Shown yesterday") {
		t.Error("a should bring back what was shown before")
	}
	b.key([]byte{'h'})
	if row := b.currentDigestRow(); row == nil || !row.head {
		t.Error("h on a paper should go to its heading")
	}
	if !strings.Contains(hintKeysOf(b.hints()), "l f a R") {
		t.Errorf("heading hints = %q", hintKeysOf(b.hints()))
	}
	b.key([]byte{'h'}) // folds
	b.key([]byte{'h'}) // and back to the roots
	if b.loc != paneRoot || b.cursor != 3 {
		t.Errorf("h should end at the roots with digest selected: loc %v cursor %d", b.loc, b.cursor)
	}
}
