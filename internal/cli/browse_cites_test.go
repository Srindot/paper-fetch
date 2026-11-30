package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/srindot/paper-fetch/internal/citations"
	"github.com/srindot/paper-fetch/internal/index"
)

// treeBrowser builds a browser owning one paper, with the citation pane open
// on another, and a cached branch so unfolding needs no network.
func treeBrowser(t *testing.T) *browser {
	t.Helper()
	root := t.TempDir()
	t.Setenv("FETCHPAPER_LIBRARY", root)
	unicodeOK = true

	owned := &item{e: index.Entry{Title: "Principles of Helicopter Aerodynamics", DOI: "10.1017/leishman",
		LibraryPath: filepath.Join(root, "Leishman")}}
	start := &item{e: index.Entry{Title: "Numerical Analysis of Glauert Inflow", DOI: "10.3390/glauert",
		LibraryPath: filepath.Join(root, "Dodic")}}
	b := &browser{all: []*item{owned, start}, w: 160, h: 40, marks: map[string]bool{}}

	cv := &citesView{it: start}
	cv.setLoaded(&citations.Set{References: []citations.Work{
		{ID: "W1", Title: "A survey of nonuniform inflow models", Authors: []string{"Robert Chen"}, Year: 1989, Cited: 104},
		{ID: "W2", Title: "Principles of helicopter aerodynamics", DOI: "10.1017/LEISHMAN", Year: 2006},
	}})
	b.cites = cv

	// W1's own references, as if unfolded once before.
	cache := citeCacheDir()
	os.MkdirAll(cache, 0o755)
	raw, _ := json.Marshal([]citations.Work{
		{ID: "W3", Title: "A simplified theoretical method", Authors: []string{"F. J. Bailey"}, Year: 1941},
		{ID: "W4", Title: "Dynamic inflow theory", Year: 1988},
	})
	os.WriteFile(filepath.Join(cache, "W1.references.json"), raw, 0o644)
	return b
}

func screen(c *canvas) []string {
	lines := make([]string, c.h)
	for y := 0; y < c.h; y++ {
		var sb strings.Builder
		for x := 0; x < c.w; x++ {
			cl := c.cells[y*c.w+x]
			if !cl.cont {
				sb.WriteRune(cl.r)
			}
		}
		lines[y] = sb.String()
	}
	return lines
}

// cellOf finds the first cell where text begins on screen.
func cellOf(c *canvas, text string) (cell, bool) {
	for y, line := range screen(c) {
		if i := strings.Index(line, text); i >= 0 {
			x := len([]rune(line[:i]))
			return c.cells[y*c.w+x], true
		}
	}
	return cell{}, false
}

func TestTreeMarksPapersYouOwn(t *testing.T) {
	b := treeBrowser(t)
	c := newCanvas(80, 30)
	b.drawCites(c, rect{0, 0, 80, 30})

	got, ok := cellOf(c, "Principles of helicopter aerodynamics")
	if !ok {
		t.Fatalf("owned reference not drawn:\n%s", strings.Join(screen(c), "\n"))
	}
	if got.st.fg != foam {
		t.Errorf("a paper you own should be drawn in foam, got %+v", got.st.fg)
	}
	other, _ := cellOf(c, "A survey of nonuniform")
	if other.st.fg == foam {
		t.Error("a paper you do not own is drawn as owned")
	}
	if !strings.Contains(strings.Join(screen(c), "\n"), b.g().check+" Principles") {
		t.Error("owned paper has no tick")
	}
}

func TestTreeUnfoldsAndFolds(t *testing.T) {
	b := treeBrowser(t)

	b.citeKey([]byte{'l'}) // unfold "A survey…" from the cache
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.mu.RLock()
		n := b.cites.roots[0][0]
		done := n.loaded
		b.mu.RUnlock()
		if done || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	c := newCanvas(80, 30)
	b.drawCites(c, rect{0, 0, 80, 30})
	text := strings.Join(screen(c), "\n")
	for _, want := range []string{"▾ A survey of nonuniform", "├─ ▸ A simplified theoretical", "└─ ▸ Dynamic inflow"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}

	// j onto the child, h back to the parent, h again folds it.
	b.citeKey([]byte{'j'})
	b.citeKey([]byte{'h'})
	if b.cites.cur[0] != 0 {
		t.Errorf("h on a child should go to its parent, cursor = %d", b.cites.cur[0])
	}
	b.citeKey([]byte{'h'})
	if b.cites.roots[0][0].open {
		t.Error("h on an open paper should fold it")
	}
}

func TestEnterOnAnOwnedPaperGoesToIt(t *testing.T) {
	b := treeBrowser(t)
	b.citeKey([]byte{'j'}) // the owned one
	b.citeKey([]byte{13})
	if b.cites != nil {
		t.Fatal("the pane should close when jumping to your copy")
	}
	if cur := b.current(); cur == nil || cur.e.DOI != "10.1017/leishman" {
		t.Errorf("cursor is on %+v, want the owned paper", cur)
	}
}

func TestLinkForAPaperWithoutDOI(t *testing.T) {
	w := citations.Work{ID: "W3", Title: "A simplified theoretical method"}
	if w.Link() != "https://openalex.org/W3" {
		t.Errorf("link = %q", w.Link())
	}
}

func TestAuthorsTabListsTheirPapersAndMarksYours(t *testing.T) {
	b := treeBrowser(t)
	b.cites.set.Authors = []citations.Author{
		{Name: "Marjan Dodic", ID: "A1", Works: 12, Institution: "University of Ljubljana"},
	}
	b.cites.setLoaded(b.cites.set)
	raw, _ := json.Marshal([]citations.Work{
		{ID: "W7", Title: "Principles of helicopter aerodynamics", DOI: "10.1017/leishman", Year: 2006},
		{ID: "W8", Title: "Rotor wake measurements", Year: 2023},
	})
	os.WriteFile(filepath.Join(citeCacheDir(), "A1.works.json"), raw, 0o644)

	b.citeKey([]byte{9}) // cited by
	b.citeKey([]byte{9}) // authors
	if b.cites.tab != tabAuthors {
		t.Fatalf("tab = %d", b.cites.tab)
	}
	if !b.onAuthorRow() {
		t.Error("the cursor should start on the first author")
	}
	b.citeKey([]byte{'l'})
	deadline := time.Now().Add(2 * time.Second)
	for {
		b.mu.RLock()
		done := b.cites.roots[tabAuthors][0].loaded
		b.mu.RUnlock()
		if done || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	c := newCanvas(90, 30)
	b.drawCites(c, rect{0, 0, 90, 30})
	text := strings.Join(screen(c), "\n")
	for _, want := range []string{"authors 1", "Marjan Dodic", "you have 1 · 12 papers", "University of Ljubljana", "Rotor wake measurements"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if got, _ := cellOf(c, "Principles of helicopter aerodynamics"); got.st.fg != foam {
		t.Error("an author's paper you own should be drawn in foam")
	}

	b.citeKey([]byte{9}) // and round again to references
	if b.cites.tab != tabRefs {
		t.Errorf("tab should wrap round, got %d", b.cites.tab)
	}
}
