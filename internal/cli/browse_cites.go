package cli

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/srindot/paper-fetch/internal/citations"
	"github.com/srindot/paper-fetch/internal/library"
)

// The citation tree: c on a paper. A column opens on the right with what the
// paper cites; tab turns it round to what cites it. Any paper in it unfolds
// with l into its own references (or citers), fetched from OpenAlex as you
// go, so you can walk from a recent paper back to the foundations of its
// field, or forward to the newest work built on it.
//
// Papers already in your library are drawn in foam with a tick, and ⏎ on one
// jumps to it. For the rest: y copies "Title — Authors" for a search, u the
// link, Y the title alone; ⏎ opens the link and s searches Google Scholar.
//
// The first level is kept beside the paper (citations.json); every branch
// unfolded is kept in <library>/.cache/openalex, so walking back over the
// tree costs nothing and works offline.

type citeNode struct {
	w        citations.Work
	open     bool
	loaded   bool
	loading  bool
	err      string
	children []*citeNode
}

type citesView struct {
	it      *item
	tab     int // 0 references, 1 cited by
	cur     [2]int
	off     [2]int
	loading bool
	err     string
	set     *citations.Set
	roots   [2][]*citeNode
}

var citeTabs = []string{"references", "cited by"}

// citeRow is one visible line of the tree.
type citeRow struct {
	n      *citeNode
	depth  int
	last   bool   // the last of its siblings
	guides []bool // for each ancestor level: does a line continue below?
	parent *citeNode
	status string // "loading", "error" or "empty": a placeholder under an open node
}

func nodesOf(ws []citations.Work) []*citeNode {
	out := make([]*citeNode, len(ws))
	for i, w := range ws {
		out[i] = &citeNode{w: w}
	}
	return out
}

func (cv *citesView) setLoaded(set *citations.Set) {
	cv.set = set
	cv.roots[0] = nodesOf(set.References)
	cv.roots[1] = nodesOf(set.CitedBy)
}

// rows flattens the open part of the current tab's tree. Caller holds b.mu.
func (cv *citesView) rows() []citeRow {
	var out []citeRow
	var walk func(ns []*citeNode, depth int, guides []bool, parent *citeNode)
	walk = func(ns []*citeNode, depth int, guides []bool, parent *citeNode) {
		for i, n := range ns {
			last := i == len(ns)-1
			out = append(out, citeRow{n: n, depth: depth, last: last, guides: guides, parent: parent})
			if !n.open {
				continue
			}
			// The first level has no connector of its own, so its children
			// are simply indented; deeper levels continue a line while
			// siblings follow.
			sub := append(append([]bool{}, guides...), !last && depth > 0)
			switch {
			case n.loading:
				out = append(out, citeRow{depth: depth + 1, last: true, guides: sub, parent: n, status: "loading"})
			case n.err != "":
				out = append(out, citeRow{depth: depth + 1, last: true, guides: sub, parent: n, status: "error"})
			case n.loaded && len(n.children) == 0:
				out = append(out, citeRow{depth: depth + 1, last: true, guides: sub, parent: n, status: "empty"})
			default:
				walk(n.children, depth+1, sub, n)
			}
		}
	}
	walk(cv.roots[cv.tab], 0, nil, nil)
	return out
}

func citeCacheDir() string { return filepath.Join(library.Root(), ".cache", "openalex") }

