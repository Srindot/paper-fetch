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
// The third tab lists the paper's authors; l on one unfolds everything they
// have written, most cited first, and each of those unfolds into its
// references as usual. w opens the pane straight on it.
//
// The first level is kept beside the paper (citations.json); every branch
// unfolded is kept in <library>/.cache/openalex, so walking back over the
// tree costs nothing and works offline.

type citeNode struct {
	w        citations.Work
	author   *citations.Author // set on an author's row; w is then empty
	open     bool
	loaded   bool
	loading  bool
	err      string
	children []*citeNode
}

type citesView struct {
	it      *item
	tab     int // tabRefs, tabCitedBy or tabAuthors
	cur     [3]int
	off     [3]int
	loading bool
	err     string
	set     *citations.Set
	roots   [3][]*citeNode

	authorsLoading bool
	authorsErr     string

	search *searchState // set when the column is a search of OpenAlex, not one paper's citations
}

const (
	tabRefs = iota
	tabCitedBy
	tabAuthors
)

var citeTabs = []string{"references", "cited by", "authors"}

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
	cv.roots[2] = authorNodes(set.Authors)
}

func authorNodes(as []citations.Author) []*citeNode {
	out := make([]*citeNode, len(as))
	for i := range as {
		a := as[i]
		out[i] = &citeNode{author: &a}
	}
	return out
}

// ensureAuthors looks the paper's authors up the first time the tab is
// shown, and keeps them in citations.json beside the rest. Caller holds b.mu.
func (b *browser) ensureAuthors(cv *citesView) {
	if cv.tab != tabAuthors || cv.set == nil || cv.set.Authors != nil || cv.authorsLoading {
		return
	}
	cv.authorsLoading, cv.authorsErr = true, ""
	id, dir := cv.set.ID, cv.it.e.LibraryPath
	go func() {
		as, err := citations.AuthorsOf(id)
		b.mu.Lock()
		cv.authorsLoading = false
		if err != nil {
			cv.authorsErr = err.Error()
		} else {
			if as == nil {
				as = []citations.Author{} // looked up, and there are none
			}
			cv.set.Authors = as
			cv.roots[tabAuthors] = authorNodes(as)
			set := *cv.set
			defer func() { _ = citations.Save(dir, &set) }()
		}
		b.mu.Unlock()
		b.dirty.Store(true)
	}()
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

func (b *browser) openCites(tab int) {
	it := b.current()
	if it == nil {
		return
	}
	cv := &citesView{it: it, tab: tab}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cites = cv
	if set, err := citations.Load(it.e.LibraryPath); err == nil {
		cv.setLoaded(set)
		b.ensureAuthors(cv)
		return
	}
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
			b.ensureAuthors(cv)
		}
		b.mu.Unlock()
		b.dirty.Store(true)
	}()
}

