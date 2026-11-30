package cli

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ── palette ─────────────────────────────────────────────────────────────────
//
// Rosé Pine. The surfaces are only ever painted under a cursor, in the status
// bar, and behind the help panel.

var (
	baseC    = hue{0x19, 0x17, 0x24, 233}
	surfaceC = hue{0x1f, 0x1d, 0x2e, 234}
)

// ── glyphs ──────────────────────────────────────────────────────────────────

type glyphSet struct {
	capL, capR, join                                    string
	library, projects, folder, here, pdf                string
	users, year, kind, journal, link, tag, search, sort string
	help, check, warn, page, empty                      string
	cite, url, added, notes, shelf                      string
	bookmark, quote, digest, git                        string
}

// Nerd Font glyphs. kitty, WezTerm and Ghostty ship the symbols themselves, so
// these render without a patched font.
var nerd = glyphSet{
	capL: "", capR: "", join: "",
	library: "", projects: "", folder: "", here: "", pdf: "",
	users: "", year: "", kind: "", journal: "", link: "",
	tag: "", search: "", sort: "",
	help: "", check: "", warn: "", page: "", empty: "",
	cite: "\uf10d", url: "\uf0ac", added: "\uf017", notes: "\uf044", shelf: "\uf02d",
	bookmark: "\uf02e", quote: "\uf10e", digest: "\uf1ea", git: "\uf1d3",
}

var plainGlyphs = glyphSet{
	capL: " ", capR: " ", join: " ",
	library: ">", projects: ">", folder: "+", here: "*", pdf: "-",
	users: "@", year: "#", kind: "~", journal: "&", link: ":",
	tag: "#", search: "/", sort: "^", help: "?", check: "+", warn: "!", page: "=", empty: " ",
	cite: "\"", url: "@", added: "+", notes: "*", shelf: "=",
	bookmark: "^", quote: "\"", digest: "*", git: "git",
}

func (b *browser) g() glyphSet {
	if !unicodeOK || os.Getenv("FETCHPAPER_ICONS") == "never" {
		return plainGlyphs
	}
	return nerd
}

// ── geometry ────────────────────────────────────────────────────────────────

type rect struct{ x, y, w, h int }

// panes follows yazi: a narrow parent, a wide current, a generous preview —
// dropping the parent, then the preview, as the terminal narrows.
func (b *browser) panes() (left, mid, right rect) {
	left, mid, right, _ = b.layout()
	return
}