func (b *browser) openCites() {
	it := b.current()
	if it == nil {
		return
	}
	cv := &citesView{it: it}
	b.mu.Lock()
	b.cites = cv
	if set, err := citations.Load(it.e.LibraryPath); err == nil {
		cv.setLoaded(set)
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	b.fetchCites(cv)
}

// fetchCites looks the paper up in the background; the pane shows a spinner
// meanwhile and the rest of the browser stays usable.
func (b *browser) fetchCites(cv *citesView) {
	if cv.it.e.DOI == "" && cv.it.e.ArxivID == "" {
		cv.err = "This paper has no DOI or arXiv id, so it cannot be looked up."
		return
	}
	cv.loading, cv.err = true, ""
	doi, arxiv, dir := cv.it.e.DOI, cv.it.e.ArxivID, cv.it.e.LibraryPath
	go func() {
		set, err := citations.Fetch(doi, arxiv)
		if err == nil {
			_ = citations.Save(dir, set)
		}
		b.mu.Lock()
		cv.loading = false
		switch {
		case errors.Is(err, citations.ErrUnknown):
			cv.err = "OpenAlex has no record of this paper yet."
		case err != nil:
			cv.err = err.Error()
		default:
			cv.setLoaded(set)
		}
		b.mu.Unlock()
		b.dirty.Store(true)
	}()
}

// unfold opens a node, fetching its branch the first time.
func (b *browser) unfold(n *citeNode, d citations.Direction) {
	if n.loaded || n.loading {
		n.open = true
		return
	}
	if n.w.ID == "" {
		n.open, n.err = true, "OpenAlex gave no id for this paper, so it cannot be unfolded"
		return
	}
	n.open, n.loading, n.err = true, true, ""
	id := n.w.ID
	go func() {
		ws, err := citations.List(id, d, citeCacheDir())
		b.mu.Lock()
		n.loading = false
		if err != nil {
			n.err = err.Error()
		} else {
			n.loaded = true
			n.children = nodesOf(ws)
		}
		b.mu.Unlock()
		b.dirty.Store(true)
	}()
}

func (b *browser) closeCites() {
	b.mu.Lock()
	b.cites = nil
	b.mu.Unlock()
}

// citeKey handles keys while the pane is open.
func (b *browser) citeKey(in []byte) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	cv := b.cites
	rows := cv.rows()
	t := cv.tab
	if cv.cur[t] >= len(rows) {
		cv.cur[t] = max(0, len(rows)-1)
	}
	var row *citeRow
	if cv.cur[t] < len(rows) {
		row = &rows[cv.cur[t]]
	}
	var w *citations.Work
	if row != nil && row.n != nil {
		w = &row.n.w
	}
	dir := citations.Direction(t)

	move := func(n int) {
		cv.cur[t] = max(0, min(len(rows)-1, cv.cur[t]+n))
	}
	// toParent moves the cursor to the row of a node's parent.
	toParent := func() bool {
		if row == nil || row.parent == nil {
			return false
		}
		for i, r := range rows {
			if r.n == row.parent {
				cv.cur[t] = i
				return true
			}
		}
		return false
	}
	right := func() {
		if row != nil && row.n != nil {
			b.unfold(row.n, dir)
		}
	}
	left := func() {
		switch {
		case row != nil && row.n != nil && row.n.open:
			row.n.open = false
		case toParent():
		default:
			b.cites = nil
		}
	}

	if in[0] == 0x1b {
		if len(in) >= 3 && in[1] == '[' {
			switch in[2] {
			case 'A':
				move(-1)
			case 'B':
				move(1)
			case 'C':
				right()
			case 'D':
				left()
			case 'Z': // shift-tab
				cv.tab = 1 - cv.tab
			}
			return 3
		}
		b.cites = nil
		return 1
	}

	switch in[0] {
	case 'j':
		move(1)
	case 'k':
		move(-1)
	case 4: // ctrl-d
		move(b.listRows() / 2)
	case 21: // ctrl-u
		move(-b.listRows() / 2)
	case 'g':
		cv.cur[t] = 0
	case 'G':
		cv.cur[t] = max(0, len(rows)-1)
	case 'l':
		right()
	case 'h':
		left()
	case 9:
		cv.tab = 1 - cv.tab
	case 'c', 'q':
		b.cites = nil
	case 'R':
		// Refetch the branch under the cursor, or the whole first level.
		if row != nil && row.n != nil && row.n.open && row.n.loaded {
			row.n.loaded, row.n.children = false, nil
			b.unfold(row.n, dir)
		} else {
			cv.set, cv.roots = nil, [2][]*citeNode{}
			b.fetchCites(cv)
		}
	case 'y':
		if w != nil {
			s := searchLine(*w)
			b.copied(s, "copied · "+clipText(s, 60))
		}
	case 'Y':
		if w != nil {
			b.copied(w.Title, "copied title")
		}
	case 'u':
		if w != nil {
			if link := w.Link(); link != "" {
				b.copied(link, "copied link · "+link)
			} else {
				b.failed("no link known for this paper")
			}
		}
	case 13, 10, 'o':
		if w == nil {
			break
		}
		if it := b.ownedItem(*w); it != nil {
			b.cites = nil
			b.mu.Unlock()
			b.jumpTo(it)
			b.mu.Lock()
			break
		}
		if link := w.Link(); link != "" {
			b.report(openExternal(link), "opened "+link)
		} else {
			b.report(openExternal(scholarURL(*w)), "searching Google Scholar")
		}
	case 's':
		if w != nil {
			b.report(openExternal(scholarURL(*w)), "searching Google Scholar")
		}
	case 3:
		b.quit = true
	}
	return 1
}

// jumpTo shows a paper in the library with the cursor on it.
func (b *browser) jumpTo(target *item) {
	b.query = ""
	b.goTo(paneLibrary, "")
	for i, idx := range b.shown {
		if b.all[idx] == target {
			b.cursor = i
			break
		}
	}
	b.say("in your library · " + clipText(target.e.Title, 60))
}

