package cli

import (
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/index"
)

func hintKeysOf(hs []hint) string {
	var keys []string
	for _, h := range hs {
		keys = append(keys, h.key)
	}
	return strings.Join(keys, " ")
}

func listBrowser(t *testing.T) *browser {
	t.Helper()
	t.Setenv("FETCHPAPER_LIBRARY", t.TempDir())
	unicodeOK = true
	b := &browser{w: 160, h: 40, marks: map[string]bool{}, loc: paneLibrary}
	b.all = []*item{{e: index.Entry{Title: "A paper", LibraryPath: "/nowhere/a"}}}
	b.refilter()
	return b
}

func TestHintsFollowWhatYouAreDoing(t *testing.T) {
	b := listBrowser(t)
	cases := []struct {
		name  string
		setup func()
		want  []string
	}{
		{"library list", func() {}, []string{"o", "l", "y", "t", "c", "r", "a", "space", "/", "s", "?"}},
		{"marked", func() { b.marks["/nowhere/a"] = true }, []string{"space", "y", "t", "a", "esc"}},
		{"fields", func() { b.marks = map[string]bool{}; b.focus = true }, []string{"j k", "y", "⏎", "h"}},
		{"search", func() { b.focus = false; b.typing = true }, []string{"⏎", "esc", "a: j: t: kw:"}},
		{"citations", func() { b.typing = false; b.cites = &citesView{it: b.all[0]} }, []string{"l", "h", "y", "u", "Y", "W", "tab"}},
		{"tags", func() { b.cites = nil; b.tagEdit = &tagEditor{} }, []string{"tab", "⏎", "esc"}},
	}
	for _, tc := range cases {
		tc.setup()
		got := " " + hintKeysOf(b.hints()) + " "
		for _, w := range tc.want {
			if !strings.Contains(got, " "+w+" ") {
				t.Errorf("%s: hints %q lack %q", tc.name, got, w)
			}
		}
	}
}

func TestKeyBarFitsAndKeepsHelp(t *testing.T) {
	b := listBrowser(t)
	for _, w := range []int{60, 100, 200} {
		c := newCanvas(w, 3)
		b.hits, b.hintKeys = nil, nil
		b.drawHints(c, 1)
		line := strings.TrimRight(screen(c)[1], " ")
		if !strings.HasSuffix(line, "? all keys") {
			t.Errorf("width %d: help hint missing: %q", w, line)
		}
		if textWidth(line) > w {
			t.Errorf("width %d: bar overflows: %q", w, line)
		}
		if !strings.HasPrefix(strings.TrimSpace(line), "o open in Okular") {
			t.Errorf("width %d: the most useful key should come first: %q", w, line)
		}
	}
}

func TestClickingAHintRunsIt(t *testing.T) {
	b := listBrowser(t)
	c := newCanvas(160, 3)
	b.drawHints(c, 1)
	for _, h := range b.hits {
		if h.kind == "hint" && string(b.hintKeys[h.idx]) == "t" {
			b.clickHit(h)
			if b.tagEdit == nil {
				t.Error("clicking the t hint should open the tag editor")
			}
			return
		}
	}
	t.Fatal("no clickable t hint")
}

func TestEveryTagGetsItsOwnColourWhileThereAreColoursToGo(t *testing.T) {
	defer tagHues.Store(nil)
	tags := []string{"SLAM", "Robotics", "Vision", "Motion Planning", "mpc", "rl"}
	assignTagHues(tags)
	seen := map[hue]string{}
	for _, tg := range tags {
		h := tagHue(tg)
		if other, ok := seen[h]; ok {
			t.Errorf("%s and %s share a colour", tg, other)
		}
		seen[h] = tg
	}
	if tagHue("#slam") != tagHue("SLAM") {
		t.Error("a tag's colour should not depend on case or the #")
	}
}
