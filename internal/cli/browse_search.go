package cli

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/srindot/paper-fetch/internal/citations"
)

// Searching everything: S opens the right-hand column on a search of
// OpenAlex rather than one paper's citations. One query looks for papers on
// the topic and for researchers by name at once; tab switches between them.
// Results behave like the citation tree: papers you own are ticked, l
// unfolds a paper into its references or a researcher into their papers, y u
// copy, ⏎ opens in the browser, where the extension saves as usual.
//
// A researcher comes with their record: h-index, i10-index, papers,
// citations and citations a year, what they write about, ORCID.

type searchState struct {
	query   string
	editing bool
	loading bool
	err     string
	ran     string // the query the results are for
	papers  int    // how many papers match in all
	people  int    // how many researchers
}

func (b *browser) openSearch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.focus = false
	b.cites = &citesView{search: &searchState{editing: true}, tab: tabRefs}
}

// searchInput edits the query. Caller holds b.mu.
func (b *browser) searchInput(cv *citesView, in []byte) int {
	sr := cv.search
	switch c := in[0]; {
	case c == 0x1b && len(in) >= 3 && in[1] == '[':
		return 3 // arrows: nothing to move through while typing
	case c == 0x1b:
		if sr.ran == "" {
			b.cites = nil // nothing searched yet: close
		} else {
			sr.editing, sr.query = false, sr.ran
		}
	case c == 13 || c == 10:
		if q := strings.TrimSpace(sr.query); q != "" {
			sr.editing = false
			b.runSearch(cv)
		}
	case c == 127 || c == 8:
		if r := []rune(sr.query); len(r) > 0 {
			sr.query = string(r[:len(r)-1])
		}
	case c == 23: // ctrl-w
		q := strings.TrimRight(sr.query, " ")
		if i := strings.LastIndex(q, " "); i >= 0 {
			sr.query = q[:i+1]
		} else {
			sr.query = ""
		}
	case c == 21: // ctrl-u
		sr.query = ""
	case c == 3:
		b.quit = true
	case c >= 32:
		r, size := utf8.DecodeRune(in)
		if r != utf8.RuneError || size > 1 {
			sr.query += string(r)
			return size
		}
	}
	return 1
}

// runSearch asks for papers and researchers at once. Caller holds b.mu.
func (b *browser) runSearch(cv *citesView) {
	sr := cv.search
	q := strings.TrimSpace(sr.query)
	if q == "" {
		return
	}
	sr.loading, sr.err = true, ""
	go func() {
		var (
			wg         sync.WaitGroup
			works      []citations.Work
			people     []citations.Author
			nw, np     int
			werr, perr error
		)
		wg.Add(2)
		go func() { defer wg.Done(); works, nw, werr = citations.SearchWorks(q) }()
		go func() { defer wg.Done(); people, np, perr = citations.SearchAuthors(q) }()
		wg.Wait()

		b.mu.Lock()
		defer b.mu.Unlock()
		defer b.dirty.Store(true)
		if b.cites != cv || strings.TrimSpace(sr.query) != q {
			return // closed, or another search since
		}
		sr.loading = false
		if werr != nil && perr != nil {
			sr.err = werr.Error()
			return
		}
		sr.ran, sr.papers, sr.people = q, nw, np
		cv.roots[tabRefs] = nodesOf(works)
		cv.roots[tabAuthors] = authorNodes(people)
		cv.cur, cv.off = [3]int{}, [3]int{}
		// A name finds researchers rather than papers: show them first.
		if len(people) > 0 && (len(works) == 0 || looksLikeName(q, people[0].Name)) {
			cv.tab = tabAuthors
		} else {
			cv.tab = tabRefs
		}
	}()
}

// looksLikeName reports whether the query is the top researcher's name, give
// or take initials and case.
func looksLikeName(q, name string) bool {
	qs := strings.Fields(strings.ToLower(q))
	if len(qs) == 0 || len(qs) > 4 {
		return false
	}
	ns := strings.ToLower(name)
	for _, w := range qs {
		if !strings.Contains(ns, strings.TrimSuffix(w, ".")) {
			return false
		}
	}
	return true
}