func (b *browser) copied(s, msg string) {
	if _, err := toClipboard(s); err != nil {
		b.failed(err.Error())
		return
	}
	b.say(msg)
}

// searchLine is what you would type into a search box to find the paper.
func searchLine(w citations.Work) string {
	a := w.Authors
	if len(a) > 3 {
		a = append(a[:3:3], "et al.")
	}
	if len(a) == 0 {
		return w.Title
	}
	return w.Title + " — " + strings.Join(a, ", ")
}

func scholarURL(w citations.Work) string {
	q := w.Title
	if len(w.Authors) > 0 {
		q += " " + w.Authors[0]
	}
	return "https://scholar.google.com/scholar?q=" + url.QueryEscape(q)
}

// ownership matches works against the library by DOI, by arXiv's DOI for a
// preprint, and failing both by title, since old reports often have no DOI.
type ownership struct {
	byDOI   map[string]*item
	byTitle map[string]*item
}

func (b *browser) ownership() ownership {
	o := ownership{byDOI: map[string]*item{}, byTitle: map[string]*item{}}
	for _, it := range b.all {
		if it.e.DOI != "" {
			o.byDOI[strings.ToLower(it.e.DOI)] = it
		}
		if it.e.ArxivID != "" {
			o.byDOI["10.48550/arxiv."+strings.ToLower(it.e.ArxivID)] = it
		}
		if k := titleKey(it.e.Title); len(k) > 12 {
			o.byTitle[k] = it
		}
	}
	return o
}

func (o ownership) of(w citations.Work) *item {
	if w.DOI != "" {
		if it := o.byDOI[strings.ToLower(w.DOI)]; it != nil {
			return it
		}
	}
	if k := titleKey(w.Title); len(k) > 12 {
		return o.byTitle[k]
	}
	return nil
}

func (b *browser) ownedItem(w citations.Work) *item { return b.ownership().of(w) }

