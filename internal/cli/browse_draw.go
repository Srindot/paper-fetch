package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/srindot/paper-fetch/internal/paper"
)

// line writes one row of the alt screen. Raw mode means we supply the carriage
// return ourselves, and clearLine stops a longer previous row showing through.
func line(s string) { fmt.Print(s + clearLine + "\r\n") }

// seg is one coloured run inside a row. Rows are assembled from segments so
// that a selection bar can be painted behind all of them at once, which is the
// only place this interface ever sets a background.
type seg struct {
	s    string
	c    hue
	bold bool
}

func plain(s string, c hue) seg { return seg{s, c, false} }
func heavy(s string, c hue) seg { return seg{s, c, true} }

// renderRow lays segments out to an exact width, optionally over a surface.
func renderRow(segs []seg, width int, bg *hue) string {
	used := 0
	var sb strings.Builder
	for _, g := range segs {
		used += len([]rune(g.s))
		switch {
		case bg != nil && g.bold:
			sb.WriteString(g.c.boldOn(*bg, g.s))
		case bg != nil:
			sb.WriteString(g.c.on(*bg, g.s))
		case g.bold:
			sb.WriteString(g.c.bold(g.s))
		default:
			sb.WriteString(g.c.paint(g.s))
		}
	}
	if gap := width - used; gap > 0 {
		sp := strings.Repeat(" ", gap)
		if bg != nil {
			sb.WriteString(text.on(*bg, sp))
		} else {
			sb.WriteString(sp)
		}
	}
	return sb.String()
}

// clip truncates to a rune count, with an ellipsis when it has to cut.
func clip(s string, width int) string {
	r := []rune(s)
	if width < 2 || len(r) <= width {
		return s
	}
	return string(r[:width-1]) + glyph("…", "~")
}

// layout uses yazi's column ratio: a narrow parent, a wide current, a generous
// preview.
func (b *browser) layout() (lw, mw, rw int) {
	usable := b.w - 11
	lw = usable * 1 / 8
	rw = usable * 3 / 8
	if lw < 14 {
		lw = 14
	}
	if rw < 22 {
		rw = 22
	}
	mw = usable - lw - rw
	if mw < 18 {
		mw = 18
	}
	return
}

func (b *browser) draw() {
	fmt.Print(homeCursor + clearBelow)
	lw, mw, rw := b.layout()
	rows := b.listRows()

	left := b.leftColumn(lw, rows)
	mid := b.midColumn(mw, rows)
	right := b.rightColumn(rw, rows)

	b.drawTopBorder(lw, mw, rw)
	v := muted.paint(glyph("│", "|"))
	for i := 0; i < rows; i++ {
		line(v + " " + padTo(at(left, i), lw) + " " +
			v + " " + padTo(at(mid, i), mw) + " " +
			v + " " + padTo(at(right, i), rw) + " " + v)
	}
	b.drawBottomBorder(lw, mw, rw)
}

// The frame. Column dividers run the full height and the title and status sit
// inside the border, which is what makes this read as an application rather
// than text floating on a wallpaper.
func (b *browser) drawTopBorder(lw, mw, rw int) {
	b.border(lw, mw, rw, glyph("╭", "+"), glyph("╮", "+"), glyph("┬", "+"),
		b.titleBar(), "")
}

func (b *browser) drawBottomBorder(lw, mw, rw int) {
	b.border(lw, mw, rw, glyph("╰", "+"), glyph("╯", "+"), glyph("┴", "+"),
		b.statusBar(), b.positionLabel())
}

// border draws one horizontal edge. The inset text starts after the first
// column divider rather than at the corner, so the dividers always line up
// with the columns however long the title or the key hints get.
func (b *browser) border(lw, mw, rw int, leftCap, rightCap, tee, inset, tail string) {
	h := muted.paint(glyph("─", "-"))
	t := muted.paint(tee)

	var sb strings.Builder
	sb.WriteString(muted.paint(leftCap))
	sb.WriteString(strings.Repeat(h, lw+2)) // over the first column
	sb.WriteString(t)

	col := lw + 4 // cells used so far
	sb.WriteString(h)
	col++

	if n := visibleLen(inset); n > 0 && col+n < b.w-4 {
		sb.WriteString(inset)
		col += n
	}

	second := lw + mw + 6
	tailLen := visibleLen(tail)
	for ; col < b.w-1-tailLen; col++ {
		if col == second {
			sb.WriteString(t)
		} else {
			sb.WriteString(h)
		}
	}
	sb.WriteString(tail)
	sb.WriteString(muted.paint(rightCap))
	line(sb.String())
}

