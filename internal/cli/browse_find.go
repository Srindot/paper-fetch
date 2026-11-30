package cli

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// The search tab (gs, or s from anywhere): one query across everything you
// have, grouped by what matched:
//
//	PAPERS 3        by title, authors, abstract terms, journal, tags…
//	AUTHORS 2       people in your library; ⏎ lists their papers
//	TAGS 1          ⏎ opens the tag
//	KEYWORDS 2      publisher keywords; ⏎ lists the papers carrying one
//	PROJECTS 1      ⏎ opens the project
//	search everything online for "…"   (S: OpenAlex)
//
// Results update as you type. ↑ ↓ choose while typing and ⏎ goes; esc stops
// typing and leaves the results to browse with j k; / types again.
//
// It is distinct from /, which filters the list in front of you.

type finder struct {
	query  string
	typing bool
	rows   []findRow
}

type findKind int

const (
	findHead findKind = iota
	findPaper
	findAuthor
	findTag
	findKeyword
	findProject
	findOnline
)

type findRow struct {
	kind   findKind
	label  string
	n      int     // papers behind an author, tag or keyword
	it     *item   // a paper
	items  []*item // an author's or keyword's papers
	name   string  // a tag
	dir    string  // a project
	detail string  // shown dimmed at the right
}

// findLimit caps each group, so one common word cannot bury the rest.
const findLimit = 30

func (b *browser) openFind() {
	if b.find == nil {
		b.find = &finder{}
	}
	b.jumpRoot(rootSearch)
	b.find.typing = true
}

// findWords splits a query into lowercase words.
func findWords(q string) []string { return strings.Fields(strings.ToLower(q)) }

func hasAll(hay string, words []string) bool {
	hay = strings.ToLower(hay)
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return len(words) > 0
}

// rebuildFind runs the query over the library.
func (b *browser) rebuildFind() {
	f := b.find
	f.rows = f.rows[:0]
	words := findWords(f.query)
	if len(words) == 0 {
		return
	}
	group := func(title string, rows []findRow) {
		if len(rows) == 0 {
			return
		}
		f.rows = append(f.rows, findRow{kind: findHead, label: title, n: len(rows)})
		if len(rows) > findLimit {
			rows = rows[:findLimit]
		}
		f.rows = append(f.rows, rows...)
	}

	// Papers: the same matching as the filter, best first.
	pf := parseQuery(f.query)
	type scored struct {
		it *item
		s  int
	}
	var ps []scored
	b.mu.RLock()
	for _, it := range b.all {
		if s, ok := pf.match(it); ok {
			ps = append(ps, scored{it, s})
		}
	}
	b.mu.RUnlock()
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].s > ps[j].s })
	var papers []findRow
	for _, p := range ps {
		meta := ""
		if p.it.e.Year > 0 {
			meta = fmt.Sprint(p.it.e.Year)
		}
		papers = append(papers, findRow{kind: findPaper, label: p.it.e.Title, it: p.it, detail: meta})
	}
	group("PAPERS", papers)

	// Authors, from every record's full author list.
	byName := map[string]*findRow{}
	var names []string
	for _, it := range b.all {
		p, err := b.paperFor(it)
		if err != nil {
			continue
		}
		for _, a := range p.Authors {
			name := strings.TrimSpace(a.Given + " " + a.Family)
			if name == "" || !hasAll(name, words) {
				continue
			}
			key := strings.ToLower(name)
			r := byName[key]
			if r == nil {
				r = &findRow{kind: findAuthor, label: name}
				byName[key] = r
				names = append(names, key)
			}
			r.items = append(r.items, it)
		}
	}
	var authors []findRow
	for _, k := range names {
		r := byName[k]
		r.n, r.detail = len(r.items), plural(len(r.items), "paper")
		authors = append(authors, *r)
	}
	sort.SliceStable(authors, func(i, j int) bool { return authors[i].n > authors[j].n })
	group("AUTHORS", authors)

	var tags []findRow
	for _, t := range b.tags {
		if hasAll(t.name, words) {
			tags = append(tags, findRow{kind: findTag, label: "#" + t.name, name: t.name, n: t.count, detail: plural(t.count, "paper")})
		}
	}
	group("TAGS", tags)

	byKw := map[string]*findRow{}
	var kws []string
	for _, it := range b.all {
		for _, k := range it.e.Keywords {
			if !hasAll(k, words) {
				continue
			}
			key := strings.ToLower(k)
			r := byKw[key]
			if r == nil {
				r = &findRow{kind: findKeyword, label: k}
				byKw[key] = r
				kws = append(kws, key)
			}
			r.items = append(r.items, it)
		}
	}
	var keywords []findRow
	for _, k := range kws {
		r := byKw[k]
		r.n, r.detail = len(r.items), plural(len(r.items), "paper")
		keywords = append(keywords, *r)
	}
	sort.SliceStable(keywords, func(i, j int) bool { return keywords[i].n > keywords[j].n })
	group("KEYWORDS", keywords)

	var projects []findRow
	for _, pr := range b.projects {
		name := pr.dir
		if gi := b.gitOf(pr.dir); gi != nil {
			name += " " + gi.Author + " " + gi.Remote
		}
		if hasAll(name, words) {
			projects = append(projects, findRow{kind: findProject, label: projectTitle(b, pr), dir: pr.dir, n: pr.count,
				detail: plural(pr.count, "paper")})
		}
	}
	group("PROJECTS", projects)

	f.rows = append(f.rows, findRow{kind: findOnline, label: fmt.Sprintf("search everything published for “%s”", strings.TrimSpace(f.query))})
}