// titleKey reduces a title to its letters and digits, so punctuation and
// case differences between sources do not hide a match.
func titleKey(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

func (b *browser) drawCites(c *canvas, r rect) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	cv := b.cites
	g := b.g()
	lim := r.x + r.w
	set := cv.set

	// Tabs: references · cited by, with counts.
	x := r.x
	for i, name := range citeTabs {
		n := ""
		if set != nil {
			if i == 0 {
				n = fmt.Sprint(len(set.References))
			} else {
				n = fmt.Sprint(len(set.CitedBy))
				if set.CitedByTotal > len(set.CitedBy) {
					n = fmt.Sprintf("%d of %d", len(set.CitedBy), set.CitedByTotal)
				}
			}
		}
		label := " " + name
		if n != "" {
			label += " " + n
		}
		label += " "
		if i == cv.tab {
			x = c.put(x, r.y, g.capL, fgs(gold), lim)
			x = c.put(x, r.y, label, onb(baseC, gold), lim)
			x = c.put(x, r.y, g.capR, fgs(gold), lim)
		} else {
			x = c.put(x+1, r.y, label, fgs(muted), lim)
		}
		x++
	}
	c.put(r.x, r.y+1, clipText(cv.it.e.Title, r.w), fgs(subtle), lim)

	// The details of the selected paper sit at the bottom; the tree takes
	// the rest.
	// On a short terminal the tree matters more than the details.
	detailH := 6
	switch {
	case r.h < 14:
		detailH = 0
	case r.h < 22:
		detailH = 4
	}
	body := rect{r.x, r.y + 3, r.w, r.h - 4 - detailH}
	switch {
	case cv.loading:
		c.put(body.x, body.y, spinner[0]+" asking OpenAlex…", fgs(gold), lim)
		return
	case cv.err != "":
		y := body.y
		for _, line := range wrapLines(cv.err, r.w, 4) {
			c.put(body.x, y, line, fgs(love), lim)
			y++
		}
		c.put(body.x, y+1, "R to try again · esc to close", fgs(muted), lim)
		return
	}

	rows := cv.rows()
	if len(rows) == 0 {
		msg := "OpenAlex lists no references for this paper."
		if cv.tab == 1 {
			msg = "Nothing cites this paper yet, as far as OpenAlex knows."
		}
		for i, line := range wrapLines(msg, r.w, 3) {
			c.put(body.x, body.y+i, line, fgs(muted), lim)
		}
		return
	}

	t := cv.tab
	cv.cur[t] = max(0, min(len(rows)-1, cv.cur[t]))
	if cv.cur[t] < cv.off[t] {
		cv.off[t] = cv.cur[t]
	}
	if cv.cur[t] >= cv.off[t]+body.h {
		cv.off[t] = cv.cur[t] - body.h + 1
	}

	owned := b.ownership()
	guide := func(s string) string {
		if unicodeOK {
			return s
		}
		return map[string]string{"│  ": "|  ", "├─ ": "|- ", "└─ ": "`- ", "▸": ">", "▾": "v"}[s]
	}
	for i := cv.off[t]; i < len(rows) && i < cv.off[t]+body.h; i++ {
		row := rows[i]
		y := body.y + i - cv.off[t]
		sel := i == cv.cur[t]
		bg := func(st style) style {
			if sel {
				return st.withBg(highlight)
			}
			return st
		}
		if sel {
			c.fill(r.x, y, r.w, style{bg: highlight, hasBg: true})
		}

		// Tree guides.
		x := r.x
		for _, more := range row.guides {
			if more {
				x = c.put(x, y, guide("│  "), bg(fgs(highlight)), lim)
			} else {
				x = c.put(x, y, "   ", bg(fgs(highlight)), lim)
			}
		}
		branch := "├─ "
		if row.last {
			branch = "└─ "
		}
		if row.depth > 0 {
			x = c.put(x, y, guide(branch), bg(fgs(muted)), lim)
		}

		if row.status != "" {
			msg, h := "nothing listed", muted
			switch row.status {
			case "loading":
				msg, h = spinner[0]+" asking OpenAlex…", gold
			case "error":
				msg, h = row.parent.err, love
			}
			c.put(x, y, clipText(msg, lim-x), bg(fgs(h)), lim)
			continue
		}

		n := row.n
		arrow := guide("▸")
		if n.open {
			arrow = guide("▾")
		}
		x = c.put(x, y, arrow+" ", bg(fgs(muted)), lim)

		mine := owned.of(n.w) != nil
		titleSt := fgs(text)
		if mine {
			x = c.put(x, y, g.check+" ", bg(fgb(foam)), lim)
			titleSt = fgb(foam)
		}
		if sel && !mine {
			titleSt = fgb(rose)
		}
		if link := n.w.Link(); link != "" {
			titleSt = titleSt.linked(link)
		}

		// Right side: first author's surname and year, if there is room.
		meta := ""
		if len(n.w.Authors) > 0 {
			f := strings.Fields(n.w.Authors[0])
			meta = f[len(f)-1]
		}
		if n.w.Year > 0 {
			meta = strings.TrimSpace(meta + " " + fmt.Sprint(n.w.Year))
		}
		room := lim - x - 1
		if meta != "" && room > 30 {
			room -= textWidth(meta) + 2
			c.put(lim-textWidth(meta)-1, y, meta, bg(fgs(muted)), lim)
		}
		c.put(x, y, clipText(n.w.Title, room), bg(titleSt), lim)
		b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "cite", i})
	}

	// Details of the selected paper.
	dy := r.y + r.h - 1 - detailH
	if detailH > 0 {
		c.put(r.x, dy, strings.Repeat("─", r.w), fgs(highlight), lim)
	}
	if cur := rows[cv.cur[t]]; cur.n != nil && detailH > 0 {
		w := cur.n.w
		it := owned.of(w)
		y := dy + 1
		for _, line := range wrapLines(w.Title, r.w, max(1, detailH-4)) {
			st := fgb(text)
			if it != nil {
				st = fgb(foam)
			}
			c.put(r.x, y, line, st, lim)
			y++
		}
		who := strings.Join(w.Authors, ", ")
		if len(w.Authors) > 3 {
			who = strings.Join(w.Authors[:3], ", ") + " et al."
		}
		c.put(r.x, y, clipText(who, r.w), fgs(subtle), lim)
		y++
		var facts []string
		if w.Venue != "" {
			facts = append(facts, w.Venue)
		}
		if w.Year > 0 {
			facts = append(facts, fmt.Sprint(w.Year))
		}
		if w.Cited > 0 {
			facts = append(facts, fmt.Sprintf("cited %d", w.Cited))
		}
		if y < r.y+r.h-1 {
			c.put(r.x, y, clipText(strings.Join(facts, " · "), r.w), fgs(muted), lim)
		}
		y++
		if y >= r.y+r.h-1 {
			// no room for the last line
		} else if it != nil {
			c.put(r.x, y, g.check+" in your library — ⏎ goes to it", fgs(foam), lim)
		} else if link := w.Link(); link != "" {
			c.put(r.x, y, clipText(link, r.w), fgs(pine).linked(link), lim)
		}
	}

	hint := "l/h unfold · y copy · u link · ⏎ open · s scholar · tab " + citeTabs[1-cv.tab]
	c.put(r.x, r.y+r.h-1, clipText(hint, r.w), fgs(muted), lim)
}