func (b *browser) titleBar() string {
	segs := []seg{plain(" ", muted), heavy("fetchpaper", rose)}
	switch b.loc {
	case paneInbox:
		segs = append(segs, plain(" "+glyph("›", ">")+" ", muted), plain("inbox", foam))
	case paneProjects:
		segs = append(segs, plain(" "+glyph("›", ">")+" ", muted), plain("projects", gold))
	case paneProject:
		segs = append(segs, plain(" "+glyph("›", ">")+" ", muted), plain("projects", gold),
			plain(" "+glyph("›", ">")+" ", muted), plain(filepath.Base(b.scope), gold))
	}
	if name := b.cursorName(); name != "" {
		segs = append(segs, plain(" "+glyph("›", ">")+" ", muted),
			plain(clip(name, maxInt(10, b.w/3)), subtle))
	}
	if b.typing || b.query != "" {
		q := b.query
		if b.typing {
			q += glyph("▏", "_")
		}
		segs = append(segs, plain("  /", love), plain(q, love))
	}
	segs = append(segs, plain(" ", muted))
	return renderRow(segs, 0, nil)
}

// ── bars ────────────────────────────────────────────────────────────────────

func (b *browser) cursorName() string {
	switch b.loc {
	case paneRoot:
		if b.cursor < len(rootNames) {
			return rootNames[b.cursor]
		}
	case paneProjects:
		if b.cursor < len(b.projects) {
			return filepath.Base(b.projects[b.cursor].dir)
		}
	default:
		if it := b.current(); it != nil {
			return it.e.Title
		}
	}
	return ""
}

// statusBar sits in the bottom border: a mode badge and the keys that apply
// where you are.
func (b *browser) statusBar() string {
	if b.confirm != "" {
		return base().boldOn(love, " "+gWarn()+" ") + renderRow([]seg{
			plain(" "+b.confirm, text), plain("   y / n ", muted),
		}, 0, nil)
	}
	if b.status != "" {
		return renderRow([]seg{
			plain(" "+gCheck()+" ", foam), plain(b.status, subtle), plain(" ", muted),
		}, 0, nil)
	}

	var mode string
	var badge hue
	switch b.loc {
	case paneRoot:
		mode, badge = " HOME ", rose
	case paneInbox:
		mode, badge = " INBOX ", foam
	case paneProjects:
		mode, badge = " PROJECTS ", gold
	case paneProject:
		mode, badge = " "+strings.ToUpper(clip(filepath.Base(b.scope), 14))+" ", gold
	}

	var keys []string
	switch b.loc {
	case paneRoot:
		keys = []string{"jk", "l enter", "/ find", "q quit"}
	case paneProjects:
		keys = []string{"jk", "l enter", "h back", "/ find", "q quit"}
	default:
		keys = []string{"jk", "l open", "h back", "/ find", "a attach",
			"y bib", "t cite", "b abstract", "d forget", "q quit"}
	}
	hint := strings.Join(keys, "  "+glyph("·", "-")+"  ")
	for len(keys) > 2 && len([]rune(mode))+len([]rune(hint))+24 > b.w {
		keys = keys[:len(keys)-1]
		hint = strings.Join(keys, "  "+glyph("·", "-")+"  ")
	}

	return base().boldOn(badge, mode) + renderRow([]seg{plain(" "+hint+" ", muted)}, 0, nil)
}

func (b *browser) positionLabel() string {
	n := b.rowCount()
	if n == 0 {
		return muted.paint(" empty ")
	}
	return renderRow([]seg{
		plain(" ", muted),
		plain(fmt.Sprint(b.cursor+1), text),
		plain("/"+fmt.Sprint(n)+" ", muted),
	}, 0, nil)
}

