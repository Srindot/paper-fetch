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
// reuses today's copy) in the background. The day is laid out as one list,
// read top to bottom once:
//
//	▾ #mpc · 6               a section per tag of yours, best section first;
//	    92%  Differentiable…  each paper once, under the tag it resembles most
//	▸ other close matches · 12   matches none of your tags (folded)
//	▸ below the line · 790       the rest of the day, weakest last (folded)
//
// What you were shown on an earlier day is left out, since the two-day
// window overlaps yesterday's; a brings it back. f keeps one topic only.
// Folding a section is remembered.

type digestView struct {
	loading    bool
	err        string
	items      []digest.Ranked // the whole day, ranked
	categories []string
	fetched    time.Time
	seen       digest.Seen // as it was when the day was loaded

	all    bool            // include what was shown on earlier days
	filter string          // a section key: only this topic
	opened map[string]bool // sections opened or closed this session, over the defaults
	match  string          // the / filter

	built bool
	plan  digestPlan
	rows  []digestRow
}

// digestRow is a section heading or a paper under one.
type digestRow struct {
	key   string // the section's key
	head  bool
	label string
	n     int
	open  bool
	item  *digest.Ranked
}

// Section keys besides the tags themselves.
const (
	otherKey = "\x00other"
	belowKey = "\x00below"
)

func sectionKey(topic string) string {
	if topic == "" {
		return otherKey
	}
	return topic
}

// isOpen says whether a section is unfolded: what you chose this session,
// else what you chose before, else open for tags and folded for the rest
// (unless there is nothing else to show).
func (dv *digestView) isOpen(key string, cfg digestConfig, onlyOther bool) bool {
	if v, ok := dv.opened[key]; ok {
		return v
	}
	switch key {
	case belowKey:
		return false
	case otherKey:
		return !cfg.OtherShut || onlyOther
	}
	for _, f := range cfg.Folded {
		if f == key {
			return false
		}
	}
	return true
}

// rebuild lays the day out again after a fold, a filter or a fresh fetch.
// Caller holds b.mu.
func (dv *digestView) rebuild() {
	cfg := loadDigestConfig()
	items := dv.items
	if words := findWords(dv.match); len(words) > 0 {
		items = nil
		for _, r := range dv.items {
			hay := r.Title + " " + strings.Join(r.Authors, " ") + " " + r.Topic + " " + r.Primary + " " + strings.Join(r.Why, " ")
			if hasAll(hay, words) {
				items = append(items, r)
			}
		}
	}
	dv.plan = planDigest(items, dv.seen, time.Now().Format("2006-01-02"), dv.all, cfg.show())
	onlyOther := len(dv.plan.Sections) == 1 && dv.plan.Sections[0].Topic == ""
	dv.rows = dv.rows[:0]
	for _, sec := range dv.plan.Sections {
		key := sectionKey(sec.Topic)
		if dv.filter != "" && dv.filter != key {
			continue
		}
		open := dv.isOpen(key, cfg, onlyOther)
		dv.rows = append(dv.rows, digestRow{key: key, head: true, label: sectionLabel(sec.Topic), n: len(sec.Items), open: open})
		if open {
			for i := range sec.Items {
				dv.rows = append(dv.rows, digestRow{key: key, item: &sec.Items[i]})
			}
		}
	}
	var below []digest.Ranked
	for _, r := range dv.plan.Below {
		if dv.filter == "" || dv.filter == belowKey || dv.filter == sectionKey(r.Topic) {
			below = append(below, r)
		}
	}
	if len(below) > 0 {
		open := dv.isOpen(belowKey, cfg, false)
		dv.rows = append(dv.rows, digestRow{key: belowKey, head: true, label: "below the line", n: len(below), open: open})
		if open {
			for i := range below {
				dv.rows = append(dv.rows, digestRow{key: belowKey, item: &below[i]})
			}
		}
	}
	dv.built = true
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
	dv := &digestView{loading: true, opened: map[string]bool{}}
	if old := b.digest; old != nil {
		dv.items, dv.categories, dv.seen = old.items, old.categories, old.seen
		dv.all, dv.filter, dv.opened = old.all, old.filter, old.opened
		dv.rebuild()
	}
	b.digest = dv
	entries := make([]index.Entry, 0, len(b.all))
	for _, it := range b.all {
		entries = append(entries, it.e)
	}
	b.mu.Unlock()

	go func() {
		ranked, cats, at, err := rankedDigest(entries, refresh)
		seen := digest.LoadSeen(digestCacheDir())
		b.mu.Lock()
		dv.loading = false
		dv.categories = cats
		if err != nil {
			dv.err = err.Error()
		} else {
			dv.items, dv.fetched, dv.err, dv.seen = ranked, at, "", seen
			dv.rebuild()
		}
		var shown []string
		for _, sec := range dv.plan.Sections {
			for _, r := range sec.Items {
				shown = append(shown, r.ID)
			}
		}
		b.mu.Unlock()
		// Remember what today put in front of you; a fresh copy of the record,
		// so the view keeps the one it was laid out with.
		_ = digest.LoadSeen(digestCacheDir()).Mark(digestCacheDir(), shown, time.Now())
		b.dirty.Store(true)
	}()
}

