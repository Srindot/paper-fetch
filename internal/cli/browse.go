package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/srindot/paper-fetch/internal/index"
	"github.com/srindot/paper-fetch/internal/paper"
	"golang.org/x/term"
)

// The browser: everything you own, laid out the way a file manager does it.
//
//	root ─┬─ inbox ───── papers
//	      └─ projects ── a project ── papers
//
// Three panes show what contains you, what you are in, and what is under the
// cursor. The only backgrounds ever painted are the cursor bars and the status
// bar; everything else lets the terminal show through.

const (
	altScreenOn  = "\x1b[?1049h"
	altScreenOff = "\x1b[?1049l"
	cursorHide   = "\x1b[?25l"
	cursorShow   = "\x1b[?25h"
	syncBegin    = "\x1b[?2026h" // the terminal holds the frame until syncEnd,
	syncEnd      = "\x1b[?2026l" // so a redraw never shows half-painted
	clearScreen  = "\x1b[2J"
)

type item struct {
	e index.Entry
	p *paper.Paper

	meta string // title, authors, journal, tags: always searchable
	body string // abstract and full text, filled in the background
}

type pane int

const (
	paneRoot pane = iota
	paneInbox
	paneProjects
	paneProject
)

var rootNames = []string{"inbox", "projects"}

type project struct {
	dir   string
	count int
}

type sortMode int

const (
	sortNewest sortMode = iota
	sortTitle
	sortYear
)

var sortNames = []string{"newest", "title", "year"}

type browser struct {
	mu sync.RWMutex

	all   []*item
	shown []int

	loc      pane
	rootCur  int
	cwd      string
	projects []project
	scope    string // the project we are inside

	query  string
	typing bool
	sort   sortMode

	cursor, offset int
	w, h           int

	status    string
	statusBad bool
	confirm   string
	onConfirm func()
	help      bool
	quit      bool

	loaded  int
	gen     int // bumped on reload, so a stale indexer stops
	dirty   atomic.Bool
	changed atomic.Bool // the index changed on disk: reload on the next tick

	graphics  bool
	hidePage  bool // p: give the preview's height to text instead
	thumbs    *thumbs
	lastImage string
	forceFull bool
	raw       *term.State
}

// cmdBrowse opens the browser. With no arguments at all this is what
// `fetchpaper` does, because looking at what you have is the commonest reason
// to run it.
func cmdBrowse(args []string) error {
	ix, err := index.Load()
	if err != nil {
		return err
	}

	b := &browser{}
	cwd, _ := os.Getwd()
	b.cwd = projectRoot(cwd)
	for _, e := range ix.Entries {
		it := &item{e: e}
		it.meta = strings.ToLower(strings.Join([]string{
			e.Title, e.Authors, e.Journal, strings.Join(e.Tags, " "),
			e.DOI, e.ArxivID, fmt.Sprint(e.Year),
		}, " "))
		b.all = append(b.all, it)
	}
	b.buildProjects()
	// Open in the inbox: it is what you came to look at. The two roots stay in
	// the left column, so the other one is a keypress away.
	b.loc = paneInbox
	if q := strings.Join(args, " "); q != "" {
		b.query = q
	}
	b.refilter()

	if !interactive() {
		return b.printPlain()
	}

	b.graphics = graphicsOK()
	if b.graphics {
		b.thumbs = newThumbs(func() { b.dirty.Store(true) })
	}
	go b.loadBodies()
	go b.watch()
	return b.run()
}

func (b *browser) run() error {
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return err
	}
	b.raw = old
	defer func() { term.Restore(fd, b.raw) }()

	os.Stdout.WriteString(altScreenOn + cursorHide)
	defer os.Stdout.WriteString(kittyClear() + cursorShow + altScreenOff)

	return b.loop()
}