// ── columns ─────────────────────────────────────────────────────────────────

// leftColumn is the level above, with the way you came in marked. Its cursor
// uses the dimmer surface, because it is not where your keys are going.
func (b *browser) leftColumn(w, rows int) []string {
	mark := func(name string, on bool, c hue) string {
		segs := []seg{plain("  ", muted), plain(clip(name, w-3), c)}
		if on {
			return renderRow(segs, w, &overlay)
		}
		return renderRow(segs, w, nil)
	}

	switch b.loc {
	case paneInbox, paneProjects:
		out := make([]string, 0, len(rootNames))
		for i, name := range rootNames {
			c := foam
			if i == 1 {
				c = gold
			}
			out = append(out, mark(name, i == b.rootCur, c))
		}
		return out
	case paneProject:
		var out []string
		for i, pr := range b.projects {
			if i >= rows {
				break
			}
			out = append(out, mark(filepath.Base(pr.dir), pr.dir == b.scope, gold))
		}
		return out
	}
	return nil
}

// midColumn is what you are looking at. The row under the cursor gets the
// brighter surface — the one place a background is ever painted.
func (b *browser) midColumn(w, rows int) []string {
	bar := func(segs []seg, selected bool) string {
		if selected {
			return renderRow(segs, w, &highlight)
		}
		return renderRow(segs, w, nil)
	}

	switch b.loc {
	case paneRoot:
		var out []string
		for i, name := range rootNames {
			c, count := foam, len(b.all)
			if i == 1 {
				c, count = gold, len(b.projects)
			}
			n := fmt.Sprint(count)
			label := clip(name, w-6-len(n))
			out = append(out, bar([]seg{
				plain(" "+glyph("▸", ">")+" ", c),
				heavyIf(label, text, i == b.cursor),
				plain(strings.Repeat(" ", maxInt(1, w-5-len([]rune(label))-len(n))), muted),
				plain(n, muted),
			}, i == b.cursor))
		}
		return out

	case paneProjects:
		b.scroll(rows)
		var out []string
		for i := b.offset; i < len(b.projects) && i < b.offset+rows; i++ {
			pr := b.projects[i]
			name := filepath.Base(pr.dir)
			n := fmt.Sprint(pr.count)
			glyphCol := gold
			if pr.dir == b.cwd {
				glyphCol = rose
			}
			label := clip(name, w-6-len(n))
			out = append(out, bar([]seg{
				plain(" "+glyph("▸", ">")+" ", glyphCol),
				heavyIf(label, text, i == b.cursor),
				plain(strings.Repeat(" ", maxInt(1, w-5-len([]rune(label))-len(n))), muted),
				plain(n, muted),
			}, i == b.cursor))
		}
		return out

	default:
		b.scroll(rows)
		var out []string
		for i := b.offset; i < len(b.shown) && i < b.offset+rows; i++ {
			out = append(out, bar(b.paperSegs(b.all[b.shown[i]], w, i == b.cursor), i == b.cursor))
		}
		return out
	}
}

func heavyIf(s string, c hue, b bool) seg {
	if b {
		return heavy(s, c)
	}
	return plain(s, c)
}

// paperSegs is one paper row: a mark, the title, and in small the projects it
// is filed in — so the inbox shows what is already cited where.
func (b *browser) paperSegs(it *item, w int, selected bool) []seg {
	chips := ""
	if b.loc == paneInbox {
		if names := projectsOf(it); len(names) > 0 {
			chips = strings.Join(names, " ")
			if len([]rune(chips)) > w/3 {
				chips = fmt.Sprintf("%d projects", len(names))
			}
		}
	}
	title := clip(it.e.Title, maxInt(8, w-5-len([]rune(chips))))
	segs := []seg{
		plain(" "+glyph("▪", "-")+" ", foam),
		heavyIf(title, text, selected),
	}
	if chips != "" {
		gap := maxInt(1, w-4-len([]rune(title))-len([]rune(chips)))
		segs = append(segs,
			plain(strings.Repeat(" ", gap), muted),
			plain(chips, pine))
	}
	return segs
}