// digestRows is the laid-out day; safe to call from the input loop.
func (b *browser) digestRows() []digestRow {
	b.mu.Lock()
	defer b.mu.Unlock()
	dv := b.digest
	if dv == nil {
		return nil
	}
	if !dv.built && len(dv.items) > 0 {
		if dv.opened == nil {
			dv.opened = map[string]bool{}
		}
		dv.rebuild()
	}
	return dv.rows
}

// digestCount is how many papers are above the line.
func (b *browser) digestCount() int {
	b.digestRows()
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.digest == nil {
		return 0
	}
	return b.digest.plan.shown()
}

func (b *browser) currentDigestRow() *digestRow {
	rows := b.digestRows()
	if b.loc != paneDigest || b.cursor < 0 || b.cursor >= len(rows) {
		return nil
	}
	return &rows[b.cursor]
}

// currentDigest is the paper under the cursor, nil on a heading.
func (b *browser) currentDigest() *digest.Ranked {
	if r := b.currentDigestRow(); r != nil {
		return r.item
	}
	return nil
}

// relayout rebuilds the rows and keeps the cursor on the same paper or
// heading where it can.
func (b *browser) relayout(change func(dv *digestView)) {
	var key, id string
	if r := b.currentDigestRow(); r != nil {
		key = r.key
		if r.item != nil {
			id = r.item.ID
		}
	}
	b.mu.Lock()
	dv := b.digest
	change(dv)
	dv.rebuild()
	rows := dv.rows
	b.mu.Unlock()

	b.cursor = 0
	for i, r := range rows {
		if (id != "" && r.item != nil && r.item.ID == id) || (id == "" && r.head && r.key == key) {
			b.cursor = i
			break
		}
	}
	if id != "" && (b.cursor >= len(rows) || rows[b.cursor].item == nil) {
		// The paper was folded away: stand on its heading.
		for i, r := range rows {
			if r.head && r.key == key {
				b.cursor = i
			}
		}
	}
}

// toggleSection opens or closes a section and remembers the choice.
func (b *browser) toggleSection(row *digestRow) {
	key, open := row.key, !row.open
	b.relayout(func(dv *digestView) { dv.opened[key] = open })
	if key == belowKey {
		return // always starts folded
	}
	cfg := loadDigestConfig()
	if key == otherKey {
		cfg.OtherShut = !open
	} else {
		var kept []string
		for _, f := range cfg.Folded {
			if f != key {
				kept = append(kept, f)
			}
		}
		if !open {
			kept = append(kept, key)
		}
		cfg.Folded = kept
	}
	if err := saveDigestConfig(cfg); err != nil {
		b.failed(err.Error())
	}
}