// projectTitle names a project as the projects list does.
func projectTitle(b *browser, pr project) string {
	if gi := b.gitOf(pr.dir); gi != nil {
		return gi.projectName(pr.dir)
	}
	return filepath.Base(pr.dir)
}

// findSelect puts the cursor on the first result that is not a heading.
func (b *browser) findSelect() {
	b.cursor, b.offset = 0, 0
	for i, r := range b.find.rows {
		if r.kind != findHead {
			b.cursor = i
			return
		}
	}
}

// findMove moves through results, stepping over headings.
func (b *browser) findMove(n int) {
	rows := b.find.rows
	i := b.cursor
	for {
		i += n
		if i < 0 || i >= len(rows) {
			return
		}
		if rows[i].kind != findHead {
			b.cursor = i
			return
		}
	}
}

// findKey handles keys on the search tab, returning how many bytes it used,
// or 0 to leave the key to the browser.
func (b *browser) findKey(in []byte) int {
	f := b.find
	if f == nil {
		return 0
	}
	if f.typing {
		switch c := in[0]; {
		case c == 0x1b && len(in) >= 3 && in[1] == '[':
			switch in[2] {
			case 'A':
				b.findMove(-1)
			case 'B':
				b.findMove(1)
			}
			return 3
		case c == 0x1b:
			f.typing = false
		case c == 13 || c == 10:
			f.typing = false
			b.findAct()
		case c == 14: // ctrl-n
			b.findMove(1)
		case c == 16: // ctrl-p
			b.findMove(-1)
		case c == 127 || c == 8:
			if r := []rune(f.query); len(r) > 0 {
				f.query = string(r[:len(r)-1])
				b.rebuildFind()
				b.findSelect()
			}
		case c == 23: // ctrl-w
			q := strings.TrimRight(f.query, " ")
			if i := strings.LastIndex(q, " "); i >= 0 {
				f.query = q[:i+1]
			} else {
				f.query = ""
			}
			b.rebuildFind()
			b.findSelect()
		case c == 21: // ctrl-u
			f.query = ""
			b.rebuildFind()
			b.findSelect()
		case c == 3:
			b.quit = true
		case c >= 32:
			r, size := utf8.DecodeRune(in)
			if r != utf8.RuneError || size > 1 {
				f.query += string(r)
				b.rebuildFind()
				b.findSelect()
				return size
			}
		}
		return 1
	}

	switch in[0] {
	case '/', 's', 'i':
		f.typing = true
	case 'j':
		b.findMove(1)
	case 'k':
		b.findMove(-1)
	case 'l', 13, 10:
		b.findAct()
	case 0x1b:
		if len(in) >= 3 && in[1] == '[' {
			switch in[2] {
			case 'A':
				b.findMove(-1)
			case 'B':
				b.findMove(1)
			case 'C':
				b.findAct()
			default:
				return 0
			}
			return 3
		}
		return 0
	default:
		return 0
	}
	return 1
}

// findAct goes where the selected result points.
func (b *browser) findAct() {
	f := b.find
	if b.cursor < 0 || b.cursor >= len(f.rows) {
		return
	}
	r := f.rows[b.cursor]
	switch r.kind {
	case findPaper:
		b.jumpTo(r.it)
	case findAuthor, findKeyword:
		set := map[*item]bool{}
		for _, it := range r.items {
			set[it] = true
		}
		label := r.label
		if r.kind == findKeyword {
			label = "keyword " + r.label
		}
		b.goTo(paneLibrary, "")
		b.rootCur = 0
		b.pin = &pinned{label: label, items: set}
		b.refilter()
		b.say(plural(len(r.items), "paper") + " · " + label + " · h to go back")
	case findTag:
		b.rootCur = 2
		b.goTo(paneTag, r.name)
	case findProject:
		b.rootCur = 1
		b.goTo(paneProject, r.dir)
	case findOnline:
		q := strings.TrimSpace(f.query)
		b.openSearch()
		b.mu.Lock()
		b.cites.search.query, b.cites.search.editing = q, false
		b.runSearch(b.cites)
		b.mu.Unlock()
	}
}

