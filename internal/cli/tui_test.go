package cli

import (
	"regexp"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/library"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

func testPicker(n int) *picker {
	var cs []choice
	for i := 0; i < n; i++ {
		e := index.Entry{
			Title:   strings.Repeat("Denoising Diffusion Probabilistic Models ", 1+i%3),
			Authors: "Jonathan Ho, Ajay Jain and Pieter Abbeel",
			Year:    2020 + i%4,
			Tags:    []string{"generative-models", "vision"},
		}
		cs = append(cs, choice{entry: &e})
	}
	if n > 0 {
		cap0 := library.Capture{
			PDFPath: "/tmp/paper-inbox/2006_11239.pdf",
			Sidecar: &library.Sidecar{Title: "Müller & Co: a very long title indeed, long enough to need truncating somewhere",
				Authors: []string{"Anna Müller", "Jan van der Berg"}, Tags: []string{"robotics"}},
		}
		cs[0] = choice{capture: &cap0}
	}
	p := &picker{all: cs, selected: map[int]bool{}, dest: "/home/someone/thesis/chapter-3"}
	p.w, p.h = 86, 24
	p.refilter()
	return p
}

// Every emitted line must be the same width, or the right border wanders.
func TestPickerRowsAlign(t *testing.T) {
	for _, n := range []int{0, 1, 3, 20} {
		p := testPicker(n)
		p.cursor = min(1, maxi(len(p.shown)-1, 0))
		if len(p.shown) > 1 {
			p.selected[p.shown[1]] = true
		}

		for _, w := range []int{48, 70, 86, 110} {
			p.w = w
			for _, raw := range strings.Split(p.render(), "\r\n") {
				if raw == "" {
					continue
				}
				got := len([]rune(plain(raw)))
				if got != w {
					t.Errorf("n=%d width=%d: line is %d cells:\n%q", n, w, got, plain(raw))
				}
			}
		}
	}
}

// Backgrounds would defeat terminal transparency, which is the point of the
// bar-and-check styling.
func TestPickerPaintsNoBackground(t *testing.T) {
	p := testPicker(5)
	p.selected[p.shown[0]] = true
	out := p.render()
	for _, bad := range []string{"\x1b[48;", "\x1b[4" + "0m", "\x1b[47m", "\x1b[7m"} {
		if strings.Contains(out, bad) {
			t.Errorf("found a background/reverse sequence %q in the frame", bad)
		}
	}
}

func TestPickerBoxFitsContent(t *testing.T) {
	p := testPicker(2)
	lines := strings.Count(strings.TrimRight(p.render(), "\r\n"), "\r\n") + 1
	// 2 borders + filter + divider + 2 entries x 2 lines
	if lines != 8 {
		t.Errorf("want 8 lines for 2 entries, got %d", lines)
	}
}

func TestPickerFilterNarrows(t *testing.T) {
	p := testPicker(6)
	before := len(p.shown)
	p.filter = "robotics"
	p.refilter()
	if len(p.shown) >= before || len(p.shown) == 0 {
		t.Errorf("filter went from %d to %d entries", before, len(p.shown))
	}
}

func TestPickerSelectionSurvivesFiltering(t *testing.T) {
	p := testPicker(6)
	p.selected[p.shown[3]] = true
	p.filter = "zzzz-no-match"
	p.refilter()
	p.filter = ""
	p.refilter()
	if len(p.result()) != 1 {
		t.Errorf("selection lost across filtering: %d", len(p.result()))
	}
}

// With nothing marked, Enter acts on the row under the cursor.
func TestPickerCursorIsTheDefault(t *testing.T) {
	p := testPicker(4)
	p.cursor = 2
	got := p.result()
	if len(got) != 1 || got[0].title() != p.all[p.shown[2]].title() {
		t.Errorf("cursor row not returned")
	}
}

func TestFuzzyRanksSubstringsFirst(t *testing.T) {
	exact, ok1 := fuzzyScore("Denoising Diffusion Models", "diffusion")
	loose, ok2 := fuzzyScore("Deep Image Prior For Unsupervised Inference", "diffusion")
	if !ok1 {
		t.Fatal("substring should match")
	}
	if ok2 && loose >= exact {
		t.Errorf("subsequence %d outranked substring %d", loose, exact)
	}
}

func TestFuzzyRejectsMissingLetters(t *testing.T) {
	if _, ok := fuzzyScore("Attention Is All You Need", "zzz"); ok {
		t.Error("matched letters that are not present")
	}
}