// render draws one frame. The whole frame is built in memory and written in a
// single synchronized update.
func (b *browser) render(full bool) {
	b.size()
	if b.forceFull {
		full, b.forceFull = true, false
	}

	c := newCanvas(b.w, b.h)
	img := b.draw(c)

	var sb strings.Builder
	sb.WriteString(syncBegin)
	if full {
		sb.WriteString(clearScreen)
		sb.WriteString(kittyClear())
		b.lastImage = ""
	}
	sb.WriteString(c.String())

	key := ""
	if img != nil {
		key = fmt.Sprintf("%s|%d|%d|%d", img.path, img.row, img.col, img.rows)
	}
	if key != b.lastImage {
		if b.lastImage != "" {
			sb.WriteString(kittyClear())
		}
		if img != nil {
			sb.WriteString(kittyPlace(img.path, img.row, img.col, img.rows))
		}
		b.lastImage = key
	}
	sb.WriteString(syncEnd)
	os.Stdout.WriteString(sb.String())
}

func (b *browser) takeDirty() bool { return b.dirty.Swap(false) }

// suspend hands the terminal to another program — an editor — and takes it
// back afterwards.
func (b *browser) suspend(fn func() error) error {
	fd := int(os.Stdin.Fd())
	os.Stdout.WriteString(kittyClear() + cursorShow + altScreenOff)
	term.Restore(fd, b.raw)

	err := fn()

	if st, rerr := term.MakeRaw(fd); rerr == nil {
		b.raw = st
	}
	os.Stdout.WriteString(altScreenOn + cursorHide)
	b.forceFull = true
	return err
}