// layout is panes plus the citations column when it is open. The roots keep
// their place on the left; the list and the preview give up the room.
func (b *browser) layout() (left, mid, right, far rect) {
	top, h := 1, b.listRows()
	avail := b.w - 2
	if b.cites != nil {
		switch {
		case b.w >= 120:
			usable := avail - 9
			lw := clampInt(usable/10, 12, 20)
			rest := usable - lw
			mw := rest * 3 / 10
			rw := rest * 3 / 10
			left = rect{1, top, lw, h}
			mid = rect{1 + lw + 3, top, mw, h}
			right = rect{mid.x + mw + 3, top, rw, h}
			far = rect{right.x + rw + 3, top, usable - lw - mw - rw, h}
		case b.w >= 64:
			usable := avail - 3
			mw := usable * 2 / 5
			mid = rect{1, top, mw, h}
			far = rect{mid.x + mw + 3, top, usable - mw, h}
		default:
			far = rect{1, top, avail, h}
		}
		return
	}
	switch {
	case b.w >= 100:
		usable := avail - 6
		lw := clampInt(usable/8, 14, 26)
		rw := usable * 3 / 8
		mw := usable - lw - rw
		left = rect{1, top, lw, h}
		mid = rect{1 + lw + 3, top, mw, h}
		right = rect{mid.x + mw + 3, top, rw, h}
	case b.w >= 64:
		usable := avail - 3
		rw := usable * 2 / 5
		mid = rect{1, top, usable - rw, h}
		right = rect{mid.x + mid.w + 3, top, rw, h}
	default:
		mid = rect{1, top, avail, h}
	}
	return
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// ── frame ───────────────────────────────────────────────────────────────────

type placement struct {
	path           string
	row, col, rows int
}

func (b *browser) draw(c *canvas) *placement {
	b.hits = b.hits[:0]
	b.hintKeys = b.hintKeys[:0]
	b.frame = c
	left, mid, right, far := b.layout()
	if far.w > 0 {
		at := mid
		if right.w > 0 {
			at = right
		}
		if at.w > 0 {
			b.separator(c, at.x+at.w+1, far.y, far.h, -1, -1)
		}
	}

	b.drawHeader(c)
	if left.w > 0 {
		b.drawParent(c, left)
		b.separator(c, left.x+left.w+1, left.y, left.h, -1, -1)
	}
	if mid.w > 0 {
		b.drawCurrent(c, mid)
	}

	var img *placement
	if right.w > 0 {
		// The divider after the list doubles as its scrollbar.
		b.separator(c, mid.x+mid.w+1, mid.y, mid.h, b.offset, b.rowCount())
		if it := b.current(); b.focus && it != nil {
			b.drawDetail(c, right, it)
		} else {
			img = b.drawPreview(c, right)
		}
	}
	if far.w > 0 {
		b.drawCites(c, far)
	}
	if b.hintsShown() {
		b.drawHints(c, c.h-2)
	}
	b.drawStatus(c)

	switch {
	case b.help:
		b.drawHelp(c)
		return nil // a panel would sit under the image otherwise
	case b.menu != "":
		b.drawMenu(c)
		return nil
	case b.tagEdit != nil:
		b.drawTagEditor(c)
		return nil
	}
	return img
}

// separator draws a pane divider. Given a list's offset and length it shows
// a scrollbar thumb in it when the list overflows the pane.
func (b *browser) separator(c *canvas, x, y, h, offset, total int) {
	t0, t1 := -1, -1
	if total > h && h > 2 {
		size := maxInt(1, h*h/total)
		t0 = offset * (h - size) / maxInt(1, total-h)
		t1 = t0 + size
	}
	for i := 0; i < h; i++ {
		if i >= t0 && i < t1 {
			c.put(x, y+i, "┃", fgs(rose), x+1)
		} else {
			c.put(x, y+i, "│", fgs(overlay), x+1)
		}
	}
}

// ── header ──────────────────────────────────────────────────────────────────

func (b *browser) drawHeader(c *canvas) {
	g := b.g()
	x := c.put(1, 0, g.journal+" ", fgs(rose), c.w)
	x = c.put(x, 0, "fetchpaper", fgb(rose), c.w)

	crumb := func(s string, h hue, last bool) {
		x = c.put(x, 0, "  ›  ", fgs(muted), c.w)
		st := fgs(h)
		if last {
			st.bold = true
		}
		x = c.put(x, 0, s, st, c.w)
	}
	switch b.loc {
	case paneLibrary:
		crumb("library", foam, true)
	case paneProjects:
		crumb("projects", gold, true)
	case paneProject:
		crumb("projects", gold, false)
		crumb(filepath.Base(b.scope), iris, true)
	case paneTags:
		crumb("tags", iris, true)
	case paneTag:
		crumb("tags", iris, false)
		crumb("#"+b.scope, tagHue(b.scope), true)
	case paneDigest:
		crumb("digest", love, true)
	case paneFind:
		crumb("search", rose, true)
	}
	if b.pin != nil && b.loc == paneLibrary {
		crumb(b.pin.label, iris, true)
	}
	if it := b.current(); b.focus && it != nil {
		crumb(clipText(it.e.Title, maxInt(10, c.w/3)), text, true)
	}

	// Right: the three roots as tabs, the active one in a pill.
	tabs := []struct {
		key, name string
		n         int
		h         hue
		on        bool
	}{
		{"gl", "library", len(b.all), foam, b.rootFor() == 0 && b.loc != paneRoot},
		{"gp", "projects", len(b.projects), gold, b.rootFor() == 1 && b.loc != paneRoot},
		{"gt", "tags", len(b.tags), iris, b.rootFor() == 2 && b.loc != paneRoot},
		{"gd", "digest", b.digestCount(), love, b.rootFor() == 3 && b.loc != paneRoot},
		{"gs", "search", b.findCount(), rose, b.rootFor() == rootSearch && b.loc != paneRoot},
	}
	width := 0
	for _, t := range tabs {
		width += textWidth(fmt.Sprintf(" %s %s %d ", t.key, t.name, t.n)) + 3
	}
	tx := c.w - width - 1
	if tx < x+2 {
		return
	}
	for _, t := range tabs {
		label := fmt.Sprintf(" %s %s %d ", t.key, t.name, t.n)
		if t.on {
			tx = c.put(tx, 0, g.capL, fgs(highlight), c.w)
			tx = c.put(tx, 0, label, onb(t.h, highlight), c.w)
			tx = c.put(tx, 0, g.capR, fgs(highlight), c.w)
		} else {
			tx = c.put(tx+1, 0, label, fgs(muted), c.w) + 1
		}
		tx++
	}
}

// ── rows ────────────────────────────────────────────────────────────────────

// bar lays a rounded cursor bar across a pane row, yazi-style.
func (b *browser) bar(c *canvas, r rect, y int, bg hue) {
	g := b.g()
	c.put(r.x, y, g.capL, fgs(bg), r.x+r.w)
	c.fill(r.x+1, y, r.w-2, style{bg: bg, hasBg: true})
	c.put(r.x+r.w-1, y, g.capR, fgs(bg), r.x+r.w)
}

// rowStyle picks colours for a row given whether it is under the cursor and
// whether its pane is the one your keys drive.
type rowStyle struct {
	icon, name, meta style
}

func (b *browser) styles(iconHue hue, hovered, active bool) rowStyle {
	switch {
	case hovered && active:
		return rowStyle{onb(baseC, rose), onb(baseC, rose), on(baseC, rose)}
	case hovered:
		return rowStyle{on(iconHue, highlight), onb(text, highlight), on(subtle, highlight)}
	case active:
		return rowStyle{fgs(iconHue), fgs(text), fgs(muted)}
	}
	return rowStyle{fgs(iconHue), fgs(subtle), fgs(muted)}
}

// entry draws one row: icon, name, and right-aligned meta.
func (b *browser) entry(c *canvas, r rect, y int, icon string, iconHue hue, name, meta string,
	metaHue hue, hovered, active bool) (nameX int) {
	if hovered {
		bg := rose
		if !active {
			bg = highlight
		}
		b.bar(c, r, y, bg)
	}
	st := b.styles(iconHue, hovered, active)
	if !hovered && meta != "" {
		st.meta = fgs(metaHue)
	}
	limit := r.x + r.w - 1
	x := c.put(r.x+1, y, icon, st.icon, limit)
	x = c.put(x, y, " ", st.name, limit)
	nameX = x

	metaW := textWidth(meta)
	nameRoom := limit - x - 1
	if meta != "" {
		nameRoom -= metaW + 2
	}
	c.put(x, y, clipText(name, nameRoom), st.name, limit)
	if meta != "" && nameRoom > 6 {
		c.put(limit-metaW-1, y, meta, st.meta, limit)
	}
	return nameX
}

// highlightMatches marks search terms inside a title already on the canvas.
func (b *browser) highlightMatches(c *canvas, x, y int, shown string, hovered bool) {
	f := parseQuery(b.query)
	if len(f.free) == 0 {
		return
	}
	low := strings.ToLower(shown)
	for _, term := range f.free {
		t := strings.ToLower(term)
		for from := 0; from < len(low); {
			i := strings.Index(low[from:], t)
			if i < 0 {
				break
			}
			start := from + i
			cx := x + textWidth(shown[:start])
			n := textWidth(shown[start : start+len(t)])
			c.restyle(cx, y, n, func(s style) style {
				if hovered {
					s.under = true
					return s
				}
				s.fg, s.hasFg, s.bold = gold, true, true
				return s
			})
			from = start + len(t)
		}
	}
}

// ── panes ───────────────────────────────────────────────────────────────────

// rootRow draws one of the three roots.
func (b *browser) rootRow(c *canvas, r rect, i int, hovered, active bool) {
	g := b.g()
	icon, h, n := g.library, foam, len(b.all)
	switch i {
	case 1:
		icon, h, n = g.projects, gold, len(b.projects)
	case 2:
		icon, h, n = g.tag, iris, len(b.tags)
	case 3:
		icon, h, n = g.digest, love, b.digestCount()
	case rootSearch:
		icon, h, n = g.search, rose, b.findCount()
	}
	b.entry(c, r, r.y+i, icon, h, rootNames[i], fmt.Sprint(n), muted, hovered, active)
	b.hits = append(b.hits, hit{r.x, r.x + r.w, r.y + i, "root", i})
}

func (b *browser) drawParent(c *canvas, r rect) {
	g := b.g()
	switch b.loc {
	case paneRoot:
		// The roots always live on the left. At the top level the cursor is
		// here, so they get the live pill.
		for i := range rootNames {
			b.rootRow(c, r, i, i == b.cursor, true)
		}
	case paneLibrary, paneProjects, paneTags, paneDigest, paneFind:
		for i := range rootNames {
			b.rootRow(c, r, i, i == b.rootFor(), false)
		}
	case paneProject:
		for i, pr := range b.projects {
			if i >= r.h {
				break
			}
			icon, h := g.folder, gold
			if pr.dir == b.cwd {
				icon, h = g.here, rose
			}
			b.entry(c, r, r.y+i, icon, h, filepath.Base(pr.dir), "", muted, pr.dir == b.scope, false)
		}
	case paneTag:
		for i, t := range b.tags {
			if i >= r.h {
				break
			}
			b.entry(c, r, r.y+i, g.tag, tagHue(t.name), t.name, "", muted, t.name == b.scope, false)
		}
	}
}

func (b *browser) drawCurrent(c *canvas, r rect) {
	g := b.g()
	switch b.loc {
	case paneRoot:
		if left, _, _ := b.panes(); left.w > 0 {
			b.drawRootContents(c, r)
			return
		}
		for i := range rootNames {
			b.rootRow(c, r, i, i == b.cursor, true)
		}

	case paneProjects:
		if len(b.shownProjects) == 0 {
			if b.query != "" {
				b.emptyState(c, r, g.search, "No project matches", "esc clears the filter")
				return
			}
			b.emptyState(c, r, g.folder, "No project holds a paper yet",
				"open the library, pick a paper, press a")
			return
		}
		b.scroll(r.h)
		for i := b.offset; i < len(b.shownProjects) && i < b.offset+r.h; i++ {
			pr := b.shownProjects[i]
			icon, h, meta := g.folder, gold, fmt.Sprint(pr.count)
			name := filepath.Base(pr.dir)
			if pr.dir == b.cwd {
				icon, h = g.here, rose
				meta = "here  " + meta
			}
			if gi := b.gitOf(pr.dir); gi != nil {
				meta = g.git + " " + clipText(gi.owner(), 18) + "  " + meta
				name = gi.projectName(pr.dir)
			}
			y := r.y + i - b.offset
			b.entry(c, r, y, icon, h, name, meta, muted, i == b.cursor, true)
			b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
		}

	case paneTags:
		if len(b.shownTags) == 0 {
			if b.query != "" {
				b.emptyState(c, r, g.search, "No tag matches", "esc clears the filter")
				return
			}
			b.emptyState(c, r, g.tag, "No tags yet", "tag papers in the browser popup, or with fetchpaper tag")
			return
		}
		b.scroll(r.h)
		for i := b.offset; i < len(b.shownTags) && i < b.offset+r.h; i++ {
			t := b.shownTags[i]
			y := r.y + i - b.offset
			b.entry(c, r, y, g.tag, tagHue(t.name), t.name, fmt.Sprint(t.count), muted, i == b.cursor, true)
			b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
		}

	case paneDigest:
		b.drawDigestList(c, r)

	case paneFind:
		b.drawFindList(c, r)

	default:
		// Papers whose PDF is still on its way sit above the library, so
		// a save in the browser shows up here the moment you press it.
		if b.loc == paneLibrary && b.query == "" {
			if list := b.arriving(); len(list) > 0 {
				used := b.drawIncoming(c, r, list)
				r.y += used
				r.h -= used
				if r.h <= 0 {
					return
				}
				if len(b.shown) == 0 {
					return
				}
			}
		}
		if len(b.shown) == 0 {
			switch {
			case b.query != "":
				b.emptyState(c, r, g.search, "Nothing matches", "esc to clear the search")
			case b.loc == paneProject:
				b.emptyState(c, r, g.folder, "Nothing filed here", "")
			case b.loc == paneTag:
				b.emptyState(c, r, g.tag, "Nothing carries this tag", "")
			default:
				b.emptyState(c, r, g.library, "The library is empty",
					"run fetchpaper serve, then save from your browser")
			}
			return
		}
		b.scroll(r.h)
		for i := b.offset; i < len(b.shown) && i < b.offset+r.h; i++ {
			it := b.all[b.shown[i]]
			meta, metaHue := "", muted
			if b.loc == paneProject {
				if it.e.Year > 0 {
					meta, metaHue = fmt.Sprint(it.e.Year), gold
				}
			} else if names := projectsOf(it); len(names) > 0 {
				meta, metaHue = strings.Join(names, " "), pine
				if textWidth(meta) > r.w/3 {
					meta = fmt.Sprintf("%d projects", len(names))
				}
			}
			if sp, ok := b.spot(it); ok && sp.Page > 1 && it.e.Status != "read" {
				mark := g.bookmark + fmt.Sprint(sp.Page)
				if meta != "" {
					meta = mark + "  " + meta
				} else {
					meta = mark
				}
			}
			if it.e.Rating > 0 {
				stars := fmt.Sprintf("★%d", it.e.Rating)
				if meta != "" {
					meta = stars + "  " + meta
				} else {
					meta = stars
				}
			}
			y := r.y + i - b.offset
			hovered := i == b.cursor
			// The icon's colour is the reading state: to-read iris, reading
			// gold, read foam, unmarked love.
			nameX := b.entry(c, r, y, g.pdf, statusHue(it.e.Status), it.e.Title, meta, metaHue, hovered, !b.focus)
			if b.marks[it.e.LibraryPath] {
				st := fgb(iris)
				if hovered {
					st = onb(baseC, rose)
					if b.focus {
						st = onb(iris, highlight)
					}
				}
				c.put(r.x+1, y, "●", st, r.x+r.w)
			}
			room := r.x + r.w - 1 - nameX - 1
			if meta != "" {
				room -= textWidth(meta) + 2
			}
			b.highlightMatches(c, nameX, y, clipText(it.e.Title, room), hovered)
			b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
		}
	}
}

func (b *browser) emptyState(c *canvas, r rect, icon, msg, hint string) {
	y := r.y + r.h/3
	c.put(r.x+(r.w-textWidth(icon))/2, y, icon, fgs(highlight), r.x+r.w)
	c.put(r.x+(r.w-textWidth(msg))/2, y+2, msg, fgs(subtle), r.x+r.w)
	if hint != "" {
		c.put(r.x+(r.w-textWidth(hint))/2, y+3, hint, fgs(muted), r.x+r.w)
	}
}

// ── preview ─────────────────────────────────────────────────────────────────

func (b *browser) drawPreview(c *canvas, r rect) *placement {
	g := b.g()
	switch b.loc {
	case paneRoot:
		switch b.cursor {
		case 0:
			b.previewList(c, r, g.library, foam, "Library", "everything you own", b.allItems())
		case 1:
			b.previewProjects(c, r)
		case 2:
			b.previewTags(c, r)
		case rootSearch:
			b.previewFindRoot(c, r)
		default:
			b.previewDigestRoot(c, r)
		}
	case paneDigest:
		b.previewDigest(c, r)
	case paneFind:
		return b.previewFind(c, r)
	case paneProjects:
		if b.cursor < len(b.shownProjects) {
			b.previewProject(c, r, b.shownProjects[b.cursor])
		}
	case paneTags:
		if b.cursor < len(b.shownTags) {
			t := b.shownTags[b.cursor]
			b.previewList(c, r, g.tag, tagHue(t.name), "#"+t.name, plural(t.count, "paper")+" carry this tag",
				b.papersTagged(t.name))
		}
	default:
		if it := b.current(); it != nil {
			return b.previewPaper(c, r, it)
		}
	}
	return nil
}

// section draws a small heading with a hairline rule after it.
func section(c *canvas, r rect, y int, name string) {
	x := c.put(r.x, y, strings.ToUpper(name), fgb(muted), r.x+r.w)
	for x++; x < r.x+r.w; x++ {
		c.put(x, y, "─", fgs(overlay), r.x+r.w)
	}
}

func (b *browser) previewList(c *canvas, r rect, icon string, h hue, title, sub string, items []*item) {
	g := b.g()
	lim := r.x + r.w
	x := c.put(r.x, r.y, icon+" ", fgs(h), lim)
	c.put(x, r.y, clipText(title, lim-x), fgb(text), lim)
	c.put(r.x, r.y+1, clipText(sub, r.w), fgs(muted), lim)
	c.put(r.x, r.y+2, plural(len(items), "paper"), fgs(subtle), lim)

	y := r.y + 4
	if len(items) > 0 {
		section(c, r, y, "papers")
		y += 2
	}
	for _, it := range items {
		if y >= r.y+r.h {
			break
		}
		x := c.put(r.x, y, g.pdf+" ", fgs(love), lim)
		yr := ""
		if it.e.Year > 0 {
			yr = fmt.Sprint(it.e.Year)
		}
		c.put(x, y, clipText(it.e.Title, lim-x-len(yr)-2), fgs(subtle), lim)
		if yr != "" {
			c.put(lim-len(yr), y, yr, fgs(gold), lim)
		}
		y++
	}
}

func (b *browser) previewProjects(c *canvas, r rect) {
	g := b.g()
	lim := r.x + r.w
	x := c.put(r.x, r.y, g.projects+" ", fgs(gold), lim)
	c.put(x, r.y, "Projects", fgb(text), lim)
	c.put(r.x, r.y+1, "every directory that cites a paper", fgs(muted), lim)
	c.put(r.x, r.y+2, plural(len(b.projects), "project"), fgs(subtle), lim)
	y := r.y + 4
	if len(b.projects) > 0 {
		section(c, r, y, "projects")
		y += 2
	}
	for _, pr := range b.projects {
		if y >= r.y+r.h {
			break
		}
		icon, h := g.folder, gold
		if pr.dir == b.cwd {
			icon, h = g.here, rose
		}
		x := c.put(r.x, y, icon+" ", fgs(h), lim)
		n := fmt.Sprint(pr.count)
		c.put(x, y, clipText(filepath.Base(pr.dir), lim-x-len(n)-2), fgs(subtle), lim)
		c.put(lim-len(n), y, n, fgs(muted), lim)
		y++
	}
}

// previewPaper is everything about one paper you would otherwise open a file
// to learn, under its first page when the terminal can draw images.
func (b *browser) previewPaper(c *canvas, r rect, it *item) *placement {
	g := b.g()
	lim := r.x + r.w
	p, _ := b.paperFor(it)
	y := r.y

	// The first page.
	var img *placement
	if b.graphics && !b.hidePage && r.h >= 24 && r.w >= 24 {
		maxRows := r.h * 36 / 100
		if th, ok := b.thumbs.get(it.e.LibraryPath); ok {
			cw, ch := cellSize()
			aspect := float64(th.w) / float64(th.h)
			rows := maxRows
			cols := int(math.Round(float64(rows) * ch * aspect / cw))
			if cols > r.w-2 {
				cols = r.w - 2
				rows = int(float64(cols) * cw / (ch * aspect))
			}
			if rows >= 4 {
				col := r.x + (r.w-cols)/2
				img = &placement{path: th.path, row: y + 1, col: col + 1, rows: rows}
				// The cells under the page carry its PDF, so clicking the
				// picture opens the paper.
				pdfLink := style{}.linked(fileURL(filepath.Join(it.e.LibraryPath, "paper.pdf")))
				for yy := y; yy < y+rows; yy++ {
					c.fill(col, yy, cols, pdfLink)
				}
				y += rows + 1
			}
		} else {
			msg := g.page + "  rendering page one…"
			c.put(r.x+(r.w-textWidth(msg))/2, y+maxRows/2, msg, fgs(muted), lim)
			y += maxRows + 1
		}
	}

	titleSt := fgb(text).linked(fileURL(filepath.Join(it.e.LibraryPath, "paper.pdf")))
	for _, l := range wrapLines(it.e.Title, r.w, 3) {
		c.put(r.x, y, l, titleSt, lim)
		y++
	}
	y++

	field := func(icon string, ih hue, value string, vh hue, lines int) {
		if value == "" || y >= r.y+r.h {
			return
		}
		for i, l := range wrapLines(value, r.w-3, lines) {
			if i == 0 {
				c.put(r.x, y, icon, fgs(ih), lim)
			}
			c.put(r.x+3, y, l, fgs(vh), lim)
			y++
		}
	}
	// link draws a clickable line: a hyperlink the terminal understands, and
	// a target for a mouse click either way.
	link := func(icon string, label, url string) {
		if y >= r.y+r.h {
			return
		}
		c.put(r.x, y, icon, fgs(foam), lim)
		st := fgs(foam).linked(url)
		st.under = true
		c.put(r.x+3, y, clipText(label, r.w-3), st, lim)
		y++
	}

	field(g.users, iris, it.e.Authors, subtle, 2)

	if it.e.Year > 0 || (p != nil && p.ItemType != "") {
		x := r.x
		if it.e.Year > 0 {
			x = c.put(x, y, g.year, fgs(gold), lim)
			x = c.put(x+2, y, fmt.Sprint(it.e.Year), fgs(gold), lim)
			x += 3
		}
		if p != nil && p.ItemType != "" {
			x = c.put(x, y, g.kind, fgs(pine), lim)
			c.put(x+2, y, p.ItemType, fgs(pine), lim)
		}
		y++
	}
	field(g.journal, pine, it.e.Journal, subtle, 1)
	if p != nil {
		var pub []string
		if p.Publisher != "" {
			pub = append(pub, p.Publisher)
		}
		if p.Volume != "" {
			v := "vol. " + p.Volume
			if p.Issue != "" {
				v += "(" + p.Issue + ")"
			}
			pub = append(pub, v)
		}
		if p.Pages != "" {
			pub = append(pub, "pp. "+p.Pages)
		}
		if len(pub) > 0 && it.e.Journal == "" {
			field(g.journal, pine, strings.Join(pub, " · "), subtle, 1)
		} else if len(pub) > 0 {
			field(" ", pine, strings.Join(pub, " · "), muted, 1)
		}
	}
	if it.e.DOI != "" {
		link(g.link, "doi:"+it.e.DOI, doiURL(it.e.DOI))
	}
	if it.e.ArxivID != "" {
		link(g.link, "arXiv:"+it.e.ArxivID, arxivURL(it.e.ArxivID))
	}
	if p != nil && p.URL != "" && it.e.DOI == "" && it.e.ArxivID == "" {
		link(g.url, p.URL, p.URL)
	}
	if p != nil {
		field(g.cite, rose, p.CiteKey(), rose, 1)
	}

	// Reading state and rating, then the file itself.
	if it.e.Status != "" || it.e.Rating > 0 {
		x := c.put(r.x, y, statusGlyph(it.e.Status), fgs(statusHue(it.e.Status)), lim)
		if it.e.Status != "" {
			x = c.put(x+2, y, it.e.Status, fgs(statusHue(it.e.Status)), lim)
		}
		if it.e.Rating > 0 {
			c.put(x+3, y, stars(it.e.Rating), fgs(gold), lim)
		}
		y++
	}
	if facts := b.fileFacts(it); facts != "" {
		field(g.pdf, love, facts, muted, 1)
	}
	// Where you stopped, from Okular's own record of the paper.
	if label, frac, ok := b.bookmark(it); ok {
		x := c.put(r.x, y, g.bookmark, fgs(gold), lim)
		x = c.put(x+2, y, "stopped at "+label, fgs(gold), lim)
		if frac > 0 {
			done, left := progressBar(frac, 12)
			x = c.put(x+2, y, done, fgs(gold), lim)
			c.put(x, y, left, fgs(highlight), lim)
		}
		y++
	}
	if !it.e.AddedAt.IsZero() {
		field(g.added, muted, "added "+it.e.AddedAt.Local().Format("2 Jan 2006"), muted, 1)
	}

	// When the search matched the text rather than the title, show where.
	if snip := b.matchSnippet(it); snip != "" && y+3 < r.y+r.h {
		y++
		section(c, r, y, "matched in the text")
		y += 2
		for _, l := range wrapLines("…"+snip+"…", r.w, 3) {
			c.put(r.x, y, l, fgs(subtle), lim)
			b.highlightMatches(c, r.x, y, l, false)
			y++
		}
	}

	// Tags as small pills.
	if len(it.e.Tags) > 0 && y < r.y+r.h {
		c.put(r.x, y, g.tag, fgs(iris), lim)
		x := r.x + 3
		for _, t := range it.e.Tags {
			w := textWidth(t) + 4
			if x+w > lim {
				y++
				x = r.x + 3
				if y >= r.y+r.h {
					break
				}
			}
			x = c.put(x, y, g.capL, fgs(overlay), lim)
			x = c.put(x, y, "#"+t, on(tagHue(t), overlay), lim)
			x = c.put(x, y, g.capR, fgs(overlay), lim) + 1
		}
		y++
	}
	// The publisher's keywords, quietly: they help you find a paper but
	// they are not your tags. Two lines at most.
	if len(it.e.Keywords) > 0 && y < r.y+r.h {
		c.put(r.x, y, g.journal, fgs(muted), lim)
		for i, line := range wrapLines(strings.Join(it.e.Keywords, " · "), r.w-3, 2) {
			if y+i >= r.y+r.h {
				break
			}
			c.put(r.x+3, y+i, line, style{fg: muted, hasFg: true, italic: true}, lim)
			if i == 1 {
				y++
			}
		}
		y++
	}

	// The bottom of the preview, allocated from the bottom up: where it is
	// filed always shows; your notes come next, because they are yours; the
	// abstract takes whatever is left. A section that cannot show any text is
	// left out rather than drawn as an empty heading.
	bottom := r.y + r.h
	filedAt := bottom - 3
	var notes []string
	for _, raw := range b.notesFor(it, 6) {
		notes = append(notes, wrapLines(raw, r.w, 3)...)
	}
	if len(notes) > 6 {
		notes = append(notes[:5], "…")
	}
	notesAt := filedAt
	if len(notes) > 0 {
		need := len(notes) + 3
		if filedAt-need < y+1 { // not enough room: keep as many lines as fit
			keep := filedAt - y - 4
			if keep < 1 {
				notes = nil
			} else if keep < len(notes) {
				notes = notes[:keep]
			}
			need = len(notes) + 3
		}
		if len(notes) > 0 {
			notesAt = filedAt - need
		}
	}

	abstractAt := y + 1
	if room := notesAt - (abstractAt + 2) - 1; room >= 1 {
		section(c, r, abstractAt, "abstract")
		abstract := ""
		if p != nil {
			abstract = p.Abstract
		}
		ly := abstractAt + 2
		if abstract == "" {
			c.put(r.x, ly, "no abstract", fgs(muted), lim)
		} else {
			for _, l := range wrapLines(abstract, r.w, room) {
				c.put(r.x, ly, l, fgs(subtle), lim)
				ly++
			}
		}
	}

	if len(notes) > 0 {
		x := c.put(r.x, notesAt, strings.ToUpper("your notes"), fgb(muted), lim)
		for x++; x < lim; x++ {
			c.put(x, notesAt, "─", fgs(overlay), lim)
		}
		for i, l := range notes {
			c.put(r.x, notesAt+2+i, l, fgs(text), lim)
		}
	}

	y = filedAt - 1
	if filedAt > y {
		section(c, r, filedAt, "filed in")
		names := projectsOf(it)
		if len(names) == 0 {
			c.put(r.x, filedAt+2, "no project yet — press a to attach it here", fgs(muted), lim)
		} else {
			x := c.put(r.x, filedAt+2, g.folder+" ", fgs(gold), lim)
			c.put(x, filedAt+2, clipText(strings.Join(names, "  "), lim-x), fgs(gold), lim)
		}
	}
	return img
}

// ── status bar ──────────────────────────────────────────────────────────────

// drawStatus is the bottom bar, yazi-style: a mode pill joined to a count
// pill on the left, and the search, the sort and your position on the right.
func (b *browser) drawStatus(c *canvas) {
	g := b.g()
	y := c.h - 1

	mode, mh := "HOME", rose
	switch b.loc {
	case paneLibrary:
		mode, mh = "LIBRARY", foam
	case paneProjects:
		mode, mh = "PROJECTS", gold
	case paneProject:
		mode, mh = strings.ToUpper(clipText(filepath.Base(b.scope), 16)), iris
	case paneTags:
		mode, mh = "TAGS", iris
	case paneTag:
		mode, mh = "#"+strings.ToUpper(clipText(b.scope, 16)), tagHue(b.scope)
	case paneDigest:
		mode, mh = "DIGEST", love
	}
	switch {
	case b.menu == "yank":
		mode, mh = "COPY", gold
	case b.menu == "open":
		mode, mh = "OPEN", gold
	case b.focus:
		mode, mh = "DETAIL", rose
	case b.pending == 'g':
		mode, mh = "GO", gold
	case b.confirm != "" && b.loc == paneProject:
		mode, mh = "REMOVE", love
	case b.confirm != "":
		mode, mh = "FORGET", love
	case b.typing:
		mode, mh = "FILTER", iris
	case b.loc == paneFind && b.find != nil && b.find.typing:
		mode, mh = "SEARCH", rose
	case b.tagEdit != nil:
		mode, mh = "TAGS", iris
	case b.cites != nil:
		mode, mh = "CITATIONS", gold
		if b.cites.search != nil {
			mode = "SEARCH"
		}
	}

	count := plural(b.rowCount(), "paper")
	switch b.loc {
	case paneRoot:
		count = plural(len(b.all), "paper")
	case paneProjects:
		count = plural(len(b.shownProjects), "project")
	case paneTags:
		count = plural(len(b.shownTags), "tag")
	case paneFind:
		count = plural(b.findCount(), "result")
	case paneDigest:
		count = b.digestStatus()
	}
	if b.focus {
		count = fmt.Sprintf("field %d/%d", b.fieldCur+1, len(b.fieldsOfCurrent()))
	}
	if b.pending == 'g' {
		count = "g top · l library · p projects · t tags"
	}
	b.mu.RLock()
	if b.loaded < len(b.all) {
		count += fmt.Sprintf("  indexing %d/%d", b.loaded, len(b.all))
	}
	b.mu.RUnlock()

	x := c.put(1, y, g.capL, fgs(mh), c.w)
	x = c.put(x, y, " "+mode+" ", onb(baseC, mh), c.w)
	x = c.put(x, y, g.join, on(mh, highlight), c.w)
	x = c.put(x, y, " "+count+" ", on(text, highlight), c.w)
	x = c.put(x, y, g.capR, fgs(highlight), c.w)
	if n := len(b.marks); n > 0 {
		x = c.put(x+1, y, g.capL, fgs(iris), c.w)
		x = c.put(x, y, fmt.Sprintf(" ● %d marked ", n), onb(baseC, iris), c.w)
		x = c.put(x, y, g.capR, fgs(iris), c.w)
	}
	x = b.drawInputField(c, x+1, y)
	x += 2

	// Right side, built first so the message knows how much room it has.
	type part struct {
		s  string
		st style
	}
	var right []part
	right = append(right, part{g.sort + " " + sortNames[b.sort] + "   ", fgs(muted)})
	right = append(right, part{"? help   ", fgs(muted)})
	pos := " 0/0 "
	if n := b.rowCount(); n > 0 {
		pos = fmt.Sprintf(" %d/%d ", b.cursor+1, n)
	}
	rw := textWidth(g.capL + pos + g.capR)
	for _, p := range right {
		rw += textWidth(p.s)
	}
	rx := c.w - 1 - rw

	// The message: a confirmation, the result of the last action, or the name
	// of what is under the cursor.
	msgLimit := rx - 2
	switch {
	case b.confirm != "":
		c.put(x, y, clipText(b.confirm+"   y / n", msgLimit-x), fgs(text), msgLimit)
	case b.status != "":
		icon, h := g.check, foam
		if b.statusBad {
			icon, h = g.warn, love
		}
		nx := c.put(x, y, icon+" ", fgs(h), msgLimit)
		c.put(nx, y, clipText(b.status, msgLimit-nx), fgs(subtle), msgLimit)
	default:
		if it := b.current(); it != nil && it.e.Authors != "" {
			c.put(x, y, clipText(it.e.Authors, msgLimit-x), fgs(muted), msgLimit)
		}
	}

	if rx > x {
		for _, p := range right {
			rx = c.put(rx, y, p.s, p.st, c.w)
		}
		rx = c.put(rx, y, g.capL, fgs(mh), c.w)
		rx = c.put(rx, y, pos, onb(baseC, mh), c.w)
		c.put(rx, y, g.capR, fgs(mh), c.w)
	}
}

// ── help ────────────────────────────────────────────────────────────────────

var helpKeys = [][2]string{
	{"j k  ↑ ↓", "move"},
	{"l  →  ⏎", "go in — on a paper, its fields"},
	{"h  ←  esc", "go back"},
	{"gg  G", "top · bottom"},
	{"gl gp gt gd gs  tab", "library · projects · tags · digest · search"},
	{"ctrl-d ctrl-u", "half a page"},
	{"s", "search everything you have: papers, authors, tags, keywords, projects"},
	{"/", "filter this list  a: j: tag: y:2015-2023 rt:>=3 is:read has:notes"},
	{"", ""},
	{"o", "open the PDF in Okular"},
	{"O", "open… link, notes, full text, record, folder"},
	{"y", "copy… cite key, BibTeX, reference, abstract, PDF…"},
	{"y  (on a field)", "copy just that field"},
	{"space  ctrl-a", "mark · mark all — y and a act on all marked"},
	{"", ""},
	{"r", "reading status: to-read · reading · read (o marks reading)"},
	{"1–5  0", "rate · clear the rating"},
	{"t", "edit tags — tab completes from tags you use"},
	{"c", "citation tree · l unfolds · y copies title—authors · u the link"},
	{"w", "who wrote it · l on an author lists their papers, yours ticked"},
	{"S", "search all papers and researchers · tab switches · h-index and the rest on a researcher"},
	{"gd", "digest: today's arXiv under your tags · l folds · f one topic · a seen too · R refresh"},
	{"a", "attach to this directory's shelf"},
	{"d", "remove from project · forget from library"},
	{"n  e", "edit notes · edit info.yaml"},
	{",  p", "cycle sort · show or hide the first page"},
	{"W", "Google Scholar, on a paper or author from the web"},
	{"R  q", "reload · quit"},
}

// drawHelp is a floating panel. It is the one place a large surface is
// painted, because a modal needs to read as in front of everything else.
func (b *browser) drawHelp(c *canvas) {
	w, h := 74, len(helpKeys)+4
	if w > c.w-4 {
		w = c.w - 4
	}
	if h > c.h-2 {
		h = c.h - 2
	}
	x0, y0 := (c.w-w)/2, (c.h-h)/2

	panel := style{fg: text, bg: surfaceC, hasFg: true, hasBg: true}
	edge := style{fg: rose, bg: surfaceC, hasFg: true, hasBg: true}
	for y := 0; y < h; y++ {
		c.fill(x0, y0+y, w, panel)
	}
	c.put(x0, y0, "╭"+strings.Repeat("─", w-2)+"╮", edge, x0+w)
	for y := 1; y < h-1; y++ {
		c.put(x0, y0+y, "│", edge, x0+w)
		c.put(x0+w-1, y0+y, "│", edge, x0+w)
	}
	c.put(x0, y0+h-1, "╰"+strings.Repeat("─", w-2)+"╯", edge, x0+w)
	title := " keys "
	c.put(x0+(w-len(title))/2, y0, title, style{fg: rose, bg: surfaceC, hasFg: true, hasBg: true, bold: true}, x0+w)

	for i, kv := range helpKeys {
		y := y0 + 2 + i
		if y >= y0+h-1 {
			break
		}
		c.put(x0+3, y, kv[0], style{fg: gold, bg: surfaceC, hasFg: true, hasBg: true, bold: true}, x0+w-1)
		c.put(x0+21, y, clipText(kv[1], w-24), style{fg: subtle, bg: surfaceC, hasFg: true, hasBg: true}, x0+w-1)
	}
}

// ── text helpers ────────────────────────────────────────────────────────────

func wrapLines(s string, width, maxLines int) []string {
	if maxLines < 1 || width < 4 {
		return nil
	}
	words := strings.Fields(s)
	var out []string
	cur := ""
	cut := false
	for i, w := range words {
		switch {
		case cur == "":
			cur = w
		case textWidth(cur)+1+textWidth(w) <= width:
			cur += " " + w
		default:
			out = append(out, cur)
			cur = w
			if len(out) == maxLines {
				cut = i < len(words)
				cur = ""
			}
		}
		if len(out) == maxLines {
			break
		}
	}
	if len(out) < maxLines && cur != "" {
		out = append(out, cur)
	}
	if cut && len(out) > 0 {
		out[len(out)-1] = clipText(out[len(out)-1]+" …", width)
	}
	for i := range out {
		out[i] = clipText(out[i], width)
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// previewProject shows a project's shelf: where it is, whether its
// contents.md exists, which tags its papers carry, and the papers themselves.
func (b *browser) previewProject(c *canvas, r rect, pr project) {
	g := b.g()
	lim := r.x + r.w
	icon, h := g.folder, gold
	if pr.dir == b.cwd {
		icon, h = g.here, rose
	}
	x := c.put(r.x, r.y, icon+" ", fgs(h), lim)
	x = c.put(x, r.y, filepath.Base(pr.dir), fgb(text), lim)
	if pr.dir == b.cwd {
		c.put(x+2, r.y, "you are here", fgs(rose), lim)
	}
	c.put(r.x, r.y+1, elidePath(tildeHome(pr.dir), r.w), fgs(muted), lim)

	y := r.y + 3
	if gi := b.gitOf(pr.dir); gi != nil {
		x = c.put(r.x, y, g.git+"  ", fgs(love), lim)
		where := "a git repository"
		if gi.Remote != "" {
			where = gi.Remote
		}
		c.put(x, y, clipText(where, lim-x), fgs(text), lim)
		y++
		if gi.Author != "" {
			x = c.put(r.x, y, g.users+"  ", fgs(iris), lim)
			who := "by " + gi.Author
			if gi.Mine {
				who += " (you)"
			}
			c.put(x, y, clipText(who, lim-x), fgs(subtle), lim)
			y++
		}
		y++
	}
	shelf := shelfOf(pr.dir)
	x = c.put(r.x, y, g.shelf+"  ", fgs(pine), lim)
	c.put(x, y, elidePath(tildeHome(shelf)+string(filepath.Separator), lim-x), fgs(pine), lim)
	y++
	contents := filepath.Join(contentsDir(pr.dir), "contents.md")
	x = c.put(r.x, y, g.page+"  ", fgs(foam), lim)
	if isFile(contents) {
		c.put(x, y, "contents.md", fgs(foam), lim)
	} else {
		c.put(x, y, "no contents.md yet", fgs(muted), lim)
	}
	y++
	x = c.put(r.x, y, g.pdf+"  ", fgs(love), lim)
	c.put(x, y, plural(pr.count, "paper"), fgs(subtle), lim)
	y += 2

	items := b.papersIn(pr.dir)
	tagCount := map[string]int{}
	var tags []string
	for _, it := range items {
		for _, t := range it.e.Tags {
			if tagCount[t] == 0 {
				tags = append(tags, t)
			}
			tagCount[t]++
		}
	}
	if len(tags) > 0 {
		section(c, r, y, "tags")
		y += 2
		x = r.x
		for _, t := range tags {
			w := textWidth(t) + 4
			if x+w > lim {
				y++
				x = r.x
			}
			x = c.put(x, y, g.capL, fgs(overlay), lim)
			x = c.put(x, y, "#"+t, on(tagHue(t), overlay), lim)
			x = c.put(x, y, g.capR, fgs(overlay), lim) + 1
		}
		y += 2
	}

	section(c, r, y, "papers")
	y += 2
	for _, it := range items {
		if y >= r.y+r.h {
			break
		}
		x := c.put(r.x, y, g.pdf+" ", fgs(love), lim)
		yr := ""
		if it.e.Year > 0 {
			yr = fmt.Sprint(it.e.Year)
		}
		c.put(x, y, clipText(it.e.Title, lim-x-len(yr)-2), fgs(subtle), lim)
		if yr != "" {
			c.put(lim-len(yr), y, yr, fgs(gold), lim)
		}
		y++
	}
}

// notesFor returns the first lines you wrote in this paper's notes.md, from
// the project you are inside, else the one you launched from, else any.
func (b *browser) notesFor(it *item, max int) []string {
	var pick string
	for _, u := range it.e.UsedIn {
		d := projectOf(u)
		if d == b.scope || (pick == "" && d == b.cwd) {
			pick = u
		}
	}
	if pick == "" && len(it.e.UsedIn) > 0 {
		pick = it.e.UsedIn[0]
	}
	if pick == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(pick, "notes.md"))
	if err != nil {
		return nil
	}
	var out []string
	for i, l := range strings.Split(string(raw), "\n") {
		t := strings.TrimSpace(l)
		if t == "" || (i == 0 && strings.HasPrefix(t, "# ")) {
			continue
		}
		out = append(out, t)
		if len(out) == max {
			break
		}
	}
	return out
}

// elidePath shortens a path from the front: the last components are the ones
// that say which project it is.
func elidePath(p string, width int) string {
	if textWidth(p) <= width || width < 8 {
		return p
	}
	parts := strings.Split(p, string(filepath.Separator))
	for i := 1; i < len(parts); i++ {
		cand := "…" + string(filepath.Separator) + strings.Join(parts[i:], string(filepath.Separator))
		if textWidth(cand) <= width {
			return cand
		}
	}
	return clipText(p, width)
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// drawRootContents previews the highlighted root in the middle column: its
// papers or its projects, unselected, so you can see what l will open.
func (b *browser) drawRootContents(c *canvas, r rect) {
	g := b.g()
	if b.cursor == 2 {
		if len(b.tags) == 0 {
			b.emptyState(c, r, g.tag, "No tags yet", "")
			return
		}
		for i, t := range b.tags {
			if i >= r.h {
				break
			}
			b.entry(c, r, r.y+i, g.tag, tagHue(t.name), t.name, fmt.Sprint(t.count), muted, false, false)
		}
		return
	}
	if b.cursor == 1 {
		if len(b.projects) == 0 {
			b.emptyState(c, r, g.folder, "No project holds a paper yet", "")
			return
		}
		for i, pr := range b.projects {
			if i >= r.h {
				break
			}
			icon, h, meta := g.folder, gold, fmt.Sprint(pr.count)
			if pr.dir == b.cwd {
				icon, h, meta = g.here, rose, "here  "+meta
			}
			b.entry(c, r, r.y+i, icon, h, filepath.Base(pr.dir), meta, muted, false, false)
		}
		return
	}
	if len(b.all) == 0 {
		b.emptyState(c, r, g.library, "The library is empty", "run fetchpaper serve, then save from your browser")
		return
	}
	for i, idx := range b.shown {
		if i >= r.h {
			break
		}
		it := b.all[idx]
		meta := ""
		if names := projectsOf(it); len(names) > 0 {
			meta = strings.Join(names, " ")
		}
		b.entry(c, r, r.y+i, g.pdf, love, it.e.Title, meta, pine, false, false)
	}
}

// previewTags lists every tag as a pill, sized by how often it is used.
func (b *browser) previewTags(c *canvas, r rect) {
	g := b.g()
	lim := r.x + r.w
	x := c.put(r.x, r.y, g.tag+" ", fgs(iris), lim)
	c.put(x, r.y, "Tags", fgb(text), lim)
	c.put(r.x, r.y+1, "browse the library by subject", fgs(muted), lim)
	c.put(r.x, r.y+2, plural(len(b.tags), "tag"), fgs(subtle), lim)
	y := r.y + 4
	if len(b.tags) == 0 {
		return
	}
	section(c, r, y, "most used")
	y += 2
	x = r.x
	for _, t := range b.tags {
		label := fmt.Sprintf("#%s %d", t.name, t.count)
		w := textWidth(label) + 3
		if x+w > lim {
			y++
			x = r.x
			if y >= r.y+r.h {
				return
			}
		}
		x = c.put(x, y, g.capL, fgs(overlay), lim)
		x = c.put(x, y, "#"+t.name, on(tagHue(t.name), overlay), lim)
		x = c.put(x, y, " "+fmt.Sprint(t.count), on(muted, overlay), lim)
		x = c.put(x, y, g.capR, fgs(overlay), lim) + 1
	}
}

// fileFacts describes the document: size, pages, and how long it takes to
// read. Pages come from pdfinfo, once per paper, off the drawing path.
func (b *browser) fileFacts(it *item) string {
	pdf := filepath.Join(it.e.LibraryPath, "paper.pdf")
	fi, err := os.Stat(pdf)
	if err != nil {
		return ""
	}
	parts := []string{humanBytes(fi.Size())}
	if v, ok := b.pages.Load(it.e.LibraryPath); ok {
		if n := v.(int); n > 0 {
			parts = append(parts, plural(n, "page"))
		}
	} else {
		b.pages.Store(it.e.LibraryPath, 0)
		go func(dir string) {
			if n := pdfPages(filepath.Join(dir, "paper.pdf")); n > 0 {
				b.pages.Store(dir, n)
				b.dirty.Store(true)
			}
		}(it.e.LibraryPath)
	}
	b.mu.RLock()
	words := len(strings.Fields(it.body))
	b.mu.RUnlock()
	if words > 300 {
		// The background index caps the text it holds, so very long papers
		// read as at least this long.
		mins := (words + 229) / 230
		parts = append(parts, fmt.Sprintf("~%d min read", mins))
	}
	return strings.Join(parts, "  ·  ")
}

func pdfPages(pdf string) int {
	out, err := exec.Command("pdfinfo", pdf).Output()
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(l, "Pages:") {
			n, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(l, "Pages:")))
			return n
		}
	}
	return 0
}

