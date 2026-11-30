package cli

import (
	"fmt"
	"html"
	"os"
	"strings"
	"testing"

	"github.com/srindot/paper-fetch/internal/index"
)

// TestScreenshot draws the browser into docs/screenshot.svg, for the README:
//
//	FETCHPAPER_SCREENSHOT=../../docs/screenshot.svg FETCHPAPER_LIBRARY=… go test -run TestScreenshot ./internal/cli
//
// It is skipped otherwise. The picture is the real renderer's output, cell
// for cell, so it cannot drift from what the browser looks like.
func TestScreenshot(t *testing.T) {
	out := os.Getenv("FETCHPAPER_SCREENSHOT")
	if out == "" {
		t.Skip("set FETCHPAPER_SCREENSHOT to write the README picture")
	}
	t.Setenv("FETCHPAPER_ICONS", "never") // the SVG's font has no Nerd Font glyphs
	unicodeOK = true
	ix, err := index.Load()
	if err != nil {
		t.Fatal(err)
	}
	const w, h = 140, 30
	b := &browser{w: w, h: h, marks: map[string]bool{}, loc: paneLibrary}
	for _, e := range ix.All() {
		b.all = append(b.all, &item{e: e, meta: lowerMeta(e)})
	}
	b.loaded = len(b.all)
	b.buildProjects()
	b.buildTags()
	b.refilter()
	for i, idx := range b.shown { // stand on the most tagged paper
		if len(b.all[idx].e.Tags) > 1 {
			b.cursor = i
		}
	}
	c := newCanvas(w, h)
	b.draw(c)
	if err := os.WriteFile(out, []byte(toSVG(c)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func hexOf(h hue) string { return fmt.Sprintf("#%02x%02x%02x", h.r, h.g, h.b) }

// toSVG writes a canvas as text on a dark window, one run of a style at a
// time.
func toSVG(c *canvas) string {
	const cw, ch, pad, bar = 8.4, 19.0, 14.0, 30.0
	W, H := float64(c.w)*cw+2*pad, float64(c.h)*ch+2*pad+bar
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f">`+"\n", W, H, W, H)
	fmt.Fprintf(&sb, `<rect width="100%%" height="100%%" rx="10" fill="%s"/>`+"\n", hexOf(baseC))
	for i, col := range []hue{love, gold, pine} { // window buttons
		fmt.Fprintf(&sb, `<circle cx="%.0f" cy="15" r="6" fill="%s"/>`, 20+float64(i)*20, hexOf(col))
	}
	sb.WriteString("\n" + `<g font-family="JetBrains Mono,Fira Code,DejaVu Sans Mono,Menlo,monospace" font-size="14" xml:space="preserve">` + "\n")
	for y := 0; y < c.h; y++ {
		ty := pad + bar + float64(y)*ch
		x := 0
		for x < c.w {
			st := c.cells[y*c.w+x].st
			start := x
			var run strings.Builder
			for x < c.w && c.cells[y*c.w+x].st == st {
				if cl := c.cells[y*c.w+x]; !cl.cont {
					r := cl.r
					if r == 0 {
						r = ' '
					}
					run.WriteRune(r)
				}
				x++
			}
			px := pad + float64(start)*cw
			if st.hasBg {
				fmt.Fprintf(&sb, `<rect x="%.1f" y="%.1f" width="%.1f" height="%.0f" fill="%s"/>`+"\n",
					px, ty, float64(x-start)*cw, ch, hexOf(st.bg))
			}
			s := run.String()
			if strings.TrimSpace(s) == "" {
				continue
			}
			fg := text
			if st.hasFg {
				fg = st.fg
			}
			attrs := ""
			if st.bold {
				attrs += ` font-weight="bold"`
			}
			if st.italic {
				attrs += ` font-style="italic"`
			}
			fmt.Fprintf(&sb, `<text x="%.1f" y="%.1f" fill="%s" textLength="%.1f"%s>%s</text>`+"\n",
				px, ty+ch*0.72, hexOf(fg), float64(x-start)*cw, attrs, html.EscapeString(s))
		}
	}
	sb.WriteString("</g>\n</svg>\n")
	return sb.String()
}
