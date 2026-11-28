package cli

import (
	"fmt"
	"strings"
)

// Box drawing.
//
// Nothing here emits a background colour, so every cell keeps whatever the
// terminal is showing behind it and a transparent or blurred terminal stays
// that way. The cursor and selections are marked with a bar and a check rather
// than a highlight block for the same reason.
//
// Layout is built from plain strings of known width, then coloured, so the
// arithmetic never depends on how long an escape sequence happens to be.
// TestPickerRowsAlign checks every emitted line is exactly the same width.

const badgeWidth = 7 // "library" and "inbox  "

func (p *picker) draw() {
	fmt.Print(home + p.render() + clearBelow)
}

func (p *picker) render() string {
	var b strings.Builder
	inner := p.w - 2

	b.WriteString(p.topBorder(inner))
	b.WriteString(p.filterRow(inner))
	b.WriteString(p.divider(inner))

	for i := 0; i < p.rows(); i++ {
		idx := p.offset + i
		if idx >= len(p.shown) {
			b.WriteString(p.blankRow(inner))
			b.WriteString(p.blankRow(inner))
			continue
		}
		b.WriteString(p.entryRows(p.all[p.shown[idx]], idx, inner))
	}

	b.WriteString(p.bottomBorder(inner))
	return b.String()
}

// line wraps inner content, which must already be exactly `inner` cells wide.
func line(content string) string {
	return dim("│") + content + dim("│") + clearLine + "\r\n"
}

// pad returns n spaces, never negative.
func pad(n int) string {
	if n < 1 {
		return ""
	}
	return strings.Repeat(" ", n)
}

func rlen(s string) int { return len([]rune(s)) }

func (p *picker) topBorder(inner int) string {
	left := " fetchpaper "
	right := fmt.Sprintf(" %d/%d ", len(p.shown), len(p.all))
	if n := len(p.selected); n > 0 {
		right = fmt.Sprintf(" %d selected · %d/%d ", n, len(p.shown), len(p.all))
	}

	// Drop the title before the count: knowing how many papers match matters
	// more than the name of the program you just ran.
	if rlen(left)+rlen(right) > inner-1 {
		left = " "
	}
	if rlen(left)+rlen(right) > inner-1 {
		right = truncateLeft(right, maxi(inner-1-rlen(left), 0))
	}

	fill := inner - 1 - rlen(left) - rlen(right)
	return dim("╭") + dim("─") + accent(left) + dim(strings.Repeat("─", maxi(fill, 0))) +
		secondary(right) + dim("╮") + clearLine + "\r\n"
}

func (p *picker) bottomBorder(inner int) string {
	// Progressively shorter hints, so a narrow terminal loses words rather than
	// overflowing the box.
	options := []string{
		" ↑↓ move · tab select · enter file · esc quit ",
		" ↑↓ · tab select · enter file · esc ",
		" tab select · enter file ",
		" enter file ",
		" ",
	}
	if !unicodeOK {
		options = []string{
			" arrows move - tab select - enter file - esc quit ",
			" tab select - enter file - esc ",
			" enter file ",
			" ",
		}
	}

	help := options[len(options)-1]
	for _, o := range options {
		if rlen(o) <= inner-1 {
			help = o
			break
		}
	}

	fill := inner - 1 - rlen(help)
	return dim("╰") + dim("─") + dim(help) + dim(strings.Repeat("─", maxi(fill, 0))) +
		dim("╯") + clearLine + "\r\n"
}

func (p *picker) divider(inner int) string {
	return dim("├") + dim(strings.Repeat("─", inner)) + dim("┤") + clearLine + "\r\n"
}

func (p *picker) blankRow(inner int) string {
	return line(pad(inner))
}

// filterRow shows what has been typed, with the destination on the right.
// The cursor is drawn as a character so the terminal's own cursor stays hidden.
func (p *picker) filterRow(inner int) string {
	query, hint := p.filter, ""
	if query == "" {
		hint = "type to filter"
	}

	dest := shortenPath(p.dest)
	// Keep the end of the path: the last components say which project it is.
	room := inner - 6 - rlen(query) - rlen(hint) - 2
	dest = truncateLeft(dest, maxi(room, 0))

	used := 2 + 1 + rlen(query) + 1 + rlen(hint) + rlen(dest) + 1
	gap := inner - used

	colouredQuery := accent(query)
	if hint != "" {
		colouredQuery = ""
	}

	return line(" " + secondary(gBullet()) + " " + colouredQuery + iris.paint("▏") +
		dim(hint) + pad(gap) + path(dest) + " ")
}

// entryRows draws one paper as two lines: the title, then its detail.
func (p *picker) entryRows(c choice, idx, inner int) string {
	atCursor := idx == p.cursor
	marked := p.selected[p.shown[idx]]

	bar, barPlain := " ", 1
	if atCursor {
		bar = iris.paint("▌")
	}

	mark := " "
	switch {
	case marked && atCursor:
		mark = ok(gCheck())
	case marked:
		mark = foam.paint(gCheck())
	}

	badge := dim("library")
	if c.capture != nil {
		badge = warn("inbox  ")
	}

	// bar + space + mark + space + title + gap + badge + space
	title := truncate(c.title(), maxi(inner-barPlain-3-badgeWidth-1, 10))
	titleOut := secondary(title)
	if atCursor {
		titleOut = bold(title)
	}
	gap := inner - barPlain - 3 - rlen(title) - badgeWidth - 1

	first := line(bar + " " + mark + " " + titleOut + pad(gap) + badge + " ")

	// bar + four spaces + subtitle
	sub := truncate(c.subtitle(), maxi(inner-barPlain-5, 10))
	second := line(bar + "    " + renderSubtitle(sub) + pad(inner-barPlain-4-rlen(sub)))

	return first + second
}

// truncateLeft keeps the tail of a string, which is the informative end of a
// filesystem path.
func truncateLeft(s string, n int) string {
	r := []rune(s)
	if n <= 0 {
		return ""
	}
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[len(r)-n:])
	}
	return "…" + string(r[len(r)-n+1:])
}

func maxi(a, b int) int {
	if a > b {
		return a
	}
	return b
}
