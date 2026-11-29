package cli

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/srindot/paper-fetch/internal/citations"
)

// The citations pane: c on a paper. A column opens on the right listing what
// the paper cites, and with tab what cites it, from OpenAlex. The point is
// to find the next thing to read: y copies "Title — Authors" ready to paste
// into a search, ⏎ opens the paper's DOI, s searches Google Scholar for it.
// References already in your library are ticked.
//
// Lists are fetched once and kept beside the paper (citations.json), so the
// pane opens instantly the second time and works offline.

type citesView struct {
	it      *item
	tab     int // 0 references, 1 cited by
	cur     [2]int
	off     [2]int
	loading bool
	err     string
	set     *citations.Set
}

var citeTabs = []string{"references", "cited by"}

func (cv *citesView) list() []citations.Work {
	if cv.set == nil {
		return nil
	}
	if cv.tab == 1 {
		return cv.set.CitedBy
	}
	return cv.set.References
}

func (b *browser) openCites() {
	it := b.current()
	if it == nil {
		return
	}
	cv := &citesView{it: it}
	b.mu.Lock()
	b.cites = cv
	b.mu.Unlock()
	if set, err := citations.Load(it.e.LibraryPath); err == nil {
		cv.set = set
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
			cv.set = set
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
	cv := b.cites
	list := cv.list()
	b.mu.Unlock()
	t := cv.tab

	move := func(n int) {
		cv.cur[t] = max(0, min(len(list)-1, cv.cur[t]+n))
	}
	if in[0] == 0x1b {
		if len(in) >= 3 && in[1] == '[' {
			switch in[2] {
			case 'A':
				move(-1)
			case 'B':
				move(1)
			case 'D':
				b.closeCites()
			case 'Z': // shift-tab
				cv.tab = 1 - cv.tab
			}
			return 3
		}
		b.closeCites()
		return 1
	}

	var w *citations.Work
	if cv.cur[t] < len(list) {
		w = &list[cv.cur[t]]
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
		cv.cur[t] = max(0, len(list)-1)
	case 9:
		cv.tab = 1 - cv.tab
	case 'c', 'h', 'q':
		b.closeCites()
	case 'R':
		b.mu.Lock()
		cv.set = nil
		b.fetchCites(cv)
		b.mu.Unlock()
	case 'y':
		if w != nil {
			s := searchLine(*w)
			b.copied(s, "copied · "+clipText(s, 60))
		}
	case 'Y':
		if w != nil {
			b.copied(w.Title, "copied title")
		}
	case 13, 10, 'l', 'o':
		if w == nil {
			break
		}
		if w.DOI != "" {
			b.report(openExternal(doiURL(w.DOI)), "opened doi:"+w.DOI)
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

func (b *browser) copied(s, msg string) {
	via, err := toClipboard(s)
	if err != nil {
		b.failed(err.Error())
		return
	}
	_ = via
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

// owned reports which DOIs are already in the library.
func (b *browser) ownedDOIs() map[string]bool {
	out := map[string]bool{}
	for _, it := range b.all {
		if it.e.DOI != "" {
			out[strings.ToLower(it.e.DOI)] = true
		}
	}
	return out
}

func (b *browser) drawCites(c *canvas, r rect) {
	b.mu.RLock()
	cv := b.cites
	loading, errMsg, set := cv.loading, cv.err, cv.set
	list := cv.list()
	b.mu.RUnlock()
	g := b.g()
	lim := r.x + r.w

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
	c.put(r.x, r.y+1, clipText("of "+cv.it.e.Title, r.w), fgs(subtle), lim)

	body := rect{r.x, r.y + 3, r.w, r.h - 4}
	switch {
	case loading:
		c.put(body.x, body.y, spinner[0]+" asking OpenAlex…", fgs(gold), lim)
		return
	case errMsg != "":
		y := body.y
		for _, line := range wrapLines(errMsg, r.w, 4) {
			c.put(body.x, y, line, fgs(love), lim)
			y++
		}
		c.put(body.x, y+1, "R to try again · esc to close", fgs(muted), lim)
		return
	case len(list) == 0:
		msg := "OpenAlex lists no references for this paper."
		if cv.tab == 1 {
			msg = "Nothing cites this paper yet, as far as OpenAlex knows."
		}
		for i, line := range wrapLines(msg, r.w, 3) {
			c.put(body.x, body.y+i, line, fgs(muted), lim)
		}
		return
	}

	owned := b.ownedDOIs()
	// Two lines per entry: the title, then who, when and how cited.
	per := 2
	rows := max(1, body.h/per)
	t := cv.tab
	if cv.cur[t] < cv.off[t] {
		cv.off[t] = cv.cur[t]
	}
	if cv.cur[t] >= cv.off[t]+rows {
		cv.off[t] = cv.cur[t] - rows + 1
	}
	for i := cv.off[t]; i < len(list) && i < cv.off[t]+rows; i++ {
		w := list[i]
		y := body.y + (i-cv.off[t])*per
		sel := i == cv.cur[t]
		titleSt, metaSt := fgs(text), fgs(muted)
		if sel {
			c.fill(r.x, y, r.w, style{bg: highlight, hasBg: true})
			c.fill(r.x, y+1, r.w, style{bg: highlight, hasBg: true})
			titleSt = style{fg: rose, bg: highlight, hasFg: true, hasBg: true, bold: true}
			metaSt = style{fg: subtle, bg: highlight, hasFg: true, hasBg: true}
		}
		mark, markSt := " ", metaSt
		if w.DOI != "" && owned[strings.ToLower(w.DOI)] {
			mark, markSt = g.check, fgs(foam)
			if sel {
				markSt = markSt.withBg(highlight)
			}
		}
		x := c.put(r.x+1, y, mark, markSt, lim)
		tst := titleSt
		if w.DOI != "" {
			tst = tst.linked(doiURL(w.DOI))
		}
		c.put(x+1, y, clipText(w.Title, r.w-4), tst, lim)

		var meta []string
		if len(w.Authors) > 0 {
			a := w.Authors[0]
			if len(w.Authors) > 1 {
				a += " et al."
			}
			meta = append(meta, a)
		}
		if w.Year > 0 {
			meta = append(meta, fmt.Sprint(w.Year))
		}
		if w.Cited > 0 {
			meta = append(meta, fmt.Sprintf("cited %d", w.Cited))
		}
		c.put(r.x+3, y+1, clipText(strings.Join(meta, " · "), r.w-4), metaSt, lim)
		b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "cite", i}, hit{r.x, r.x + r.w, y + 1, "cite", i})
	}
	hint := "y copy title — authors · ⏎ open · s scholar · tab " + citeTabs[1-cv.tab] + " · esc"
	c.put(r.x, r.y+r.h-1, clipText(hint, r.w), fgs(muted), lim)
}