// pinned narrows the library to a set of papers: an author's, or a
// keyword's, chosen in search.
type pinned struct {
	label string
	items map[*item]bool
}

func (b *browser) drawFindList(c *canvas, r rect) {
	g := b.g()
	f := b.find
	if f == nil || strings.TrimSpace(f.query) == "" {
		b.emptyState(c, r, g.search, "Search everything you have",
			"papers · authors · tags · keywords · projects — type to start")
		return
	}
	if len(f.rows) <= 1 {
		b.emptyState(c, r, g.search, "Nothing of yours matches “"+strings.TrimSpace(f.query)+"”",
			"⏎ searches everything published instead")
	}
	b.scroll(r.h)
	for i := b.offset; i < len(f.rows) && i < b.offset+r.h; i++ {
		row := f.rows[i]
		y := r.y + i - b.offset
		sel := i == b.cursor
		switch row.kind {
		case findHead:
			x := c.put(r.x+1, y, row.label, fgb(subtle), r.x+r.w-1)
			c.put(x+1, y, fmt.Sprint(row.n), fgs(muted), r.x+r.w-1)
			continue
		case findPaper:
			icon, h := g.pdf, love
			if row.it.e.Status == "read" {
				h = muted
			}
			b.entry(c, rect{r.x + 1, r.y, r.w - 1, r.h}, y, icon, h, row.label, row.detail, muted, sel, true)
		case findAuthor:
			b.entry(c, rect{r.x + 1, r.y, r.w - 1, r.h}, y, g.users, iris, row.label, row.detail, muted, sel, true)
		case findTag:
			b.entry(c, rect{r.x + 1, r.y, r.w - 1, r.h}, y, g.tag, tagHue(row.name), row.label, row.detail, muted, sel, true)
		case findKeyword:
			b.entry(c, rect{r.x + 1, r.y, r.w - 1, r.h}, y, g.quote, foam, row.label, row.detail, muted, sel, true)
		case findProject:
			b.entry(c, rect{r.x + 1, r.y, r.w - 1, r.h}, y, g.folder, gold, row.label, row.detail, muted, sel, true)
		case findOnline:
			b.entry(c, r, y, g.url, pine, row.label, "", muted, sel, true)
		}
		b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
	}
}

func (b *browser) previewFind(c *canvas, r rect) *placement {
	g := b.g()
	f := b.find
	if f == nil || b.cursor < 0 || b.cursor >= len(f.rows) {
		b.previewFindRoot(c, r)
		return nil
	}
	row := f.rows[b.cursor]
	switch row.kind {
	case findPaper:
		return b.previewPaper(c, r, row.it)
	case findAuthor:
		b.previewList(c, r, g.users, iris, row.label, plural(row.n, "paper")+" of theirs in your library", row.items)
	case findKeyword:
		b.previewList(c, r, g.quote, foam, row.label, plural(row.n, "paper")+" carry this keyword", row.items)
	case findTag:
		b.previewList(c, r, g.tag, tagHue(row.name), row.label, plural(row.n, "paper")+" carry this tag", b.papersTagged(row.name))
	case findProject:
		for _, pr := range b.projects {
			if pr.dir == row.dir {
				b.previewProject(c, r, pr)
			}
		}
	case findOnline:
		lim := r.x + r.w
		c.put(r.x, r.y, g.url+"  Everything published", fgb(pine), lim)
		y := r.y + 2
		for _, l := range wrapLines("Searches OpenAlex, about 250 million papers from every publisher, for papers on this topic and researchers by this name, with their h-index and the rest. Also S from anywhere.", r.w, 6) {
			c.put(r.x, y, l, fgs(subtle), lim)
			y++
		}
	}
	return nil
}

// previewFindRoot describes the search tab before it is opened.
func (b *browser) previewFindRoot(c *canvas, r rect) {
	g := b.g()
	lim := r.x + r.w
	c.put(r.x, r.y, g.search+"  Search", fgb(rose), lim)
	lines := []string{
		"One query across everything you have: papers, authors, tags,",
		"publisher keywords and projects, grouped by what matched.",
		"",
		"s from anywhere starts a search; / filters the list in front of you.",
		"The last result searches everything published (S).",
	}
	y := r.y + 2
	for _, l := range lines {
		for _, w := range wrapLines(l, r.w, 3) {
			c.put(r.x, y, w, fgs(subtle), lim)
			y++
		}
	}
}

// findCount is how many results the search tab holds, headings aside.
func (b *browser) findCount() int {
	if b.find == nil {
		return 0
	}
	n := 0
	for _, r := range b.find.rows {
		if r.kind != findHead && r.kind != findOnline {
			n++
		}
	}
	return n
}