// matchSnippet returns the passage around the first search term found in the
// full text but not in the title or authors — the reason this paper matched.
func (b *browser) matchSnippet(it *item) string {
	f := parseQuery(b.query)
	if len(f.free) == 0 {
		return ""
	}
	b.mu.RLock()
	body := it.body
	b.mu.RUnlock()
	for _, term := range f.free {
		t := strings.ToLower(term)
		if strings.Contains(it.meta, t) {
			continue
		}
		i := strings.Index(body, t)
		if i < 0 {
			continue
		}
		lo, hi := maxInt(0, i-90), minInt(len(body), i+len(t)+110)
		for lo > 0 && body[lo]&0xC0 == 0x80 {
			lo--
		}
		for hi < len(body) && body[hi]&0xC0 == 0x80 {
			hi++
		}
		return strings.Join(strings.Fields(body[lo:hi]), " ")
	}
	return ""
}

// drawInputField is the text being typed, at the bottom left beside the
// mode, as in yazi: the / filter on the list in front of you, or the search
// tab's query. A filter stays shown, without the caret, while it applies.
func (b *browser) drawInputField(c *canvas, x, y int) int {
	gl := b.g()
	var sigil, query string
	var typing bool
	var h hue
	switch {
	case b.loc == paneFind && b.find != nil:
		sigil, query, typing, h = gl.search, b.find.query, b.find.typing, rose
	case b.typing || b.query != "":
		sigil, query, typing, h = "/", b.query, b.typing, iris
	default:
		return x
	}
	room := max(12, c.w/3)
	shown := query
	if w := textWidth(shown); w > room-6 {
		r := []rune(shown)
		shown = "…" + string(r[len(r)-(room-7):]) // keep the end, where you are typing
	}
	x = c.put(x, y, gl.capL, fgs(surfaceC), c.w)
	x = c.put(x, y, " "+sigil+" ", style{fg: h, bg: surfaceC, hasFg: true, hasBg: true, bold: true}, c.w)
	x = c.put(x, y, shown, style{fg: text, bg: surfaceC, hasFg: true, hasBg: true}, c.w)
	if typing {
		x = c.put(x, y, "▏", style{fg: rose, bg: surfaceC, hasFg: true, hasBg: true}, c.w)
	} else if query == "" {
		x = c.put(x, y, " ", style{bg: surfaceC, hasBg: true}, c.w)
	}
	x = c.put(x, y, " ", style{bg: surfaceC, hasBg: true}, c.w)
	return c.put(x, y, gl.capR, fgs(surfaceC), c.w)
}
