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

// Three columns, as a file manager draws them: what contains you, what you are
// in, and what is under the cursor. Nothing paints a background, so a
// transparent terminal stays transparent.
func (b *browser) layout() (lw, mw, rw int) {
	lw = 16
	if b.w < 90 {
		lw = 12
	}
	rw = (b.w - lw - 8) * 45 / 100
	if rw < 24 {
		rw = 24
	}
	mw = b.w - lw - rw - 8
	if mw < 20 {
		mw = 20
	}
	return
}

func (b *browser) draw() {
	fmt.Print(homeCursor + clearBelow)
	lw, mw, rw := b.layout()
	rows := b.listRows()

	line("")
	b.drawHeader()

	left := b.leftColumn(lw)
	mid := b.midColumn(mw, rows)
	right := b.rightColumn(rw, rows)

	sep := dim(glyph("│", "|"))
	n := rows
	for i := 0; i < n; i++ {
		line("  " + pad(at(left, i), lw) + " " + sep + " " +
			pad(at(mid, i), mw) + " " + sep + " " + at(right, i))
	}

	b.drawFooter()
}

func at(xs []string, i int) string {
	if i < len(xs) {
		return xs[i]
	}
	return ""
}

// pad right-fills to width, counting cells rather than bytes so colour escapes
// do not throw the columns out.
func pad(s string, width int) string {
	n := visibleLen(s)
	if n >= width {
		return s
	}
	return s + strings.Repeat(" ", width-n)
}

// drawHeader is a breadcrumb: where you are, and how much is there.
func (b *browser) drawHeader() {
	crumb := []string{bold("fetchpaper")}
	switch b.loc {
	case paneInbox:
		crumb = append(crumb, accent("inbox"))
	case paneProjects:
		crumb = append(crumb, accent("projects"))
	case paneProject:
		crumb = append(crumb, secondary("projects"), accent(filepath.Base(b.scope)))
	}
	left := "  " + strings.Join(crumb, "  "+dim(glyph("›", ">"))+"  ")

	right := ""
	b.mu.RLock()
	loaded := b.loaded
	b.mu.RUnlock()
	switch {
	case loaded < len(b.all):
		right = dim(fmt.Sprintf("indexing %d/%d", loaded, len(b.all)))
	case b.loc == paneProjects:
		right = secondary(plural(len(b.projects), "project"))
	case b.loc == paneRoot:
		right = secondary(plural(len(b.all), "paper"))
	default:
		right = secondary(plural(len(b.shown), "paper"))
	}

	if b.typing || b.query != "" {
		q := b.query
		if b.typing {
			q += glyph("▏", "_")
		}
		left += "   " + accent(glyph("/", "/")) + " " + q
	}

	gap := maxInt(1, b.w-visibleLen(left)-visibleLen(right)-2)
	line(left + strings.Repeat(" ", gap) + right)
	line("  " + dim(strings.Repeat(glyph("─", "-"), b.w-4)))
}

// ── columns ─────────────────────────────────────────────────────────────────

// leftColumn shows the level above, with the entry you came through marked.
func (b *browser) leftColumn(w int) []string {
	switch b.loc {
	case paneRoot:
		return nil
	case paneInbox, paneProjects:
		var out []string
		for i, name := range rootNames {
			out = append(out, rowLabel(name, w, i == b.rootCur, false))
		}
		return out
	case paneProject:
		var out []string
		for _, pr := range b.projects {
			out = append(out, rowLabel(elideLeft(filepath.Base(pr.dir), w-2), w,
				pr.dir == b.scope, false))
		}
		return out
	}
	return nil
}

// midColumn is what you are looking at.
func (b *browser) midColumn(w, rows int) []string {
	switch b.loc {
	case paneRoot:
		var out []string
		for i, name := range rootNames {
			count := len(b.all)
			if i == 1 {
				count = len(b.projects)
			}
			out = append(out, rowCounted(name, fmt.Sprint(count), w, i == b.cursor))
		}
		return out

	case paneProjects:
		b.scroll(rows)
		var out []string
		for i := b.offset; i < len(b.projects) && i < b.offset+rows; i++ {
			pr := b.projects[i]
			name := filepath.Base(pr.dir)
			if pr.dir == b.cwd {
				name += " " + glyph("•", "*")
			}
			out = append(out, rowCounted(name, fmt.Sprint(pr.count), w, i == b.cursor))
		}
		return out

	default:
		b.scroll(rows)
		var out []string
		for i := b.offset; i < len(b.shown) && i < b.offset+rows; i++ {
			out = append(out, b.paperRow(b.all[b.shown[i]], w, i == b.cursor))
		}
		return out
	}
}

func (b *browser) scroll(rows int) {
	if b.cursor < b.offset {
		b.offset = b.cursor
	}
	if b.cursor >= b.offset+rows {
		b.offset = b.cursor - rows + 1
	}
	if b.offset < 0 {
		b.offset = 0
	}
}

// paperRow is one line: the title, and in small the projects it is filed in.
func (b *browser) paperRow(it *item, w int, selected bool) string {
	chips := ""
	if b.loc == paneInbox {
		if names := projectsOf(it); len(names) > 0 {
			chips = strings.Join(names, " ")
			if len(chips) > w/3 {
				chips = fmt.Sprintf("%d projects", len(names))
			}
		}
	}
	title := truncate(it.e.Title, maxInt(8, w-2-len(chips)-2))
	marker := "  "
	if selected {
		marker = accent(glyph("▌", "|")) + " "
		title = bold(title)
	} else {
		title = secondary(title)
	}
	if chips == "" {
		return marker + title
	}
	gap := maxInt(1, w-visibleLen(title)-2-len(chips))
	return marker + title + strings.Repeat(" ", gap) + dim(chips)
}