// unfold opens a node, fetching its branch the first time: an author's
// papers, or a paper's references (its citers on the cited-by tab).
func (b *browser) unfold(n *citeNode, tab int) {
	if n.loaded || n.loading {
		n.open = true
		return
	}
	d, id := citations.References, n.w.ID
	switch {
	case n.author != nil:
		d, id = citations.ByAuthor, n.author.ID
	case tab == tabCitedBy:
		d = citations.CitedBy
	}
	if id == "" {
		n.open, n.err = true, "OpenAlex gave no id for this, so it cannot be unfolded"
		return
	}
	n.open, n.loading, n.err = true, true, ""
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

// citeKey handles keys while the pane is open.
func (b *browser) citeKey(in []byte) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	cv := b.cites
	if cv.search != nil && cv.search.editing {
		return b.searchInput(cv, in)
	}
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
	var au *citations.Author
	if row != nil && row.n != nil {
		if row.n.author != nil {
			au = row.n.author
		} else {
			w = &row.n.w
		}
	}
	switchTab := func(by int) {
		if cv.search != nil { // papers ⇄ researchers
			if cv.tab == tabAuthors {
				cv.tab = tabRefs
			} else {
				cv.tab = tabAuthors
			}
			return
		}
		cv.tab = (cv.tab + by + len(citeTabs)) % len(citeTabs)
		b.ensureAuthors(cv)
	}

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
			b.unfold(row.n, t)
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
				switchTab(-1)
			}
			return 3
		}
		b.cites = nil
		return 1
	}

	if au != nil {
		switch in[0] {
		case 'y', 'Y':
			b.copied(au.Name, "copied · "+au.Name)
			return 1
		case 'u':
			if link := au.Link(); link != "" {
				b.copied(link, "copied link · "+link)
			}
			return 1
		case 13, 10:
			right()
			return 1
		case 'o':
			if link := au.Link(); link != "" {
				b.report(openExternal(link), "opened "+link)
			}
			return 1
		case 'W':
			b.report(openExternal(scholarAuthorURL(au.Name)), "searching Google Scholar for "+au.Name)
			return 1
		}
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
		switchTab(1)
	case '/', 'S':
		if cv.search != nil {
			cv.search.editing = true
		}
	case 'c', 'q':
		b.cites = nil
	case 'R':
		// Refetch the branch under the cursor, or the whole first level.
		if row != nil && row.n != nil && row.n.open && row.n.loaded {
			row.n.loaded, row.n.children = false, nil
			b.unfold(row.n, t)
		} else if cv.search != nil {
			b.runSearch(cv)
		} else if t == tabAuthors && cv.set != nil {
			cv.set.Authors, cv.roots[tabAuthors], cv.authorsErr = nil, nil, ""
			b.ensureAuthors(cv)
		} else {
			cv.set, cv.roots = nil, [3][]*citeNode{}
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
	case 'W':
		if w != nil {
			b.report(openExternal(scholarURL(*w)), "searching Google Scholar")
		}
	case 's':
		// s searches your library from anywhere, this column included.
		b.cites = nil
		b.mu.Unlock()
		b.openFind()
		b.mu.Lock()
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

func scholarAuthorURL(name string) string {
	return "https://scholar.google.com/citations?view_op=search_authors&mauthors=" + url.QueryEscape(name)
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

	// Tabs: references · cited by · authors, with counts; papers ·
	// researchers for a search.
	x := r.x
	tabs := citeTabs
	if cv.search != nil {
		tabs = []string{"papers", "", "researchers"}
	}
	for i, name := range tabs {
		if name == "" {
			continue
		}
		n := ""
		if sr := cv.search; sr != nil && sr.ran != "" {
			n = fmt.Sprint(len(cv.roots[i]))
		} else if set != nil {
			switch i {
			case tabRefs:
				n = fmt.Sprint(len(set.References))
			case tabAuthors:
				if set.Authors != nil {
					n = fmt.Sprint(len(set.Authors))
				}
			default:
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
	if sr := cv.search; sr != nil {
		b.drawSearchLine(c, r, sr, cv.tab)
	} else {
		c.put(r.x, r.y+1, clipText(cv.it.e.Title, r.w), fgs(subtle), lim)
	}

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
	// A researcher's record needs more room than a paper's.
	if rs := cv.rows(); len(rs) > 0 && r.h >= 24 {
		if n := rs[max(0, min(len(rs)-1, cv.cur[cv.tab]))].n; n != nil && n.author != nil {
			detailH = 9
		}
	}
	body := rect{r.x, r.y + 3, r.w, r.h - 3 - detailH}
	switch sr := cv.search; {
	case sr != nil && sr.loading:
		c.put(body.x, body.y, spinner[0]+" searching OpenAlex…", fgs(gold), lim)
		return
	case sr != nil && sr.err != "":
		y := body.y
		for _, line := range wrapLines(sr.err, r.w, 4) {
			c.put(body.x, y, line, fgs(love), lim)
			y++
		}
		c.put(body.x, y+1, "/ to search again · esc to close", fgs(muted), lim)
		return
	case sr != nil && sr.ran == "":
		for i, line := range wrapLines("Type a topic (distributed MPC for multi-robot systems) or a researcher's name, then ⏎. "+
			"Papers and researchers are searched together; tab switches between them.", r.w, 6) {
			c.put(body.x, body.y+i, line, fgs(muted), lim)
		}
		return
	case cv.loading:
		c.put(body.x, body.y, spinner[0]+" asking OpenAlex…", fgs(gold), lim)
		return
	case cv.tab == tabAuthors && cv.authorsLoading:
		c.put(body.x, body.y, spinner[0]+" asking OpenAlex who wrote it…", fgs(gold), lim)
		return
	case cv.err != "" || (cv.tab == tabAuthors && cv.authorsErr != ""):
		msg := cv.err
		if msg == "" {
			msg = cv.authorsErr
		}
		y := body.y
		for _, line := range wrapLines(msg, r.w, 4) {
			c.put(body.x, y, line, fgs(love), lim)
			y++
		}
		c.put(body.x, y+1, "R to try again · esc to close", fgs(muted), lim)
		return
	}

	rows := cv.rows()
	if len(rows) == 0 {
		msg := "OpenAlex lists no references for this paper."
		switch {
		case cv.search != nil && cv.tab == tabAuthors:
			msg = "No researcher by that name. / to search again."
		case cv.search != nil:
			msg = "No paper matches. / to search again."
		case cv.tab == tabCitedBy:
			msg = "Nothing cites this paper yet, as far as OpenAlex knows."
		case cv.tab == tabAuthors:
			msg = "OpenAlex lists no authors for this paper."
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

		if a := n.author; a != nil {
			x = c.put(x, y, g.users+" ", bg(fgs(iris)), lim)
			meta := ""
			if a.Works > 0 {
				meta = fmt.Sprintf("%d papers", a.Works)
			}
			if n.loaded {
				if k := ownedAmong(owned, n.children); k > 0 {
					meta = fmt.Sprintf("you have %d · ", k) + meta
				}
			}
			room := lim - x - 1
			if meta != "" && room > 24 {
				room -= textWidth(meta) + 2
				c.put(lim-textWidth(meta)-1, y, meta, bg(fgs(muted)), lim)
			}
			nameSt := fgb(iris)
			if sel {
				nameSt = fgb(rose)
			}
			c.put(x, y, clipText(a.Name, room), bg(nameSt.linked(a.Link())), lim)
			b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "cite", i})
			continue
		}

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
	dy := r.y + r.h - detailH
	if detailH > 0 {
		c.put(r.x, dy, strings.Repeat("─", r.w), fgs(highlight), lim)
	}
	if cur := rows[cv.cur[t]]; cur.n != nil && cur.n.author != nil && detailH > 0 {
		b.drawResearcher(c, rect{r.x, dy + 1, r.w, r.y + r.h - dy - 1}, cur.n)
	} else if cur := rows[cv.cur[t]]; cur.n != nil && detailH > 0 {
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
		if y < r.y+r.h {
			c.put(r.x, y, clipText(strings.Join(facts, " · "), r.w), fgs(muted), lim)
		}
		y++
		if y >= r.y+r.h {
			// no room for the last line
		} else if it != nil {
			c.put(r.x, y, g.check+" in your library — ⏎ goes to it", fgs(foam), lim)
		} else if link := w.Link(); link != "" {
			c.put(r.x, y, clipText(link, r.w), fgs(pine).linked(link), lim)
		}
	}

}

// ownedAmong counts the papers in a list that are already in the library.
func ownedAmong(o ownership, ns []*citeNode) int {
	k := 0
	for _, n := range ns {
		if n.author == nil && o.of(n.w) != nil {
			k++
		}
	}
	return k
}