// drawSearchLine is the query under the tabs, and how much matched.
func (b *browser) drawSearchLine(c *canvas, r rect, sr *searchState, tab int) {
	g := b.g()
	lim := r.x + r.w
	x := c.put(r.x, r.y+1, g.search+" ", fgs(gold), lim)
	if sr.editing {
		x = c.put(x, r.y+1, clipText(sr.query, lim-x-2), fgb(text), lim)
		c.put(x, r.y+1, "▏", fgs(rose), lim)
		return
	}
	x = c.put(x, r.y+1, clipText(sr.query, lim-x-14), fgs(text), lim)
	if sr.ran != "" {
		n, what := sr.papers, "papers"
		if tab == tabAuthors {
			n, what = sr.people, "researchers"
		}
		c.put(x+2, r.y+1, clipText(commas(n)+" "+what, lim-x-2), fgs(muted), lim)
	}
}

// drawResearcher is a researcher's record, in the details box.
func (b *browser) drawResearcher(c *canvas, r rect, n *citeNode) {
	a := n.author
	lim := r.x + r.w
	y := r.y
	end := r.y + r.h
	line := func(s string, st style) {
		if y < end && s != "" {
			c.put(r.x, y, clipText(s, r.w), st, lim)
			y++
		}
	}

	x := c.put(r.x, y, clipText(a.Name, r.w-22), fgb(iris).linked(a.Link()), lim)
	if a.ORCID != "" && lim-x > 22 {
		c.put(lim-len(a.ORCID)-6, y, "ORCID "+a.ORCID, fgs(muted).linked("https://orcid.org/"+a.ORCID), lim)
	}
	y++
	where := a.Institution
	if a.Country != "" && where != "" {
		where += " · " + a.Country
	}
	line(where, fgs(subtle))

	// The numbers.
	if a.Works > 0 || a.HIndex > 0 {
		x := r.x
		put := func(k, v string) {
			if x > r.x {
				x = c.put(x, y, " · ", fgs(muted), lim)
			}
			x = c.put(x, y, k+" ", fgs(subtle), lim)
			x = c.put(x, y, v, fgb(gold), lim)
		}
		put("h-index", fmt.Sprint(a.HIndex))
		put("i10", fmt.Sprint(a.I10))
		put("papers", commas(a.Works))
		put("cited", commas(a.Cited))
		y++
		if a.MeanCited2y > 0 {
			line(fmt.Sprintf("%.1f citations per paper over the last two years", a.MeanCited2y), fgs(muted))
		}
	}
	if len(a.Topics) > 0 && y < end {
		for _, l := range wrapLines(strings.Join(a.Topics, " · "), r.w, 1) {
			line(l, fgs(foam))
		}
	}
	if len(a.Years) > 1 && y < end {
		spark, from, to := sparkline(a.Years, r.w-24)
		x := c.put(r.x, y, "cited a year ", fgs(subtle), lim)
		x = c.put(x, y, spark, fgs(gold), lim)
		c.put(x+1, y, fmt.Sprintf("%d–%d", from, to), fgs(muted), lim)
		y++
	}
	switch {
	case n.loaded:
		line(fmt.Sprintf("%d of their papers below, most cited first", len(n.children)), fgs(pine))
	default:
		line("l lists their papers, most cited first · u copies the profile", fgs(pine))
	}
}

// sparkline draws citations a year as bars, the most recent years that fit.
func sparkline(years []citations.YearCount, w int) (string, int, int) {
	if w < 4 {
		w = 4
	}
	if len(years) > w {
		years = years[len(years)-w:]
	}
	most := 0
	for _, y := range years {
		most = max(most, y.Cited)
	}
	bars := []rune("▁▂▃▄▅▆▇█")
	if !unicodeOK {
		bars = []rune(" .:-=+*#")
	}
	var sb strings.Builder
	for _, y := range years {
		i := 0
		if most > 0 {
			i = y.Cited * (len(bars) - 1) / most
		}
		sb.WriteRune(bars[i])
	}
	return sb.String(), years[0].Year, years[len(years)-1].Year
}

// commas writes 9986 as 9,986.
func commas(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return "-" + commas(-n)
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
