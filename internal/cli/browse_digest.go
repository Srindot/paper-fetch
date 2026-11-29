package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/srindot/paper-fetch/internal/citations"
	"github.com/srindot/paper-fetch/internal/digest"
	"github.com/srindot/paper-fetch/internal/index"
)

// The digest root in the browser. The first visit of a session fetches (or
// reuses today's copy) in the background; the list is today's preprints,
// best match first, the preview says why each one matched.

type digestView struct {
	loading    bool
	err        string
	items      []digest.Ranked
	categories []string
	fetched    time.Time
}

func (b *browser) openDigest(refresh bool) {
	b.mu.Lock()
	if b.digest != nil && b.digest.loading {
		b.mu.Unlock()
		return
	}
	if b.digest != nil && !refresh {
		b.mu.Unlock()
		return
	}
	dv := &digestView{loading: true}
	if b.digest != nil {
		dv.items, dv.categories = b.digest.items, b.digest.categories
	}
	b.digest = dv
	entries := make([]index.Entry, 0, len(b.all))
	for _, it := range b.all {
		entries = append(entries, it.e)
	}
	b.mu.Unlock()

	go func() {
		ranked, cats, at, err := rankedDigest(entries, refresh)
		b.mu.Lock()
		dv.loading = false
		dv.categories = cats
		if err != nil {
			dv.err = err.Error()
		} else {
			dv.items, dv.fetched, dv.err = ranked, at, ""
		}
		b.mu.Unlock()
		b.dirty.Store(true)
	}()
}

// digestItems is safe to call from the input loop.
func (b *browser) digestItems() []digest.Ranked {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.digest == nil {
		return nil
	}
	return b.digest.items
}

func (b *browser) currentDigest() *digest.Ranked {
	items := b.digestItems()
	if b.loc != paneDigest || b.cursor < 0 || b.cursor >= len(items) {
		return nil
	}
	return &items[b.cursor]
}

// digestKey handles the keys that mean something different on a preprint
// you do not own yet. It reports false for keys the browser handles as
// usual (moving, switching roots, help, quitting).
func (b *browser) digestKey(c byte) bool {
	r := b.currentDigest()
	switch c {
	case 'R':
		b.openDigest(true)
		b.say("fetching today's arXiv…")
		return true
	}
	if r == nil {
		return false
	}
	switch c {
	case 'o', 'l', 13, 10:
		b.report(openExternal(r.Link()), "opened "+r.Link()+" — save it with the browser extension")
	case 'P':
		b.report(openExternal(r.PDFLink()), "opened the PDF")
	case 'y':
		w := searchLine(citationsWork(*r))
		b.copied(w, "copied · "+clipText(w, 60))
	case 'Y':
		b.copied(r.Title, "copied title")
	case 'u':
		b.copied(r.Link(), "copied link · "+r.Link())
	case 's':
		b.report(openExternal(scholarURL(citationsWork(*r))), "searching Google Scholar")
	default:
		return false
	}
	return true
}

func (b *browser) drawDigestList(c *canvas, r rect) {
	g := b.g()
	b.mu.RLock()
	dv := b.digest
	var loading bool
	var errMsg string
	var items []digest.Ranked
	var cats []string
	if dv != nil {
		loading, errMsg, items, cats = dv.loading, dv.err, dv.items, dv.categories
	}
	b.mu.RUnlock()

	switch {
	case dv == nil || (loading && len(items) == 0):
		b.emptyState(c, r, g.digest, spinner[int(time.Now().UnixMilli()/90)%len(spinner)]+" fetching today's arXiv…",
			strings.Join(loadDigestConfig().Categories, " · "))
		b.dirty.Store(true) // keep the spinner turning
		return
	case errMsg != "" && len(items) == 0:
		b.emptyState(c, r, g.warn, clipText(errMsg, r.w-4), "R to try again")
		return
	case len(items) == 0:
		b.emptyState(c, r, g.digest, "Nothing new in "+strings.Join(cats, ", "),
			"change them with: fetchpaper digest -cat cs.RO,eess.SY")
		return
	}

	owned := map[string]bool{}
	for _, it := range b.all {
		if it.e.ArxivID != "" {
			owned[it.e.ArxivID] = true
		}
	}
	b.scroll(r.h)
	for i := b.offset; i < len(items) && i < b.offset+r.h; i++ {
		it := items[i]
		y := r.y + i - b.offset
		icon, h := g.digest, love
		if owned[it.ID] {
			icon, h = g.check, foam
		}
		meta := fmt.Sprintf("%3.0f%%  %s", it.Score*100, it.Primary)
		b.entry(c, r, y, icon, h, it.Title, meta, muted, i == b.cursor, true)
		b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
	}
}

