package cli

import (
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
)

// realBrowser opens the browser on a library with one real paper, filed in
// a project and tagged.
func realBrowser(t *testing.T) *browser {
	t.Helper()
	project := sandbox(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir, _ := capture(t, project, "")
	paper.SetTags(dir, []string{"welding", "history"})
	refreshIndex()
	ix, err := index.Load()
	if err != nil {
		t.Fatal(err)
	}
	unicodeOK = true
	b := &browser{w: 160, h: 40, marks: map[string]bool{}, loc: paneLibrary}
	for _, e := range ix.Entries {
		b.all = append(b.all, &item{e: e, meta: lowerMeta(e)})
	}
	b.buildProjects()
	b.buildTags()
	b.refilter()
	return b
}

func typeText(b *browser, s string) {
	for _, r := range s {
		b.key([]byte(string(r)))
	}
}

func findLabels(b *browser) string {
	var out []string
	for _, r := range b.find.rows {
		out = append(out, r.label)
	}
	return strings.Join(out, " | ")
}

func TestSearchTabFindsEveryKindOfThing(t *testing.T) {
	b := realBrowser(t)
	b.key([]byte{'s'})
	if b.loc != paneFind || !b.find.typing {
		t.Fatalf("s should open the search tab, typing: loc %v", b.loc)
	}

	typeText(b, "kuchel")
	if got := findLabels(b); !strings.Contains(got, "PAPERS") || !strings.Contains(got, "AUTHORS | Ludwig Kuchel") {
		t.Errorf("an author's name should find the paper and the author: %s", got)
	}
	for range "kuchel" {
		b.key([]byte{127})
	}
	typeText(b, "aero")
	if got := findLabels(b); !strings.Contains(got, "KEYWORDS | aerodynamics") {
		t.Errorf("a keyword: %s", got)
	}
	for range "aero" {
		b.key([]byte{127})
	}
	typeText(b, "weld")
	got := findLabels(b)
	for _, want := range []string{"PAPERS", "TAGS | #welding"} {
		if !strings.Contains(got, want) {
			t.Errorf("weld lacks %q: %s", want, got)
		}
	}
	if !strings.HasSuffix(got, "search everything published for “weld”") {
		t.Errorf("the last result should search online: %s", got)
	}
	if b.current() == nil {
		t.Error("the cursor should start on the first paper, which paper keys act on")
	}

	// The query sits at the bottom left while typed.
	c := newCanvas(160, 40)
	b.draw(c)
	last := screen(c)[39]
	if i := strings.Index(last, "weld▏"); i < 0 || len([]rune(last[:i])) > 80 { // the left half of 160
		t.Errorf("the query should be typed at the bottom left: %q", last)
	}
	if !strings.Contains(screen(c)[0], "gs search") {
		t.Errorf("search should be a tab beside the others: %q", screen(c)[0])
	}

	// Choosing the tag goes to it.
	b.key([]byte{0x1b}) // stop typing; browse with j k
	for i := 0; b.find.rows[b.cursor].kind != findTag; i++ {
		if i > 20 {
			t.Fatalf("j never reached the tag: %s", findLabels(b))
		}
		b.key([]byte{'j'})
	}
	b.key([]byte{13})
	if b.loc != paneTag || b.scope != "welding" {
		t.Errorf("⏎ on a tag should open it: loc %v scope %q", b.loc, b.scope)
	}
}

func TestAnAuthorFromSearchNarrowsTheLibraryAndHGoesBack(t *testing.T) {
	b := realBrowser(t)
	b.key([]byte{'s'})
	typeText(b, "ludwig")
	for i := 0; b.find.rows[b.cursor].kind != findAuthor; i++ {
		if i > 20 {
			t.Fatalf("no author: %s", findLabels(b))
		}
		b.findMove(1)
	}
	b.key([]byte{13})
	if b.loc != paneLibrary || b.pin == nil || len(b.shown) != 1 {
		t.Fatalf("⏎ on an author should list their papers: loc %v pin %v shown %d", b.loc, b.pin, len(b.shown))
	}
	b.key([]byte{'h'})
	if b.loc != paneFind || b.pin != nil || b.find.query != "ludwig" {
		t.Errorf("h should return to the search: loc %v", b.loc)
	}
}

func TestSlashFiltersTheListInFrontOfYou(t *testing.T) {
	b := realBrowser(t)
	b.jumpRoot(2) // tags
	b.key([]byte{'/'})
	typeText(b, "hist")
	if len(b.shownTags) != 1 || b.shownTags[0].name != "history" {
		t.Errorf("tags filtered to %+v", b.shownTags)
	}
	c := newCanvas(160, 40)
	b.draw(c)
	if last := screen(c)[39]; !strings.Contains(last, "FILTER") || !strings.Contains(last, "/ hist▏") {
		t.Errorf("status bar: %q", last)
	}
	b.key([]byte{13})
	b.key([]byte{'l'})
	if b.loc != paneTag || b.scope != "history" {
		t.Errorf("l should open the filtered tag: %v %q", b.loc, b.scope)
	}
	if b.query != "" {
		t.Error("a filter belongs to its list and should not follow you in")
	}

	b.jumpRoot(1) // projects
	b.key([]byte{'/'})
	typeText(b, "nomatch")
	if len(b.shownProjects) != 0 || b.rowCount() != 0 {
		t.Errorf("projects filtered to %+v", b.shownProjects)
	}
	b.key([]byte{0x1b}) // stop typing
	b.key([]byte{0x1b}) // clear
	if len(b.shownProjects) != 1 {
		t.Errorf("esc should clear the filter: %+v", b.shownProjects)
	}
}

func TestCommaSorts(t *testing.T) {
	b := realBrowser(t)
	before := b.sort
	b.key([]byte{','})
	if b.sort == before {
		t.Error(", should cycle the sort")
	}
}