func rowLabel(name string, w int, marked, _ bool) string {
	if marked {
		return accent(glyph("▌", "|")) + " " + secondary(truncate(name, w-2))
	}
	return "  " + dim(truncate(name, w-2))
}

func rowCounted(name, count string, w int, selected bool) string {
	marker := "  "
	label := truncate(name, maxInt(6, w-len(count)-4))
	if selected {
		marker = accent(glyph("▌", "|")) + " "
		label = bold(label)
	} else {
		label = secondary(label)
	}
	gap := maxInt(1, w-visibleLen(label)-2-len(count))
	return marker + label + strings.Repeat(" ", gap) + dim(count)
}

// rightColumn previews whatever the cursor is on.
func (b *browser) rightColumn(w, rows int) []string {
	switch b.loc {
	case paneRoot:
		if b.cursor == 0 {
			return b.previewPapers(b.allItems(), w, rows)
		}
		return b.previewProjects(w, rows)
	case paneProjects:
		if b.cursor < len(b.projects) {
			return b.previewPapers(b.papersIn(b.projects[b.cursor].dir), w, rows)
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

func (b *browser) previewPapers(items []*item, w, rows int) []string {
	out := []string{secondary(plural(len(items), "paper")), ""}
	for _, it := range items {
		if len(out) >= rows {
			break
		}
		out = append(out, dim(gDot()+" ")+secondary(truncate(it.e.Title, w-3)))
	}
	return out
}

func (b *browser) previewProjects(w, rows int) []string {
	out := []string{secondary(plural(len(b.projects), "project")), ""}
	for _, pr := range b.projects {
		if len(out) >= rows {
			break
		}
		out = append(out, dim(gDot()+" ")+secondary(truncate(filepath.Base(pr.dir), w-3))+
			"  "+dim(fmt.Sprint(pr.count)))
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
	for _, l := range wrapLines(it.e.Title, w, 3) {
		out = append(out, bold(l))
	}
	if it.e.Authors != "" {
		out = append(out, secondary(truncate(it.e.Authors, w)))
	}

	meta := []string{}
	if it.e.Year > 0 {
		meta = append(meta, fmt.Sprint(it.e.Year))
	}
	if p != nil && p.ItemType != "" {
		meta = append(meta, p.ItemType)
	}
	if it.e.Journal != "" {
		meta = append(meta, it.e.Journal)
	}
	if len(meta) > 0 {
		out = append(out, dim(truncate(strings.Join(meta, "  "+gDot()+"  "), w)))
	}
	if it.e.ArxivID != "" {
		out = append(out, dim("arXiv:"+it.e.ArxivID))
	} else if it.e.DOI != "" {
		out = append(out, dim("doi:"+truncate(it.e.DOI, w-5)))
	}
	if len(it.e.Tags) > 0 {
		out = append(out, tagged(truncate("#"+strings.Join(it.e.Tags, " #"), w)))
	}

	out = append(out, "")
	if p != nil && p.Abstract != "" {
		left := maxInt(2, rows-len(out)-3)
		for _, l := range wrapLines(p.Abstract, w, left) {
			out = append(out, secondary(l))
		}
	} else {
		out = append(out, dim("no abstract"))
	}

	if names := projectsOf(it); len(names) > 0 {
		out = append(out, "", dim("in ")+path(truncate(strings.Join(names, ", "), w-4)))
	} else {
		out = append(out, "", dim("in no project"))
	}
	return out
}

func (b *browser) drawFooter() {
	line("  " + dim(strings.Repeat(glyph("─", "-"), b.w-4)))

	if b.confirm != "" {
		line("  " + bad(gWarn()+" "+b.confirm) + dim("   y / n"))
		return
	}
	if b.status != "" {
		line("  " + ok(gCheck()) + " " + secondary(b.status))
		return
	}

	var keys []string
	switch b.loc {
	case paneRoot:
		keys = []string{"jk move", "l enter", "/ search", "q quit"}
	case paneProjects:
		keys = []string{"jk move", "l enter", "h back", "/ search", "q quit"}
	default:
		keys = []string{"jk move", "l open", "h back", "/ search",
			"a attach", "y bibtex", "t cite", "d forget", "q quit"}
	}
	hint := strings.Join(keys, "   ")
	for len(keys) > 3 && visibleLen(hint)+4 > b.w {
		keys = keys[:len(keys)-1]
		hint = strings.Join(keys, "   ") + "   " + glyph("…", "...")
	}
	line("  " + dim(hint))
}

// ── helpers ─────────────────────────────────────────────────────────────────

// elideLeft shortens a path from the front, because the last components are
// the ones that tell you which project this is.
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

func wrapLines(s string, width, maxLines int) []string {
	if maxLines < 1 {
		return nil
	}
	words := strings.Fields(s)
	var out []string
	cur := ""
	for _, w := range words {
		switch {
		case cur == "":
			cur = w
		case len(cur)+1+len(w) <= width:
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
		last := out[len(out)-1]
		if len(last) > width-1 {
			last = last[:width-1]
		}
		out[len(out)-1] = last + glyph("…", "...")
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