// ── preview ─────────────────────────────────────────────────────────────────

func (b *browser) rightColumn(w, rows int) []string {
	switch b.loc {
	case paneRoot:
		if b.cursor == 0 {
			return b.previewList(b.allItems(), w, rows)
		}
		return b.previewProjects(w, rows)
	case paneProjects:
		if b.cursor < len(b.projects) {
			return b.previewList(b.papersIn(b.projects[b.cursor].dir), w, rows)
		}
	default:
		if it := b.current(); it != nil {
			return b.previewPaper(it, w, rows)
		}
	}
	return nil
}

func (b *browser) allItems() []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]*item{}, b.all...)
}

func (b *browser) previewList(items []*item, w, rows int) []string {
	out := []string{renderRow([]seg{plain(plural(len(items), "paper"), subtle)}, 0, nil), ""}
	for _, it := range items {
		if len(out) >= rows {
			break
		}
		out = append(out, renderRow([]seg{
			plain(glyph("▪", "-")+" ", muted),
			plain(clip(it.e.Title, w-2), subtle),
		}, 0, nil))
	}
	return out
}

func (b *browser) previewProjects(w, rows int) []string {
	out := []string{renderRow([]seg{plain(plural(len(b.projects), "project"), subtle)}, 0, nil), ""}
	for _, pr := range b.projects {
		if len(out) >= rows {
			break
		}
		out = append(out, renderRow([]seg{
			plain(glyph("▸", ">")+" ", gold),
			plain(clip(filepath.Base(pr.dir), w-8), subtle),
			plain("  "+fmt.Sprint(pr.count), muted),
		}, 0, nil))
	}
	return out
}

// previewPaper is everything about one paper you would otherwise open a file
// to learn.
func (b *browser) previewPaper(it *item, w, rows int) []string {
	b.mu.RLock()
	p := it.p
	b.mu.RUnlock()
	if p == nil {
		if loaded, err := paper.LoadInfo(it.e.LibraryPath); err == nil {
			p = loaded
			b.mu.Lock()
			it.p = loaded
			b.mu.Unlock()
		}
	}

	var out []string
	add := func(segs ...seg) { out = append(out, renderRow(segs, 0, nil)) }

	for _, l := range wrapLines(it.e.Title, w, 3) {
		add(heavy(l, text))
	}
	add()
	if it.e.Authors != "" {
		for _, l := range wrapLines(it.e.Authors, w, 2) {
			add(plain(l, subtle))
		}
	}

	var meta []seg
	if it.e.Year > 0 {
		meta = append(meta, plain(fmt.Sprint(it.e.Year), gold))
	}
	if p != nil && p.ItemType != "" {
		if len(meta) > 0 {
			meta = append(meta, plain("  "+glyph("·", "-")+"  ", muted))
		}
		meta = append(meta, plain(p.ItemType, pine))
	}
	if len(meta) > 0 {
		add(meta...)
	}
	if it.e.Journal != "" {
		add(plain(clip(it.e.Journal, w), subtle))
	}
	switch {
	case it.e.ArxivID != "":
		add(plain("arXiv:"+it.e.ArxivID, foam))
	case it.e.DOI != "":
		add(plain(clip("doi:"+it.e.DOI, w), foam))
	}
	if len(it.e.Tags) > 0 {
		add(plain(clip("#"+strings.Join(it.e.Tags, " #"), w), iris))
	}

	add()
	if p != nil && p.Abstract != "" {
		for _, l := range wrapLines(p.Abstract, w, maxInt(2, rows-len(out)-3)) {
			add(plain(l, subtle))
		}
	} else {
		add(plain("no abstract", muted))
	}

	add()
	if names := projectsOf(it); len(names) > 0 {
		add(plain("in ", muted), plain(clip(strings.Join(names, ", "), w-3), pine))
	} else {
		add(plain("in no project", muted))
	}
	return out
}

// ── status ──────────────────────────────────────────────────────────────────