// digestKey handles the keys that mean something different in the digest.
// It reports false for keys the browser handles as usual (moving, switching
// roots, help, quitting).
func (b *browser) digestKey(c byte) bool {
	switch c {
	case 'R':
		b.openDigest(true)
		b.say("fetching today's arXiv…")
		return true
	}
	row := b.currentDigestRow()
	if row == nil || b.digest == nil {
		return false
	}
	switch c {
	case 'a':
		var all bool
		b.relayout(func(dv *digestView) { dv.all = !dv.all; all = dv.all })
		if all {
			b.say("showing papers from earlier days too")
		} else {
			b.say("only what is new today")
		}
		return true
	case 'f':
		var filter string
		b.relayout(func(dv *digestView) {
			if dv.filter != "" {
				dv.filter = ""
			} else {
				dv.filter = row.key
			}
			filter = dv.filter
		})
		if filter == "" {
			b.say("every topic")
		} else {
			b.say("only " + sectionLabelKey(filter) + " · f again for every topic")
		}
		return true
	}

	if row.head {
		switch c {
		case 'l', 13, 10, ' ':
			b.toggleSection(row)
			return true
		case 'h':
			if row.open {
				b.toggleSection(row)
				return true
			}
		}
		return false
	}

	r := row.item
	switch c {
	case 'h':
		// Up to the heading; h there folds, and again goes back.
		rows := b.digestRows()
		for i := b.cursor; i >= 0; i-- {
			if rows[i].head {
				b.cursor = i
				break
			}
		}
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
	case 'W':
		b.report(openExternal(scholarURL(citationsWork(*r))), "searching Google Scholar")
	default:
		return false
	}
	return true
}

func sectionLabelKey(key string) string {
	switch key {
	case otherKey:
		return "other close matches"
	case belowKey:
		return "below the line"
	}
	return sectionLabel(key)
}

func (b *browser) drawDigestList(c *canvas, r rect) {
	g := b.g()
	rows := b.digestRows()
	b.mu.RLock()
	dv := b.digest
	var loading bool
	var errMsg, filter string
	var cats []string
	var items, seenBefore int
	if dv != nil {
		loading, errMsg, cats, items, filter = dv.loading, dv.err, dv.categories, len(dv.items), dv.filter
		seenBefore = dv.plan.SeenBefore
	}
	b.mu.RUnlock()

	switch {
	case dv == nil || (loading && items == 0):
		b.emptyState(c, r, g.digest, spinner[int(time.Now().UnixMilli()/90)%len(spinner)]+" fetching today's arXiv…",
			strings.Join(loadDigestConfig().Categories, " · "))
		b.dirty.Store(true) // keep the spinner turning
		return
	case errMsg != "" && items == 0:
		b.emptyState(c, r, g.warn, clipText(errMsg, r.w-4), "R to try again")
		return
	case len(rows) == 0 && seenBefore > 0:
		b.emptyState(c, r, g.check, "Nothing new since you last looked",
			fmt.Sprintf("a shows the %d you have seen", seenBefore))
		return
	case len(rows) == 0:
		msg := "Nothing new in " + strings.Join(cats, ", ")
		if filter != "" {
			msg = "Nothing in " + sectionLabelKey(filter) + " · f for every topic"
		}
		b.emptyState(c, r, g.digest, msg, "change them with: fetchpaper digest -cat cs.RO,eess.SY")
		return
	}

	owned := map[string]bool{}
	for _, it := range b.all {
		if it.e.ArxivID != "" {
			owned[it.e.ArxivID] = true
		}
	}
	arrow := func(open bool) string {
		switch {
		case !unicodeOK && open:
			return "v"
		case !unicodeOK:
			return ">"
		case open:
			return "▾"
		}
		return "▸"
	}
	b.scroll(r.h)
	for i := b.offset; i < len(rows) && i < b.offset+r.h; i++ {
		row := rows[i]
		y := r.y + i - b.offset
		sel := i == b.cursor
		if row.head {
			h := gold
			switch {
			case row.key == otherKey:
				h = subtle
			case row.key == belowKey:
				h = muted
			case strings.HasPrefix(row.key, "#"):
				h = tagHue(strings.SplitN(row.key, " · ", 2)[0]) // the tag's own colour
			}
			b.entry(c, r, y, arrow(row.open), h, row.label, fmt.Sprint(row.n), muted, sel, true)
			if !sel {
				// Headings in bold, so the list reads as sections.
				c.put(r.x+3, y, clipText(row.label, r.w-10), fgb(h), r.x+r.w-1)
			}
		} else {
			it := row.item
			icon, h := g.digest, love
			if owned[it.ID] {
				icon, h = g.check, foam
			}
			meta := fmt.Sprintf("%3.0f%%  %-8s", it.Score*100, it.Primary)
			b.entry(c, rect{r.x + 2, r.y, r.w - 2, r.h}, y, icon, h, it.Title, meta, muted, sel, true)
		}
		b.hits = append(b.hits, hit{r.x, r.x + r.w, y, "row", i})
	}
}