// editFile opens a file in $VISUAL or $EDITOR, which may carry arguments.
func (b *browser) editFile(path string) error {
	ed := os.Getenv("VISUAL")
	if ed == "" {
		ed = os.Getenv("EDITOR")
	}
	if ed == "" {
		ed = "vi"
	}
	argv := strings.Fields(ed)
	return b.suspend(func() error {
		cmd := exec.Command(argv[0], append(argv[1:], path)...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		return cmd.Run()
	})
}

// loadBodies reads abstracts and full text in the background, so the browser
// is usable immediately and gets deeper as it goes.
func (b *browser) loadBodies() {
	const cap = 96 << 10
	b.mu.RLock()
	items := append([]*item{}, b.all...)
	gen := b.gen
	b.mu.RUnlock()
	for _, it := range items {
		var sb strings.Builder
		p, _ := paper.LoadInfo(it.e.LibraryPath)
		if p != nil {
			sb.WriteString(strings.ToLower(p.Abstract))
			sb.WriteString(" ")
		}
		if f, err := os.ReadFile(filepath.Join(it.e.LibraryPath, paper.FulltextFile)); err == nil {
			if len(f) > cap {
				f = f[:cap]
			}
			sb.WriteString(strings.ToLower(string(f)))
		}
		b.mu.Lock()
		if b.gen != gen {
			b.mu.Unlock()
			return // a reload replaced these items; its own indexer takes over
		}
		if p != nil && it.p == nil {
			it.p = p
		}
		it.body = sb.String()
		b.loaded++
		b.mu.Unlock()
		b.dirty.Store(true)
	}
}

// ── querying ────────────────────────────────────────────────────────────────

// Query terms are fuzzy, except field filters, which are exact:
// tag:vision  author:ho  year:>2020  type:report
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
		if !ok || v == "" {
			f.free = append(f.free, tok)
			continue
		}
		v = strings.ToLower(v)
		switch strings.ToLower(k) {
		case "tag", "t", "#":
			f.tag = append(f.tag, v)
		case "author", "by", "a":
			f.author = append(f.author, v)
		case "type":
			f.typ = append(f.typ, v)
		case "year", "y":
			op := byte('=')
			if v[0] == '>' || v[0] == '<' {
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

	total := 0
	for _, term := range f.free {
		// A title hit is what you meant; a word on page nine usually is not.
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

// buildProjects collects every directory holding a paper. The one you
// launched from comes first, because it is the one you most likely want.
func (b *browser) buildProjects() {
	counts := map[string]int{}
	for _, it := range b.all {
		for _, u := range it.e.UsedIn {
			counts[projectOf(u)]++
		}
	}
	b.projects = b.projects[:0]
	for dir, n := range counts {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		b.projects = append(b.projects, project{dir, n})
	}
	sort.Slice(b.projects, func(i, j int) bool {
		ci, cj := b.projects[i].dir == b.cwd, b.projects[j].dir == b.cwd
		if ci != cj {
			return ci
		}
		if b.projects[i].count != b.projects[j].count {
			return b.projects[i].count > b.projects[j].count
		}
		return b.projects[i].dir < b.projects[j].dir
	})
}

func inScope(it *item, dir string) bool {
	for _, u := range it.e.UsedIn {
		if projectOf(u) == dir {
			return true
		}
	}
	return false
}

func (b *browser) rowCount() int {
	switch b.loc {
	case paneRoot:
		return len(rootNames)
	case paneProjects:
		return len(b.projects)
	}
	return len(b.shown)
}

func (b *browser) refilter() {
	f := parseQuery(b.query)
	type scored struct{ idx, score int }
	var hits []scored

	b.mu.RLock()
	for i, it := range b.all {
		if b.loc == paneProject && !inScope(it, b.scope) {
			continue
		}
		if s, ok := f.match(it); ok {
			hits = append(hits, scored{i, s})
		}
	}
	b.mu.RUnlock()

	ranked := len(f.free) > 0
	sort.SliceStable(hits, func(i, j int) bool {
		a, c := b.all[hits[i].idx].e, b.all[hits[j].idx].e
		if ranked && hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		switch b.sort {
		case sortTitle:
			return strings.ToLower(a.Title) < strings.ToLower(c.Title)
		case sortYear:
			if a.Year != c.Year {
				return a.Year > c.Year
			}
			return strings.ToLower(a.Title) < strings.ToLower(c.Title)
		}
		if !a.AddedAt.Equal(c.AddedAt) {
			return a.AddedAt.After(c.AddedAt)
		}
		return strings.ToLower(a.Title) < strings.ToLower(c.Title)
	})

	b.shown = b.shown[:0]
	for _, h := range hits {
		b.shown = append(b.shown, h.idx)
	}
	b.clampCursor()
}

func (b *browser) clampCursor() {
	if n := b.rowCount(); b.cursor >= n {
		b.cursor = n - 1
	}
	if b.cursor < 0 {
		b.cursor = 0
	}
}

func (b *browser) current() *item {
	if b.loc != paneInbox && b.loc != paneProject {
		return nil
	}
	if b.cursor < 0 || b.cursor >= len(b.shown) {
		return nil
	}
	return b.all[b.shown[b.cursor]]
}

func (b *browser) papersIn(dir string) []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	var out []*item
	for _, it := range b.all {
		if inScope(it, dir) {
			out = append(out, it)
		}
	}
	return out
}

func (b *browser) allItems() []*item {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return append([]*item{}, b.all...)
}

// projectsOf names the projects a paper is filed in.
func projectsOf(it *item) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range it.e.UsedIn {
		d := filepath.Base(projectOf(u))
		if d != "" && d != "." && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func (b *browser) paperFor(it *item) (*paper.Paper, error) {
	b.mu.RLock()
	p := it.p
	b.mu.RUnlock()
	if p != nil {
		return p, nil
	}
	p, err := paper.LoadInfo(it.e.LibraryPath)
	if err == nil {
		b.mu.Lock()
		it.p = p
		b.mu.Unlock()
	}
	return p, err
}

func (b *browser) size() {
	w, h, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || w < 40 {
		w = 80
	}
	if err != nil || h < 10 {
		h = 24
	}
	b.w, b.h = w, h
}

// listRows is the pane height: the terminal less the header and status bars.
func (b *browser) listRows() int {
	if n := b.h - 2; n > 3 {
		return n
	}
	return 3
}

func (b *browser) scroll(rows int) {
	// Keep a little context above and below the cursor, as yazi does.
	margin := 2
	if rows < 8 {
		margin = 0
	}
	if b.cursor < b.offset+margin {
		b.offset = b.cursor - margin
	}
	if b.cursor >= b.offset+rows-margin {
		b.offset = b.cursor - rows + margin + 1
	}
	if max := b.rowCount() - rows; b.offset > max {
		b.offset = max
	}
	if b.offset < 0 {
		b.offset = 0
	}
}

// printPlain is the fallback when either end is redirected.
func (b *browser) printPlain() error {
	for _, i := range b.shown {
		e := b.all[i].e
		fmt.Println(e.Title)
		if e.Authors != "" {
			fmt.Println("  " + e.Authors)
		}
	}
	return nil
}
