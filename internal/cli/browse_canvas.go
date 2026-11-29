package cli

import (
	"fmt"
	"strings"

	"golang.org/x/text/width"
)

// The browser draws into a grid of cells and serializes the grid once per
// frame. Composing escape-coded strings and guessing their width is how
// columns drift out of line; a grid cannot drift, because every cell has
// exactly one position and one style.

// style is a value type so that two cells styled alike compare equal, which
// is what lets serialization skip redundant escapes.
type style struct {
	fg, bg       hue
	hasFg, hasBg bool
	bold, under  bool
	italic       bool
	link         string // an OSC 8 hyperlink: clickable in kitty, WezTerm, Ghostty
}

func fgs(h hue) style              { return style{fg: h, hasFg: true} }
func fgb(h hue) style              { return style{fg: h, hasFg: true, bold: true} }
func on(fg, bg hue) style          { return style{fg: fg, bg: bg, hasFg: true, hasBg: true} }
func onb(fg, bg hue) style         { s := on(fg, bg); s.bold = true; return s }
func (s style) withBg(h hue) style { s.bg, s.hasBg = h, true; return s }

// linked returns the style carrying a hyperlink.
func (s style) linked(url string) style { s.link = url; return s }

type cell struct {
	r    rune
	wide bool // the left half of a double-width rune
	cont bool // the right half, drawn by its left neighbour
	st   style
}

type canvas struct {
	w, h  int
	cells []cell
}

func newCanvas(w, h int) *canvas {
	c := &canvas{w: w, h: h, cells: make([]cell, w*h)}
	for i := range c.cells {
		c.cells[i].r = ' '
	}
	return c
}

func (c *canvas) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return nil
	}
	return &c.cells[y*c.w+x]
}

// runeWidth is 2 for East Asian wide and fullwidth runes, 1 otherwise. Nerd
// Font icons live in the private use area and are single width.
func runeWidth(r rune) int {
	switch width.LookupRune(r).Kind() {
	case width.EastAsianWide, width.EastAsianFullwidth:
		return 2
	}
	return 1
}

func textWidth(s string) int {
	n := 0
	for _, r := range s {
		n += runeWidth(r)
	}
	return n
}

// put writes s at (x, y), clipped at limit (exclusive), and returns the next
// column. Nothing is ever written past limit, so a long title cannot spill
// into the neighbouring pane.
func (c *canvas) put(x, y int, s string, st style, limit int) int {
	if limit > c.w {
		limit = c.w
	}
	for _, r := range s {
		rw := runeWidth(r)
		if x+rw > limit {
			break
		}
		if p := c.at(x, y); p != nil {
			*p = cell{r: r, wide: rw == 2, st: st}
			if rw == 2 {
				if q := c.at(x+1, y); q != nil {
					*q = cell{cont: true, st: st}
				}
			}
		}
		x += rw
	}
	return x
}

// fill paints a run of blank cells, which is how a background bar is laid.
func (c *canvas) fill(x, y, n int, st style) {
	for i := 0; i < n; i++ {
		if p := c.at(x+i, y); p != nil {
			*p = cell{r: ' ', st: st}
		}
	}
}

// restyle changes the style of existing cells without touching their runes,
// for highlighting search matches inside text already written.
func (c *canvas) restyle(x, y, n int, f func(style) style) {
	for i := 0; i < n; i++ {
		if p := c.at(x+i, y); p != nil {
			p.st = f(p.st)
		}
	}
}

// clipText shortens s to fit n cells, ending in an ellipsis when it cuts.
func clipText(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if textWidth(s) <= n {
		return s
	}
	out, used := []rune{}, 0
	for _, r := range s {
		rw := runeWidth(r)
		if used+rw > n-1 {
			break
		}
		out = append(out, r)
		used += rw
	}
	return string(out) + "…"
}

// sgr renders a style as one escape sequence. Unset colours are left to the
// terminal, which is what keeps a transparent background transparent.
func sgr(st style) string {
	parts := []string{"0"}
	if st.bold {
		parts = append(parts, "1")
	}
	if st.italic {
		parts = append(parts, "3")
	}
	if st.under {
		parts = append(parts, "4")
	}
	colour := func(h hue, set bool, code int) {
		if !set {
			return
		}
		switch colourMode {
		case modeTrue:
			parts = append(parts, fmt.Sprintf("%d;2;%d;%d;%d", code, h.r, h.g, h.b))
		case mode256:
			parts = append(parts, fmt.Sprintf("%d;5;%d", code, h.x256))
		}
	}
	colour(st.fg, st.hasFg, 38)
	colour(st.bg, st.hasBg, 48)
	return "\x1b[" + strings.Join(parts, ";") + "m"
}

// String serializes the grid, emitting an escape only where the style
// changes.
func (c *canvas) String() string {
	var sb strings.Builder
	sb.Grow(c.w * c.h * 4)
	for y := 0; y < c.h; y++ {
		fmt.Fprintf(&sb, "\x1b[%d;1H", y+1)
		first := true
		var cur style
		link := ""
		for x := 0; x < c.w; x++ {
			p := c.cells[y*c.w+x]
			if p.cont {
				continue
			}
			if p.st.link != link {
				// OSC 8: open a hyperlink, or close the current one.
				sb.WriteString("\x1b]8;;" + p.st.link + "\x1b\\")
				link = p.st.link
			}
			if colourMode != modeNone && (first || cur != p.st) {
				sb.WriteString(sgr(p.st))
				cur, first = p.st, false
			}
			sb.WriteRune(p.r)
		}
		if link != "" {
			sb.WriteString("\x1b]8;;\x1b\\")
		}
		if colourMode != modeNone {
			sb.WriteString("\x1b[0m")
		}
	}
	return sb.String()
}

// linkAt returns the hyperlink under a cell, for opening it on a click.
func (c *canvas) linkAt(x, y int) string {
	if p := c.at(x, y); p != nil {
		return p.st.link
	}
	return ""
}