func (b *browser) previewDigest(c *canvas, r rect) {
	row := b.currentDigestRow()
	if row == nil {
		return
	}
	if row.head {
		b.previewDigestSection(c, r, row)
		return
	}
	g := b.g()
	it := row.item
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
	switch {
	case strings.HasPrefix(it.Topic, "#"):
		c.put(r.x, y, clipText("most like your papers tagged "+it.Topic, r.w), fgs(gold), lim)
		y++
	case strings.HasPrefix(it.Topic, digest.LikePrefix):
		c.put(r.x, y, clipText("most like your "+strings.TrimPrefix(it.Topic, digest.LikePrefix), r.w), fgs(gold), lim)
		y++
	}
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

// previewDigestSection says what a section is and, for a tag, which of your
// papers it is measured against.
func (b *browser) previewDigestSection(c *canvas, r rect, row *digestRow) {
	g := b.g()
	lim := r.x + r.w
	x := c.put(r.x, r.y, g.tag+" ", fgs(gold), lim)
	c.put(x, r.y, row.label, fgb(text), lim)
	y := r.y + 2
	say := func(s string, h hue) {
		for _, line := range wrapLines(s, r.w, 4) {
			c.put(r.x, y, line, fgs(h), lim)
			y++
		}
	}
	switch row.key {
	case otherKey:
		say(plural(row.n, "paper")+" that resemble your library but no one topic of it.", subtle)
	case belowKey:
		say(plural(row.n, "weaker match")+" from the same days, best first.", subtle)
	default:
		if title, ok := strings.CutPrefix(row.key, digest.LikePrefix); ok {
			say(plural(row.n, "new paper")+" most like your paper "+title+".", subtle)
			y++
			say("Tag it and papers like it gather under the tag instead.", muted)
			break
		}
		say(plural(row.n, "new paper")+" most like your papers tagged "+row.key+".", subtle)
		y++
		first := strings.TrimPrefix(strings.SplitN(row.key, " · ", 2)[0], "#")
		if tagged := b.papersTagged(first); len(tagged) > 0 {
			y = b.sectionHeading(c, r, y, "YOURS")
			for _, it := range tagged {
				if y >= r.y+r.h-4 {
					break
				}
				x := c.put(r.x, y, g.pdf+" ", fgs(foam), lim)
				c.put(x, y, clipText(it.e.Title, lim-x), fgs(text), lim)
				y++
			}
		}
	}
	y++
	if y < r.y+r.h {
		verb := "l unfolds"
		if row.open {
			verb = "l folds"
		}
		say(verb+" · f shows only this · a includes what you saw before", muted)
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
		"Today's arXiv in the categories you follow, sorted under your tags and",
		"ranked by how much each preprint resembles the papers you have saved.",
		"What you saw on an earlier day is left out.",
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

// digestStatus is the digest's part of the status bar.
func (b *browser) digestStatus() string {
	n := b.digestCount()
	b.mu.RLock()
	defer b.mu.RUnlock()
	s := plural(n, "new paper") + " for you"
	if dv := b.digest; dv != nil {
		if dv.plan.SeenBefore > 0 {
			s += fmt.Sprintf(" · %d seen before", dv.plan.SeenBefore)
		}
		if dv.all {
			s = plural(n, "paper") + " · including seen"
		}
		if dv.filter != "" {
			s += " · " + sectionLabelKey(dv.filter) + " only"
		}
	}
	return s
}