func (b *browser) previewDigest(c *canvas, r rect) {
	g := b.g()
	it := b.currentDigest()
	if it == nil {
		return
	}
	lim := r.x + r.w
	y := r.y
	for _, line := range wrapLines(it.Title, r.w, 4) {
		c.put(r.x, y, line, fgb(text).linked(it.Link()), lim)
		y++
	}
	y++
	who := strings.Join(it.Authors, ", ")
	if len(it.Authors) > 4 {
		who = strings.Join(it.Authors[:4], ", ") + fmt.Sprintf(" and %d more", len(it.Authors)-4)
	}
	for _, line := range wrapLines(who, r.w-3, 2) {
		c.put(r.x, y, g.users, fgs(iris), lim)
		c.put(r.x+3, y, line, fgs(subtle), lim)
		y++
	}
	c.put(r.x, y, g.year, fgs(gold), lim)
	c.put(r.x+3, y, it.Published.Local().Format("2 Jan 2006")+"  ·  "+strings.Join(it.Categories, " "), fgs(muted), lim)
	y++
	c.put(r.x, y, g.link, fgs(pine), lim)
	c.put(r.x+3, y, clipText(it.Link(), r.w-3), fgs(foam).linked(it.Link()), lim)
	y += 2

	// Why it is here.
	done, left := progressBar(it.Score, 12)
	x := c.put(r.x, y, "match ", fgs(subtle), lim)
	x = c.put(x, y, done, fgs(gold), lim)
	x = c.put(x, y, left, fgs(highlight), lim)
	c.put(x+1, y, fmt.Sprintf("%.0f%%", it.Score*100), fgs(gold), lim)
	y++
	if len(it.Why) > 0 {
		for _, line := range wrapLines("matches your "+strings.Join(it.Why, " · "), r.w, 2) {
			c.put(r.x, y, line, fgs(iris), lim)
			y++
		}
	}
	if it.Author != "" {
		c.put(r.x, y, clipText("by an author you have saved: "+it.Author, r.w), fgs(foam), lim)
		y++
	}
	y++
	if y < r.y+r.h-1 {
		y = b.sectionHeading(c, r, y, "ABSTRACT")
		for _, line := range wrapLines(it.Abstract, r.w, r.y+r.h-y) {
			c.put(r.x, y, line, fgs(text), lim)
			y++
		}
	}
}

// sectionHeading draws a heading with a rule after it and returns the next row.
func (b *browser) sectionHeading(c *canvas, r rect, y int, title string) int {
	x := c.put(r.x, y, title, fgb(subtle), r.x+r.w)
	c.put(x+1, y, strings.Repeat("─", max(0, r.x+r.w-x-1)), fgs(highlight), r.x+r.w)
	return y + 2
}

// citationsWork lets a preprint use the same copy and search helpers as the
// citation tree.
func citationsWork(r digest.Ranked) citations.Work {
	return citations.Work{Title: r.Title, Authors: r.Authors}
}

// previewDigestRoot describes the digest before you open it.
func (b *browser) previewDigestRoot(c *canvas, r rect) {
	g := b.g()
	lim := r.x + r.w
	c.put(r.x, r.y, g.digest+"  Digest", fgb(love), lim)
	lines := []string{
		"Today's arXiv in the categories you follow, ranked by how much each",
		"preprint resembles the papers you have saved.",
		"",
		"Following: " + strings.Join(loadDigestConfig().Categories, " · "),
		"",
		"Change them with",
		"  fetchpaper digest -cat cs.RO,eess.SY,cs.LG",
	}
	y := r.y + 2
	for _, l := range lines {
		for _, w := range wrapLines(l, r.w, 3) {
			c.put(r.x, y, w, fgs(subtle), lim)
			y++
		}
		if l == "" {
			y++
		}
	}
}
