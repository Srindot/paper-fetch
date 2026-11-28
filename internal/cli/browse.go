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

// Where you are. Navigation is a tree, drawn as three columns the way a file
// manager does it: what contains you, what you are in, and what is under the
// cursor.
//
//	root ─┬─ inbox ───── papers
//	      └─ projects ── a project ── papers
type pane int

const (
	paneRoot pane = iota
	paneInbox
	paneProjects
	paneProject
)

// project is one directory that holds papers.
type project struct {
	dir   string
	count int
}

type browser struct {
	mu sync.RWMutex

	all   []*item
	shown []int

	loc      pane
	rootCur  int // 0 inbox, 1 projects
	cwd      string
	projects []project
	scope    string // the project we are inside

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
	b.cwd, _ = os.Getwd()
	for _, e := range ix.Entries {
		it := &item{e: e}
		it.meta = strings.ToLower(strings.Join([]string{
			e.Title, e.Authors, e.Journal, strings.Join(e.Tags, " "),
			e.DOI, e.ArxivID, fmt.Sprint(e.Year),
		}, " "))
		b.all = append(b.all, it)
	}
	b.buildProjects()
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

// buildProjects collects every directory holding at least one paper, most
// populated first. Derived from what is filed rather than configured, so it is
// always true and never needs maintaining.
func (b *browser) buildProjects() {
	counts := map[string]int{}
	for _, it := range b.all {
		for _, u := range it.e.UsedIn {
			counts[filepath.Dir(u)]++
		}
	}
	b.projects = b.projects[:0]
	for dir, n := range counts {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		b.projects = append(b.projects, project{dir, n})
	}
	// The directory you launched from comes first: it is the one you are most
	// likely to want, and hunting for it in a sorted list is work.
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

// inScope reports whether a paper is filed under dir.
func inScope(it *item, dir string) bool {
	if dir == "" {
		return false
	}
	for _, u := range it.e.UsedIn {
		if filepath.Dir(u) == dir {
			return true
		}
	}
	return false
}

// listingProjects is true when the middle column holds directories.
func (b *browser) listingProjects() bool { return b.loc == paneProjects }

// listingRoots is true at the top of the tree.
func (b *browser) listingRoots() bool { return b.loc == paneRoot }

var rootNames = []string{"inbox", "projects"}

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
	if b.cursor >= b.rowCount() {
		b.cursor = b.rowCount() - 1
	}
	if b.cursor < 0 {
		b.cursor = 0
	}
	b.offset = 0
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

// papersIn lists the papers filed under a directory, for the preview column.
func (b *browser) papersIn(dir string) []*item {
	var out []*item
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, it := range b.all {
		if inScope(it, dir) {
			out = append(out, it)
		}
	}
	return out
}

// projectsOf names the projects a paper is filed in, shortened for display.
func projectsOf(it *item) []string {
	var out []string
	seen := map[string]bool{}
	for _, u := range it.e.UsedIn {
		d := filepath.Base(filepath.Dir(u))
		if d != "" && d != "." && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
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
		b.keys(buf[:n])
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
	// No cap. A file manager that uses a third of a wide terminal looks like
	// text someone spilled on the wallpaper rather than an application.
	b.w, b.h = w, h
}

// listRows is the height inside the frame: the terminal less the top border,
// the bottom border, and a line of breathing room at each end.
func (b *browser) listRows() int {
	n := b.h - 4
	if n < 3 {
		n = 3
	}
	return n
}

// scroll keeps the cursor inside the visible window.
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