// drawStatus is the bottom bar: a mode badge, the keys that apply here, and
// your position in the list.
func (b *browser) drawStatus() {
	if b.confirm != "" {
		line(renderRow([]seg{
			plain(" "+gWarn()+" ", love),
			plain(b.confirm, text),
			plain("   y / n", muted),
		}, 0, nil))
		return
	}
	if b.status != "" {
		line(renderRow([]seg{
			plain(" "+gCheck()+" ", foam),
			plain(b.status, subtle),
		}, 0, nil))
		return
	}

	var mode string
	var modeColour hue
	switch b.loc {
	case paneRoot:
		mode, modeColour = " HOME ", rose
	case paneInbox:
		mode, modeColour = " INBOX ", foam
	case paneProjects:
		mode, modeColour = " PROJECTS ", gold
	case paneProject:
		mode, modeColour = " "+strings.ToUpper(clip(filepath.Base(b.scope), 12))+" ", gold
	}

	var keys []string
	switch b.loc {
	case paneRoot:
		keys = []string{"jk", "l enter", "/ find"}
	case paneProjects:
		keys = []string{"jk", "l enter", "h back", "/ find"}
	default:
		keys = []string{"jk", "l open", "h back", "/ find", "a attach", "y bib", "t cite", "d forget"}
	}

	pos := ""
	if n := b.rowCount(); n > 0 {
		pos = fmt.Sprintf("%d/%d", b.cursor+1, n)
	}

	hint := strings.Join(keys, "  "+glyph("·", "-")+"  ")
	for len(keys) > 2 && len([]rune(mode))+len([]rune(hint))+len(pos)+6 > b.w {
		keys = keys[:len(keys)-1]
		hint = strings.Join(keys, "  "+glyph("·", "-")+"  ")
	}
	gap := maxInt(1, b.w-len([]rune(mode))-len([]rune(hint))-len(pos)-3)

	line(" " + base().boldOn(modeColour, mode) +
		renderRow([]seg{
			plain(" "+hint, muted),
			plain(strings.Repeat(" ", gap), muted),
			plain(pos, subtle),
		}, 0, nil))
}

// base is the darkest surface, used as text on a coloured badge.
func base() hue { return hue{0x19, 0x17, 0x24, 233} }

// ── helpers ─────────────────────────────────────────────────────────────────

func wrapLines(s string, width, maxLines int) []string {
	if maxLines < 1 || width < 4 {
		return nil
	}
	words := strings.Fields(s)
	var out []string
	cur := ""
	for _, w := range words {
		switch {
		case cur == "":
			cur = w
		case len([]rune(cur))+1+len([]rune(w)) <= width:
			cur += " " + w
		default:
			out = append(out, cur)
			cur = w
			if len(out) == maxLines {
				break
			}
		}
	}
	if len(out) < maxLines && cur != "" {
		out = append(out, cur)
	}
	if len(out) == maxLines && len(words) > 0 {
		out[len(out)-1] = clip(out[len(out)-1]+" …", width)
	}
	return out
}

// visibleLen counts cells, ignoring the escape sequences colour adds.
func visibleLen(s string) int {
	n, inEsc := 0, false
	for _, r := range s {
		switch {
		case r == '\x1b':
			inEsc = true
		case inEsc && r == 'm':
			inEsc = false
		case inEsc:
		default:
			n++
		}
	}
	return n
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// elideLeft shortens a path from the front, because the last components tell
// you which project this is.
func elideLeft(p string, width int) string {
	if len(p) <= width || width < 8 {
		return p
	}
	parts := strings.Split(p, string(filepath.Separator))
	for i := 1; i < len(parts); i++ {
		cand := glyph("…", "...") + string(filepath.Separator) +
			strings.Join(parts[i:], string(filepath.Separator))
		if len(cand) <= width {
			return cand
		}
	}
	return glyph("…", "...") + p[len(p)-width+1:]
}

func at(xs []string, i int) string {
	if i < len(xs) {
		return xs[i]
	}
	return ""
}

func padTo(s string, width int) string {
	if n := visibleLen(s); n < width {
		return s + strings.Repeat(" ", width-n)
	}
	return s
}
