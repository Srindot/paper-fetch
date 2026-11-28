package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
	"golang.org/x/term"
)

// The inbox browser.
//
// Nothing here paints a background colour. Every cell keeps whatever the
// terminal is showing, so a transparent or blurred terminal stays that way.
// The cursor is a left bar and added weight rather than a highlight block, for
// the same reason.

const (
	altScreenOn  = "\x1b[?1049h"
	altScreenOff = "\x1b[?1049l"
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
	clearLine    = "\x1b[K"
	homeCursor   = "\x1b[H"
	clearBelow   = "\x1b[J"
)

type item struct {
	e index.Entry
	p *paper.Paper

	meta string // title, authors, journal, tags — always searchable
	body string // abstract and full text, filled in the background
	deep bool
}

type browser struct {
	mu sync.RWMutex

	all   []*item
	shown []int

	query   string
	typing  bool
	cursor  int
	offset  int
	w, h    int
	status  string
	loaded  int
	quit    bool
	confirm string // a pending destructive action
}

// cmdBrowse opens the inbox. With no arguments at all, this is what
// `fetchpaper` does: the inbox is the thing you want to look at.
func cmdBrowse(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}
	if len(ix.Entries) == 0 {
		fmt.Printf("%s  %s\n", secondary("The inbox is empty."),
			dim("start fetchpaper serve and save something from your browser"))
		return nil
	}

	b := &browser{}
	for _, e := range ix.Entries {
		it := &item{e: e}
		it.meta = strings.ToLower(strings.Join([]string{
			e.Title, e.Authors, e.Journal, strings.Join(e.Tags, " "),
			e.DOI, e.ArxivID, fmt.Sprint(e.Year),
		}, " "))
		b.all = append(b.all, it)
	}
	if q := strings.Join(args, " "); q != "" {
		b.query = q
	}
	b.refilter()

	if !interactive() {
		return b.printPlain()
	}

	go b.loadBodies()
	return b.run()
}

// loadBodies reads abstracts and extracted text in the background, so the
// browser is usable immediately and gets deeper as it goes. A paper's full
// text is the thing worth searching and the thing too slow to load up front.
func (b *browser) loadBodies() {
	const cap = 96 << 10
	for _, it := range b.all {
		var sb strings.Builder
		if p, err := paper.LoadInfo(it.e.LibraryPath); err == nil {
			b.mu.Lock()
			it.p = p
			b.mu.Unlock()
			sb.WriteString(strings.ToLower(p.Abstract))
			sb.WriteString(" ")
		}
		if f, err := os.ReadFile(filepath.Join(it.e.LibraryPath, paper.FulltextFile)); err == nil {
			if len(f) > cap {
				f = f[:cap]
			}
			sb.Write([]byte(strings.ToLower(string(f))))
		}
		b.mu.Lock()
		it.body = sb.String()
		it.deep = true
		b.loaded++
		b.mu.Unlock()
	}
}

// ── querying ────────────────────────────────────────────────────────────────

// query terms are fuzzy-matched against the corpus, except for field filters,
// which are exact: tag:vision, author:ho, year:>2020, type:report.
type filters struct {
	free   []string
	tag    []string
	author []string
	typ    []string
	yearOp byte
	year   int
}

func parseQuery(q string) filters {
	var f filters
	for _, tok := range strings.Fields(q) {
		k, v, ok := strings.Cut(tok, ":")
		if !ok {
			f.free = append(f.free, tok)
			continue
		}
		v = strings.ToLower(v)
		switch strings.ToLower(k) {
		case "tag", "#":
			f.tag = append(f.tag, v)
		case "author", "by":
			f.author = append(f.author, v)
		case "type":
			f.typ = append(f.typ, v)
		case "year":
			op := byte('=')
			if len(v) > 0 && (v[0] == '>' || v[0] == '<') {
				op, v = v[0], v[1:]
			}
			if n, err := strconv.Atoi(v); err == nil {
				f.yearOp, f.year = op, n
			}
		default:
			f.free = append(f.free, tok)
		}
	}
	return f
}

func (f filters) match(it *item) (int, bool) {
	e := it.e

	for _, want := range f.tag {
		hit := false
		for _, t := range e.Tags {
			if strings.Contains(strings.ToLower(t), want) {
				hit = true
				break
			}
		}
		if !hit {
			return 0, false
		}
	}
	for _, want := range f.author {
		if !strings.Contains(strings.ToLower(e.Authors), want) {
			return 0, false
		}
	}
	for _, want := range f.typ {
		t := ""
		if it.p != nil {
			t = strings.ToLower(it.p.ItemType)
		}
		if !strings.Contains(t, want) {
			return 0, false
		}
	}
	switch f.yearOp {
	case '>':
		if e.Year <= f.year {
			return 0, false
		}
	case '<':
		if e.Year >= f.year {
			return 0, false
		}
	case '=':
		if e.Year != f.year {
			return 0, false
		}
	}

	if len(f.free) == 0 {
		return 1, true
	}

	total := 0
	for _, term := range f.free {
		// Metadata is worth far more than body text: a title hit is what you
		// meant, a word buried on page nine usually is not.
		if s, ok := fuzzyScore(it.meta, term); ok {
			total += s * 4
			continue
		}
		if it.body != "" && strings.Contains(it.body, strings.ToLower(term)) {
			total += 40
			continue
		}
		return 0, false
	}
	return total, true
}

func (b *browser) refilter() {
	f := parseQuery(b.query)
	type scored struct{ idx, score int }
	var hits []scored

	b.mu.RLock()
	for i, it := range b.all {
		if s, ok := f.match(it); ok {
			hits = append(hits, scored{i, s})
		}
	}
	b.mu.RUnlock()

	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return b.all[hits[i].idx].e.Title < b.all[hits[j].idx].e.Title
	})

	b.shown = b.shown[:0]
	for _, h := range hits {
		b.shown = append(b.shown, h.idx)
	}
	if b.cursor >= len(b.shown) {
		b.cursor = len(b.shown) - 1
	}
	if b.cursor < 0 {
		b.cursor = 0
	}
	b.offset = 0
}

func (b *browser) current() *item {
	if b.cursor < 0 || b.cursor >= len(b.shown) {
		return nil
	}
	return b.all[b.shown[b.cursor]]
}

// ── the loop ────────────────────────────────────────────────────────────────

func (b *browser) run() error {
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	defer term.Restore(fd, old)

	fmt.Print(altScreenOn + cursorHide)
	defer fmt.Print(cursorShow + altScreenOff)

	buf := make([]byte, 32)
	for !b.quit {
		b.size()
		b.draw()

		n, err := os.Stdin.Read(buf)
		if err != nil || n == 0 {
			break
		}
		b.key(buf[:n])
	}
	return nil
}

func (b *browser) size() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 50 {
		w = 80
	}
	if err != nil || h < 12 {
		h = 24
	}
	if w > 120 {
		w = 120
	}
	b.w, b.h = w, h
}

// listRows is how many papers fit, leaving room for the header, the detail
// panel and the key hints.
func (b *browser) listRows() int {
	n := (b.h - detailHeight - 5) / 2
	if n < 3 {
		n = 3
	}
	return n
}

const detailHeight = 9
