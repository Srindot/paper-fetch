package cli

import (
	"fmt"
	"os"
	"sort"

	"golang.org/x/term"
)

// The picker.
//
// Nothing here ever paints a background colour. Every cell the terminal draws
// keeps whatever the terminal itself is showing, so a transparent or blurred
// terminal stays transparent. Selection and the cursor are shown with a left
// bar and weight instead of a highlight block, for the same reason.

const (
	altScreenOn  = "\x1b[?1049h"
	altScreenOff = "\x1b[?1049l"
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
	clearLine    = "\x1b[K"
	home         = "\x1b[H"
	clearBelow   = "\x1b[J"
)

type picker struct {
	all      []choice
	shown    []int // indices into all, after filtering
	selected map[int]bool

	filter string
	cursor int // position within shown
	offset int // first visible row of shown

	dest   string
	w, h   int
	cancel bool
}

// interactive reports whether a real picker can be drawn. When either end of
// the terminal is redirected the caller falls back to the plain numbered list,
// which keeps the command scriptable.
func interactive() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

func runPicker(choices []choice, dest string) ([]choice, error) {
	p := &picker{all: choices, selected: map[int]bool{}, dest: dest}
	p.refilter()

	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer term.Restore(fd, old)

	fmt.Print(altScreenOn + cursorHide)
	defer fmt.Print(cursorShow + altScreenOff)

	buf := make([]byte, 16)
	for {
		p.size()
		p.draw()

		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			return nil, nil
		}
		if done := p.key(buf[:n]); done {
			break
		}
	}

	if p.cancel {
		return nil, nil
	}
	return p.result(), nil
}

func (p *picker) size() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 40 {
		w = 80
	}
	if err != nil || h < 8 {
		h = 24
	}
	if w > 110 {
		w = 110
	}
	p.w, p.h = w, h
}

// rows is how many papers are shown at once.
//
// The box is sized to its contents rather than to the window, so a short list
// draws a short box instead of a screen of empty rows.
func (p *picker) rows() int {
	fits := (p.h - 5) / 2 // borders, filter, divider, footer; two lines per entry
	n := len(p.shown)
	if n > fits {
		n = fits
	}
	if n > 12 {
		n = 12
	}
	if n < 1 {
		n = 1
	}
	return n
}

func (p *picker) refilter() {
	type scored struct {
		idx, score int
	}
	var hits []scored
	for i, c := range p.all {
		hay := c.title() + " " + c.subtitle()
		if s, ok := fuzzyScore(hay, p.filter); ok {
			hits = append(hits, scored{i, s})
		}
	}
	// Stable by score, then by the original order, which puts inbox captures
	// above library entries when nothing distinguishes them.
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })

	p.shown = p.shown[:0]
	for _, h := range hits {
		p.shown = append(p.shown, h.idx)
	}
	if p.cursor >= len(p.shown) {
		p.cursor = maxi(0, len(p.shown)-1)
	}
	p.clampOffset()
}

func (p *picker) clampOffset() {
	rows := p.rows()
	if p.cursor < p.offset {
		p.offset = p.cursor
	}
	if p.cursor >= p.offset+rows {
		p.offset = p.cursor - rows + 1
	}
	if p.offset < 0 {
		p.offset = 0
	}
}

func (p *picker) key(b []byte) (done bool) {
	switch {
	case len(b) >= 3 && b[0] == 0x1b && b[1] == '[':
		switch b[2] {
		case 'A':
			p.move(-1)
		case 'B':
			p.move(1)
		case '5': // page up
			p.move(-p.rows())
		case '6': // page down
			p.move(p.rows())
		case 'Z': // shift-tab
			p.toggle()
			p.move(-1)
		}
		return false

	case len(b) == 1:
		switch c := b[0]; c {
		case 0x1b, 'q' & 0x1f: // esc
			p.cancel = true
			return true
		case 3: // ctrl-c
			p.cancel = true
			return true
		case 13, 10: // enter
			return true
		case 9: // tab toggles and advances, so a run of papers is quick to mark
			p.toggle()
			p.move(1)
		case 127, 8: // backspace
			if r := []rune(p.filter); len(r) > 0 {
				p.filter = string(r[:len(r)-1])
				p.refilter()
			}
		case 14: // ctrl-n
			p.move(1)
		case 16: // ctrl-p
			p.move(-1)
		case 21: // ctrl-u clears the filter
			p.filter = ""
			p.refilter()
		case 1: // ctrl-a toggles everything currently shown
			p.toggleAll()
		default:
			if c >= 32 && c < 127 {
				p.filter += string(rune(c))
				p.refilter()
			}
		}
		return false
	}

	// A multi-byte paste or UTF-8 input: take the printable part.
	for _, r := range string(b) {
		if r >= 32 && r != 127 {
			p.filter += string(r)
		}
	}
	p.refilter()
	return false
}

func (p *picker) move(d int) {
	if len(p.shown) == 0 {
		return
	}
	p.cursor += d
	if p.cursor < 0 {
		p.cursor = 0
	}
	if p.cursor >= len(p.shown) {
		p.cursor = len(p.shown) - 1
	}
	p.clampOffset()
}

func (p *picker) toggle() {
	if len(p.shown) == 0 {
		return
	}
	i := p.shown[p.cursor]
	if p.selected[i] {
		delete(p.selected, i)
	} else {
		p.selected[i] = true
	}
}

func (p *picker) toggleAll() {
	all := true
	for _, i := range p.shown {
		if !p.selected[i] {
			all = false
			break
		}
	}
	for _, i := range p.shown {
		if all {
			delete(p.selected, i)
		} else {
			p.selected[i] = true
		}
	}
}

// result returns what was marked, or the row under the cursor when nothing was.
func (p *picker) result() []choice {
	var out []choice
	if len(p.selected) == 0 {
		if len(p.shown) == 0 {
			return nil
		}
		return []choice{p.all[p.shown[p.cursor]]}
	}
	for i := range p.all {
		if p.selected[i] {
			out = append(out, p.all[i])
		}
	}
	return out
}
